// Package dictionary aplica o dicionario de termos tecnicos ao texto
// transcrito, como segunda linha de defesa depois do initial_prompt.
//
// Por que duas linhas (ver docs/ARCHITECTURE.md):
//   - o initial_prompt enviesa a DECODIFICACAO do whisper e acerta o termo na
//     origem, inclusive a pontuacao ao redor. E o melhor resultado, mas e
//     probabilistico e limitado a ~224 tokens;
//   - a substituicao textual e deterministica e ilimitada, mas so conserta o
//     que ja saiu errado e pode errar em homofonos legitimos.
//
// Aplicar os dois e o que permite medir, no benchmark, quanto cada um
// contribui para o WER do vocabulario tecnico.
package dictionary

import (
	"context"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Processor implementa ports.TextPostProcessor.
type Processor struct {
	repo ports.DictionaryRepository

	// erroDeContador guarda a ultima falha do BumpUsage. Ela NAO e devolvida
	// por Process de proposito (ver la), mas engolir sem deixar rastro
	// impediria qualquer teste de provar que o incremento foi tentado.
	erroDeContador error

	mu       sync.RWMutex
	cache    map[string]domain.Replacement
	cacheAt  time.Time
	cacheTTL time.Duration
	patterns []pattern
}

type pattern struct {
	re     *regexp.Regexp
	with   string
	termID int64
}

var _ ports.TextPostProcessor = (*Processor)(nil)

// New cria o processador. O dicionario e cacheado por ttl para nao bater no
// banco a cada ditado; a UI invalida o cache ao salvar um termo.
func New(repo ports.DictionaryRepository, ttl time.Duration) *Processor {
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	return &Processor{repo: repo, cacheTTL: ttl}
}

// Name implementa ports.TextPostProcessor.
func (p *Processor) Name() string { return "dictionary" }

// Invalidate forca a releitura do dicionario no proximo ciclo.
func (p *Processor) Invalidate() {
	p.mu.Lock()
	p.cache, p.patterns, p.cacheAt = nil, nil, time.Time{}
	p.mu.Unlock()
}

// Process implementa ports.TextPostProcessor.
//
// Contrato: em qualquer erro devolve o texto de ENTRADA junto com o erro, para
// que o orquestrador siga sem o pos-processamento.
//
// O CONTADOR DE USO NAO PODE DERRUBAR A SUBSTITUICAO. O orquestrador descarta
// o texto devolvido quando ha erro (ver app/cycle.go: `continue` mantem o
// texto anterior), entao reportar falha do BumpUsage aqui jogaria fora uma
// substituicao que deu certo por causa de contabilidade. O incremento e
// best-effort: o preco de perde-lo e o initial_prompt priorizar um pouco pior
// no proximo ditado, o que e incomparavelmente menor que entregar
// "cube cuttle" no lugar de "kubectl".
//
// O incremento e SINCRONO, e nao numa goroutine: o ctx deste ciclo morre
// quando ele termina, entao uma goroutine teria de se desligar dele -- e
// goroutines soltas escrevendo no banco depois do fim do ciclo sao a origem
// classica de escrita durante o fechamento. Uma transacao de poucas linhas em
// SQLite local nao aparece ao lado das centenas de milissegundos da
// transcricao.
func (p *Processor) Process(ctx context.Context, in domain.Transcript, _ ports.FocusTarget) (domain.Transcript, error) {
	if err := p.refresh(ctx); err != nil {
		return in, err
	}

	p.mu.RLock()
	patterns := p.patterns
	p.mu.RUnlock()

	texto, usados := aplicar(patterns, in.Text)
	if texto == in.Text {
		// Nada mudou: nem texto novo, nem contador a incrementar.
		return in, nil
	}

	if len(usados) > 0 {
		if err := p.repo.BumpUsage(ctx, usados); err != nil {
			p.erroDeContador = err // guardado para o teste; nao derruba o texto
		}
	}

	out := in
	out.Text = texto
	return out, nil
}

// refresh recarrega o cache quando expirado.
func (p *Processor) refresh(ctx context.Context) error {
	p.mu.RLock()
	fresh := p.cache != nil && time.Since(p.cacheAt) < p.cacheTTL
	p.mu.RUnlock()
	if fresh {
		return nil
	}

	repl, err := p.repo.Replacements(ctx)
	if err != nil {
		return domain.Wrap("dictionary.refresh", "nao foi possivel ler o dicionario", err)
	}

	p.mu.Lock()
	p.cache = repl
	p.patterns = compile(repl)
	p.cacheAt = time.Now()
	p.mu.Unlock()
	return nil
}

// compile transforma as substituicoes em expressoes regulares.
//
// Decisoes:
//   - (?i) para casar qualquer caixa que o whisper produzir;
//   - as variantes mais LONGAS vem primeiro, senao "cube" substituiria dentro
//     de "cube cuttle" e a variante longa nunca casaria;
//   - fronteira de palavra manual com (^|\s|\p{P}) e (\s|\p{P}|$) em vez de
//     \b, porque \b do Go nao considera acentos: "\bsao\b" nao casaria em
//     "são" corretamente em todos os casos.
func compile(repl map[string]domain.Replacement) []pattern {
	variants := make([]string, 0, len(repl))
	for v := range repl {
		variants = append(variants, v)
	}
	// Ordena por tamanho desc, depois alfabeticamente (determinismo).
	sortByLenDesc(variants)

	out := make([]pattern, 0, len(variants))
	for _, v := range variants {
		re, err := regexp.Compile(`(?i)(^|[\s\p{P}])` + regexp.QuoteMeta(v) + `($|[\s\p{P}])`)
		if err != nil {
			continue // variante impossivel de compilar e ignorada, nao fatal
		}
		out = append(out, pattern{
			re:     re,
			with:   "${1}" + repl[v].Term + "${2}",
			termID: repl[v].TermID,
		})
	}
	return out
}

func sortByLenDesc(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0; j-- {
			a, b := s[j-1], s[j]
			if len(b) > len(a) || (len(b) == len(a) && b < a) {
				s[j-1], s[j] = b, a
				continue
			}
			break
		}
	}
}

// aplicar substitui as variantes e devolve os ids dos termos que de fato
// entraram no texto.
//
// POR QUE DUAS PASSAGENS POR PADRAO (uma para detectar, outra para
// substituir): o ReplaceAllString nao diz se trocou alguma coisa, e comparar o
// texto antes e depois a cada padrao daria a resposta certa mas alocaria uma
// string nova por termo do dicionario, casando ou nao. O MatchString sai no
// primeiro acerto e nao aloca.
//
// VARIANTES COLADAS. A fronteira de palavra consome o separador, entao duas
// ocorrencias vizinhas ("cube cuttle cube cuttle") compartilham o espaco do
// meio e a segunda nao casaria numa passada so. O laco repete enquanto houver
// acerto, com um teto para o caso de um padrao cujo resultado volta a casar
// consigo mesmo -- um termo cuja grafia correta contem a propria variante
// faria isso girar para sempre.
func aplicar(patterns []pattern, text string) (string, []int64) {
	var usados []int64
	for _, p := range patterns {
		if !p.re.MatchString(text) {
			continue
		}
		for i := 0; i < maxPassadas && p.re.MatchString(text); i++ {
			trocado := p.re.ReplaceAllString(text, p.with)
			if trocado == text {
				break // o padrao casa mas nao muda nada: nao ha o que repetir
			}
			text = trocado
		}
		usados = append(usados, p.termID)
	}
	return strings.TrimSpace(text), usados
}

// maxPassadas limita a repeticao por padrao. Oito cobre folgadamente
// ocorrencias coladas numa frase ditada e impede laco infinito.
const maxPassadas = 8
