package ports

import "time"

// Event e o envelope unico do canal backend -> UI. O contrato completo de
// nomes e payloads esta em internal/uibridge e documentado em
// docs/ARCHITECTURE.md.
type Event struct {
	Type    string `json:"type"`
	Seq     uint64 `json:"seq"`
	TS      int64  `json:"ts"` // unix em milissegundos
	Payload any    `json:"payload"`
}

// EventSink publica eventos para a UI.
//
// Contrato (central para o requisito de ~30 fps):
//   - Publish NUNCA bloqueia e NUNCA retorna erro. A UI e um consumidor
//     descartavel: se o buffer estiver cheio, o evento mais antigo da classe
//     "descartavel" (audio.levels) e removido; eventos de classe "confiavel"
//     (state.changed, transcript.final, session.error) sao preservados e, no
//     pior caso, derrubam um descartavel para caber.
//   - Publish e seguro para uso concorrente.
//   - Seq e atribuido pelo sink, monotonico, e permite a UI detectar perda.
type EventSink interface {
	Publish(eventType string, payload any)
	// Dropped devolve quantos eventos foram descartados desde o inicio.
	// Exposto na UI em modo debug e usado nos testes de backpressure.
	Dropped() uint64
}

// Clock permite congelar o tempo nos testes do orquestrador. Producao usa
// ports.SystemClock.
type Clock interface {
	Now() time.Time
	Since(time.Time) time.Duration
	// After substitui time.After para que o teste controle timeouts.
	After(d time.Duration) <-chan time.Time
}

// SystemClock e a implementacao de producao.
type SystemClock struct{}

func (SystemClock) Now() time.Time                         { return time.Now() }
func (SystemClock) Since(t time.Time) time.Duration        { return time.Since(t) }
func (SystemClock) After(d time.Duration) <-chan time.Time { return time.After(d) }
