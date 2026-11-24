// Package llm limpa o texto transcrito usando um LLM rodando localmente.
//
// PREVISTO NA ARQUITETURA, NAO IMPLEMENTADO. O esqueleto existe para fixar as
// regras que tornam essa feature aceitavel em um app "100% local":
//
//  1. o endpoint e validado como loopback na configuracao (config.Validate);
//     apontar para a internet e recusado, nao avisado;
//  2. timeout curto (padrao 1,5 s): se o LLM demorar, o texto original e
//     usado. O ditado nunca espera o LLM;
//  3. o prompt proibe adicionar conteudo: a tarefa e remover hesitacoes
//     ("eh", "tipo"), repeticoes e corrigir pontuacao. Nada de reescrever;
//  4. guarda-corpo de tamanho: se a saida divergir muito da entrada em
//     numero de palavras, a saida e DESCARTADA (sinal de alucinacao);
//  5. desligado por padrao.
package llm

import (
	"context"
	"math"
	"strings"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Processor implementa ports.TextPostProcessor.
type Processor struct {
	endpoint string
	model    string
	timeout  time.Duration
	maxChars int
}

var _ ports.TextPostProcessor = (*Processor)(nil)

// Options parametriza o processador.
type Options struct {
	Endpoint string
	Model    string
	Timeout  time.Duration
	MaxChars int
}

// New cria o processador.
func New(o Options) *Processor {
	if o.Timeout <= 0 {
		o.Timeout = 1500 * time.Millisecond
	}
	if o.MaxChars <= 0 {
		o.MaxChars = 2000
	}
	return &Processor{endpoint: o.Endpoint, model: o.Model, timeout: o.Timeout, maxChars: o.MaxChars}
}

// Name implementa ports.TextPostProcessor.
func (p *Processor) Name() string { return "llm" }

// SystemPrompt e a instrucao enviada ao modelo local.
const SystemPrompt = `Voce revisa transcricoes de ditado em portugues do Brasil.
Tarefa: remover hesitacoes ("eh", "ahn", "tipo assim"), repeticoes acidentais e
corrigir pontuacao e capitalizacao.
Proibido: adicionar informacao, traduzir, resumir, explicar ou comentar.
Responda apenas com o texto revisado.`

// Process implementa ports.TextPostProcessor.
//
// TODO(impl): POST no endpoint compativel com a API de chat da OpenAI,
// decodificar choices[0].message.content e passar por AcceptableRewrite.
func (p *Processor) Process(ctx context.Context, in domain.Transcript, _ ports.FocusTarget) (domain.Transcript, error) {
	if len(in.Text) > p.maxChars {
		// Texto longo demais: devolver inalterado e o comportamento correto,
		// nao um erro.
		return in, nil
	}
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	_ = ctx
	return in, domain.Wrap("llm.Process",
		"pos-processamento por LLM local ainda nao implementado", domain.ErrNotImplemented)
}

// AcceptableRewrite e o guarda-corpo contra alucinacao: rejeita uma reescrita
// que mude demais o numero de palavras.
//
// Tolerancia de 30%: suficiente para remover hesitacoes de uma fala truncada,
// insuficiente para o modelo inventar uma frase nova.
func AcceptableRewrite(original, rewritten string) bool {
	o := len(strings.Fields(original))
	r := len(strings.Fields(rewritten))
	if o == 0 || r == 0 {
		return false
	}
	return math.Abs(float64(r-o))/float64(o) <= 0.3
}
