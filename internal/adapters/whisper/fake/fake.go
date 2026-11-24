// Package fake implementa ports.Transcriber sem o whisper-server.
//
// Devolve um texto fixo (ou uma funcao) com latencia controlavel, o que
// permite testar timeout, cancelamento e o orcamento de latencia do ciclo sem
// depender de modelo nem de GPU.
package fake

import (
	"context"
	"sync"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Transcriber e o dublê do motor.
type Transcriber struct {
	mu sync.Mutex
	// Text e o texto devolvido quando TextFn e nil.
	Text string
	// TextFn permite derivar o texto do pedido (ex.: ecoar o initial_prompt).
	TextFn func(ports.TranscribeRequest) string
	// Latency simula o tempo de inferencia. Respeita ctx.
	Latency time.Duration
	// FailWith, quando nao nil, e devolvido por Transcribe.
	FailWith error
	// HealthErr, quando nao nil, e devolvido por Health.
	HealthErr error
	// ModelID aparece no resultado e no historico.
	ModelID string

	// Requests guarda os pedidos recebidos, para asserts sobre initial_prompt.
	Requests []ports.TranscribeRequest
}

var _ ports.Transcriber = (*Transcriber)(nil)

// New cria o fake com um texto fixo.
func New(text string) *Transcriber {
	return &Transcriber{Text: text, ModelID: "fake-model"}
}

// Transcribe implementa ports.Transcriber.
func (t *Transcriber) Transcribe(ctx context.Context, req ports.TranscribeRequest) (ports.TranscribeResult, error) {
	t.mu.Lock()
	t.Requests = append(t.Requests, req)
	fail, lat, fn, text, model := t.FailWith, t.Latency, t.TextFn, t.Text, t.ModelID
	t.mu.Unlock()

	if fail != nil {
		return ports.TranscribeResult{}, fail
	}
	if lat > 0 {
		select {
		case <-time.After(lat):
		case <-ctx.Done():
			return ports.TranscribeResult{}, ctx.Err()
		}
	}
	if fn != nil {
		text = fn(req)
	}
	lang := req.Language
	if lang == "" {
		lang = "pt"
	}
	return ports.TranscribeResult{
		Transcript: domain.Transcript{Text: text, Language: lang},
		ModelID:    model,
	}, nil
}

// Health implementa ports.Transcriber.
func (t *Transcriber) Health(context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.HealthErr
}

// LastRequest devolve o ultimo pedido recebido.
func (t *Transcriber) LastRequest() (ports.TranscribeRequest, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.Requests) == 0 {
		return ports.TranscribeRequest{}, false
	}
	return t.Requests[len(t.Requests)-1], true
}

// Count devolve quantas transcricoes foram pedidas.
func (t *Transcriber) Count() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.Requests)
}
