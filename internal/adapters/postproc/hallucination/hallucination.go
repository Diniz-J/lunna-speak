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
// infinita contra o corpus: o proprio modelo entrega a confianca. Cada
// segmento do `verbose_json` vem com `no_speech_prob`, e o cliente ja o
// guarda em domain.Phrase.NoSpeechProb. Aqui so se aplica o limiar.
//
// Uma lista de frases ainda seria util como segunda linha, mas ela pertence a
// outra decisao: esta tem o numero que o modelo calculou, e aquela teria
// palpites nossos sobre o que o modelo costuma dizer.
package hallucination

import (
	"context"
	"strings"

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
	if p.limiar <= 0 || len(in.Phrases) == 0 {
		return in, nil
	}

	mantidas := make([]domain.Phrase, 0, len(in.Phrases))
	for _, f := range in.Phrases {
		if f.NoSpeechProb >= p.limiar {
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
