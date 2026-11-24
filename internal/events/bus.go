// Package events implementa o EventSink com a politica de backpressure exigida
// pela UI: niveis de audio sao descartaveis, estado e texto nao sao.
package events

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/ports"
	"github.com/Diniz-J/lunna-speak/internal/uibridge"
)

// discardable lista os tipos de evento que podem ser perdidos sem prejuizo
// funcional. Tudo o que nao esta aqui e tratado como confiavel.
var discardable = map[string]bool{
	uibridge.EventAudioLevels:       true,
	uibridge.EventTranscriptPartial: true,
}

// Bus e um EventSink em memoria com fila limitada.
//
// Politica, na ordem:
//  1. se cabe na fila, enfileira;
//  2. se nao cabe e o evento e descartavel, descarta o evento NOVO (manter o
//     quadro antigo custa o mesmo e evita embaralhar a ordem);
//  3. se nao cabe e o evento e confiavel, remove o descartavel mais antigo da
//     fila para abrir espaco;
//  4. se nao ha descartavel para remover, descarta o confiavel mais antigo e
//     incrementa o contador de perda critica (visivel no diagnostico).
type Bus struct {
	mu    sync.Mutex
	queue []ports.Event
	cap   int
	seq   uint64

	dropped      atomic.Uint64
	criticalLoss atomic.Uint64

	// notify acorda o consumidor sem bloquear o produtor.
	notify chan struct{}
	closed bool
}

// DefaultCapacity e o tamanho padrao da fila: ~8 segundos de niveis a 30 fps,
// folga suficiente para a UI engasgar durante um repaint sem perder estado.
const DefaultCapacity = 256

// New cria um Bus. capacity <= 0 usa DefaultCapacity.
func New(capacity int) *Bus {
	if capacity <= 0 {
		capacity = DefaultCapacity
	}
	return &Bus{
		queue:  make([]ports.Event, 0, capacity),
		cap:    capacity,
		notify: make(chan struct{}, 1),
	}
}

var _ ports.EventSink = (*Bus)(nil)

// Publish implementa ports.EventSink. Nunca bloqueia.
func (b *Bus) Publish(eventType string, payload any) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	if len(b.queue) >= b.cap {
		if discardable[eventType] {
			b.mu.Unlock()
			b.dropped.Add(1)
			return
		}
		if !b.evictOldestDiscardableLocked() {
			b.queue = b.queue[1:]
			b.criticalLoss.Add(1)
		}
		b.dropped.Add(1)
	}
	b.seq++
	b.queue = append(b.queue, ports.Event{
		Type:    eventType,
		Seq:     b.seq,
		TS:      time.Now().UnixMilli(),
		Payload: payload,
	})
	b.mu.Unlock()

	select {
	case b.notify <- struct{}{}:
	default:
	}
}

// evictOldestDiscardableLocked remove o primeiro descartavel da fila.
// Pressupoe b.mu travado.
func (b *Bus) evictOldestDiscardableLocked() bool {
	for i, e := range b.queue {
		if discardable[e.Type] {
			b.queue = append(b.queue[:i], b.queue[i+1:]...)
			return true
		}
	}
	return false
}

// Drain devolve e limpa a fila. O consumidor (a camada Wails) chama em um loop
// acordado por Notify.
func (b *Bus) Drain() []ports.Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.queue) == 0 {
		return nil
	}
	out := make([]ports.Event, len(b.queue))
	copy(out, b.queue)
	b.queue = b.queue[:0]
	return out
}

// Notify e o canal de acordar o consumidor.
func (b *Bus) Notify() <-chan struct{} { return b.notify }

// Dropped implementa ports.EventSink.
func (b *Bus) Dropped() uint64 { return b.dropped.Load() }

// CriticalLoss conta eventos confiaveis perdidos. Deveria ficar em zero; se
// subir, a UI esta travada e isso aparece no diagnostico.
func (b *Bus) CriticalLoss() uint64 { return b.criticalLoss.Load() }

// Close impede novas publicacoes. Idempotente.
func (b *Bus) Close() {
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
}
