// Package hallucination descarta as frases que o whisper inventa sobre
// silencio.
//
// O SINTOMA. Alimentado com silencio ou ruido, o whisper nao devolve vazio: ele
// devolve a frase mais provavel do corpus de treino naquela lingua. Em pt-BR
// isso sai como "Legendas pela comunidade Amara.org", "Obrigado por assistir",
// "Inscreva-se no canal" -- os creditos de legenda de video que dominam os
// dados de treino. O usuario rocou o atalho e recebeu uma frase que ninguem
// falou, colada no editor dele.
//
// Isso e o R-09 (qualidade em pt-BR abaixo do util) na forma mais visivel que
// ele tem.
//
// COMO SE DETECTA. Nao por lista de frases proibidas, que seria uma corrida
// infinita contra o corpus. Duas regras, e nenhuma delas adivinha conteudo:
//
//  1. A CONFIANCA QUE O MODELO ENTREGA. Cada segmento do `verbose_json` vem
//     com `no_speech_prob`, e o cliente ja o guarda em
//     domain.Phrase.NoSpeechProb. Aqui so se aplica o limiar. Pega a frase
//     inventada sobre silencio, que e o caso descrito acima.
//
//  2. A ESTRUTURA DA ANOTACAO DE EVENTO SONORO. O modelo nao fica "inseguro"
//     ao ouvir musica: ele identifica o evento com confianca e o anota entre
//     colchetes, parenteses ou em simbolo musical. O no_speech_prob fica
//     baixo, e deve ficar -- a regra 1 nao pega, e nem deveria. Ver
//     anotacaoDeNaoFala, que tambem explica por que a flag --suppress-nst do
//     motor, feita para isto, e uma armadilha neste produto.
//
// A regra 2 chegou depois, e pela pior via: na primeira execucao real do ciclo
// o ditado colou "[MUSICA DE FUNDO]". A regra 1 estava ligada e correta, e o
// caso simplesmente nao era dela.
//
// Uma lista de frases ainda seria util como terceira linha, mas ela pertence a
// outra decisao: estas duas tem o numero que o modelo calculou e a forma que
// ele usa, e aquela teria palpites nossos sobre o que ele costuma dizer.
package hallucination

import (
	"context"
	"strings"
	"unicode"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Processor implementa ports.TextPostProcessor.
type Processor struct {
	limiar float32
}

var _ ports.TextPostProcessor = (*Processor)(nil)

// New cria o filtro. O limiar vem de post.noSpeechThreshold (0..1).
//
// LIMIAR <= 0 DESLIGA o filtro, em vez de significar "o mais agressivo
// possivel". Com zero, todo segmento teria NoSpeechProb >= limiar e o filtro
// apagaria a transcricao inteira -- nunca o que alguem quer dizer ao escrever
// zero. E a mesma leitura que history.retentionDays faz do zero: ausencia de
// regra, nao regra maxima.
func New(limiar float32) *Processor { return &Processor{limiar: limiar} }

// Name implementa ports.TextPostProcessor.
func (p *Processor) Name() string { return "hallucination" }

// Process implementa ports.TextPostProcessor.
//
// SO FILTRA COM FRASES EM MAOS. Se o motor nao devolveu segmentos -- porque
// respondeu em `json` simples, ou porque a versao do whisper-server nao emite
// `no_speech_prob` -- nao ha o que julgar, e o texto passa intacto. Adivinhar
// pela aparencia da frase seria a lista de frases proibidas que esta decisao
// recusou.
//
// Nao devolve erro em nenhum caminho: descartar tudo e um resultado valido
// (foi silencio), e nao uma falha. Quem trata o texto vazio e o orquestrador,
// que ja responde "nada foi reconhecido no audio" -- e e exatamente a mensagem
// certa para o caso.
func (p *Processor) Process(_ context.Context, in domain.Transcript, _ ports.FocusTarget) (domain.Transcript, error) {
	// SEM FRASES, a regra do limiar nao tem o que julgar, mas a estrutural tem:
	// ela age sobre o texto, e um `json` simples traz o texto inteiro numa
	// string so -- que e exatamente a forma em que "[MUSICA DE FUNDO]" chega.
	if len(in.Phrases) == 0 {
		if anotacaoDeNaoFala(in.Text) {
			out := in
			out.Text = ""
			return out, nil
		}
		return in, nil
	}

	mantidas := make([]domain.Phrase, 0, len(in.Phrases))
	for _, f := range in.Phrases {
		// limiar <= 0 desliga ESTA regra, nao as duas: zero significa "sem
		// regra de probabilidade", e nunca "aceite anotacao de musica".
		if p.limiar > 0 && f.NoSpeechProb >= p.limiar {
			continue
		}
		if anotacaoDeNaoFala(f.Text) {
			continue
		}
		mantidas = append(mantidas, f)
	}
	if len(mantidas) == len(in.Phrases) {
		return in, nil
	}

	out := in
	out.Phrases = mantidas
	out.Text = juntar(mantidas)
	return out, nil
}

// anotacaoDeNaoFala diz se o texto e INTEIRAMENTE uma anotacao de evento
// sonoro emitida pelo modelo, e nao fala transcrita.
//
// O CASO QUE ORIGINOU ISTO. Na primeira execucao real do ciclo, com um tom
// sintetico no lugar do microfone, o ditado terminou colando:
//
//	texto="[MUSICA DE FUNDO] "
//
// A regra do no_speech_prob nao pega esse caso, e nao por defeito dela: o
// modelo nao esta "inseguro se houve fala". Ele identificou um evento sonoro
// com confianca e o anotou no formato que usa para isso. O no_speech_prob fica
// baixo, e deve ficar.
//
// POR QUE NAO E A LISTA DE FRASES PROIBIDAS QUE O DESENHO RECUSOU. Aquela
// recusa era sobre adivinhar CONTEUDO -- manter uma lista de frases que o
// modelo costuma inventar, numa corrida infinita contra o corpus de treino.
// Esta regra nao olha o conteudo: olha a ESTRUTURA. O proprio whisper delimita
// evento sonoro entre colchetes ou parenteses, e simbolo musical e simbolo
// musical em qualquer lingua. "[MUSICA DE FUNDO]", "[BLANK_AUDIO]",
// "(risos)" e "♪♪" caem pela forma, sem que ninguem precise prever o texto.
//
// POR QUE NAO SE USA O --suppress-nst DO MOTOR, que existe exatamente para
// isto. Porque para ESTE produto ele e uma armadilha. O whisper.cpp implementa
// a supressao poendo em -INFINITY o logit de cada token desta lista
// (src/whisper.cpp, non_speech_tokens):
//
//	" # ( ) * + / : ; < = > @ [ \ ] ^ _ ` { | } ~ ♪ ...
//
// Num ditado de prosa isso seria aceitavel. Aqui o alvo e pt-BR TECNICO: com
// esses tokens suprimidos ninguem ditaria `kubectl apply -f`, `@decorator`,
// `user_id`, `C++`, `x = 1`, um caminho ou uma URL. A flag resolveria o
// sintoma destruindo o proposito.
//
// O PRECO DESTA REGRA, declarado: quem ditar "abre colchete nome fecha
// colchete" tem a frase descartada, porque ela chega como "[nome]" e e
// indistinguivel de anotacao. E raro, e a alternativa e colar "[MUSICA DE
// FUNDO]" dentro do codigo de alguem. Quem precisar do contrario desliga
// post.dropHallucinations.
//
// SO DESCARTA O QUE E ANOTACAO POR INTEIRO. "vamos (eu acho)" fica, porque ha
// fala fora dos parenteses; so cai o que nao tem nada fora deles.
func anotacaoDeNaoFala(s string) bool {
	t := strings.TrimSpace(s)
	if t == "" {
		// Vazio nao e anotacao. Quem trata texto vazio e o orquestrador, que
		// ja responde "nada foi reconhecido no audio".
		return false
	}
	if soSimbolosMusicais(t) {
		return true
	}
	// Os delimitadores sao comparados por BYTE, e isso e seguro: sao ASCII, e
	// nenhum byte de uma runa multibyte cai na faixa deles.
	//
	// A terceira condicao e o que impede "[a] e [b]" de passar: o delimitador
	// de fechamento nao pode aparecer antes do fim, senao sao dois grupos com
	// fala entre eles, e nao uma anotacao unica.
	for _, par := range [][2]byte{{'[', ']'}, {'(', ')'}} {
		if t[0] == par[0] && t[len(t)-1] == par[1] &&
			!strings.ContainsRune(t[:len(t)-1], rune(par[1])) {
			return true
		}
	}
	return false
}

// soSimbolosMusicais cobre a notacao que o whisper usa para musica sem letra.
// Os simbolos vem da mesma lista que o --suppress-nst usaria.
func soSimbolosMusicais(t string) bool {
	for _, r := range t {
		switch r {
		case '\u266a', '\u266b', '\u266c', '\u2669', '\u266d', '\u266e', '\u266f':
		default:
			if !unicode.IsSpace(r) {
				return false
			}
		}
	}
	return true
}

// juntar remonta o texto a partir das frases que sobraram.
//
// E PRECISO REMONTAR, e nao so cortar: o Text vinha do campo `text` do motor,
// que e a transcricao inteira numa string so. Mantê-lo apos descartar uma
// frase entregaria ao usuario justamente o texto que acabou de ser julgado
// invencao.
//
// Frases vazias sao puladas para nao gerar espaco duplo, e o resultado e
// aparado: um unico segmento descartado no fim deixaria um espaco solto.
func juntar(fs []domain.Phrase) string {
	partes := make([]string, 0, len(fs))
	for _, f := range fs {
		if t := strings.TrimSpace(f.Text); t != "" {
			partes = append(partes, t)
		}
	}
	return strings.TrimSpace(strings.Join(partes, " "))
}
