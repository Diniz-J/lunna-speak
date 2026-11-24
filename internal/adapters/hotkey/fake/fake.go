// Package fake implementa ports.HotkeyListener sem Win32, para testes.
package fake

import (
	"context"
	"sync"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Listener permite injetar eventos de atalho a mao.
type Listener struct {
	mu       sync.Mutex
	events   chan ports.HotkeyEvent
	bindings map[ports.HotkeyAction]string
	// ConflictOn faz Register falhar para esta acao, simulando atalho ja tomado.
	ConflictOn ports.HotkeyAction
	closed     bool
}

var _ ports.HotkeyListener = (*Listener)(nil)

// New cria o listener.
func New() *Listener {
	return &Listener{
		events:   make(chan ports.HotkeyEvent, 8),
		bindings: map[ports.HotkeyAction]string{},
	}
}

// Register implementa ports.HotkeyListener.
func (l *Listener) Register(_ context.Context, b ports.Binding) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if b.Action == l.ConflictOn {
		return domain.Wrap("fake.Register", "atalho ja em uso", domain.ErrHotkeyConflict)
	}
	l.bindings[b.Action] = b.Combo
	return nil
}

// Unregister implementa ports.HotkeyListener.
func (l *Listener) Unregister(_ context.Context, a ports.HotkeyAction) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.bindings, a)
	return nil
}

// Events implementa ports.HotkeyListener.
func (l *Listener) Events() <-chan ports.HotkeyEvent { return l.events }

// Run implementa ports.HotkeyListener: so espera o ctx.
func (l *Listener) Run(ctx context.Context) error {
	<-ctx.Done()
	return nil
}

// Close implementa ports.HotkeyListener.
func (l *Listener) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.closed {
		close(l.events)
		l.closed = true
	}
	return nil
}

// Emit injeta um evento. Bloqueia por no maximo 1 s para nao pendurar o teste.
func (l *Listener) Emit(a ports.HotkeyAction, k ports.HotkeyKind) {
	select {
	case l.events <- ports.HotkeyEvent{Action: a, Kind: k, At: time.Now()}:
	case <-time.After(time.Second):
	}
}

// PressDictate e um atalho de conveniencia para os testes.
func (l *Listener) PressDictate()   { l.Emit(ports.ActionDictate, ports.KindPressed) }
func (l *Listener) ReleaseDictate() { l.Emit(ports.ActionDictate, ports.KindReleased) }
