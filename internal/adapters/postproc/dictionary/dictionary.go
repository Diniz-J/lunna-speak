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

	mu       sync.RWMutex
	cache    map[string]string
	cacheAt  time.Time
	cacheTTL time.Duration
	patterns []pattern
}

type pattern struct {
	re   *regexp.Regexp
	with string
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
// TODO(impl): aplicar os patterns ao texto e chamar repo.BumpUsage com os ids
// dos termos efetivamente substituidos. A compilacao dos patterns (abaixo) e a
// unica parte com decisao de design relevante e ja esta pronta.
func (p *Processor) Process(ctx context.Context, in domain.Transcript, _ ports.FocusTarget) (domain.Transcript, error) {
	if err := p.refresh(ctx); err != nil {
		return in, err
	}
	return in, domain.Wrap("dictionary.Process",
		"substituicao por dicionario ainda nao implementada", domain.ErrNotImplemented)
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

// compile transforma o mapa variante->termo em expressoes regulares.
//
// Decisoes:
//   - (?i) para casar qualquer caixa que o whisper produzir;
//   - as variantes mais LONGAS vem primeiro, senao "cube" substituiria dentro
//     de "cube cuttle" e a variante longa nunca casaria;
//   - fronteira de palavra manual com (^|\s|\p{P}) e (\s|\p{P}|$) em vez de
//     \b, porque \b do Go nao considera acentos: "\bsao\b" nao casaria em
//     "são" corretamente em todos os casos.
func compile(repl map[string]string) []pattern {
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
		out = append(out, pattern{re: re, with: "${1}" + repl[v] + "${2}"})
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

// Apply aplica os patterns a um texto. Exportada e pura para que os testes
// cubram a substituicao sem banco.
func Apply(patterns []pattern, text string) string {
	for _, p := range patterns {
		text = p.re.ReplaceAllString(text, p.with)
	}
	return strings.TrimSpace(text)
}
