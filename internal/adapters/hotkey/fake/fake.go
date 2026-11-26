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
	// Taken lista combos que "outro programa" ja tem.
	Taken  map[string]bool
	closed bool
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
	for acao, combo := range l.bindings {
		if acao != b.Action && combo == b.Combo {
			return domain.Wrap("fake.Register", "atalho de outra acao", domain.ErrHotkeyOwn)
		}
	}
	if l.Taken[b.Combo] {
		// Como no adaptador real, a tentativa ja removeu o atalho anterior.
		delete(l.bindings, b.Action)
		return domain.Wrap("fake.Register", "atalho ja em uso", domain.ErrHotkeyConflict)
	}
	l.bindings[b.Action] = b.Combo
	return nil
}

// Combo devolve o atalho registrado para a acao, ou vazio.
func (l *Listener) Combo(a ports.HotkeyAction) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.bindings[a]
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
	l.EmitEm(a, k, time.Now())
}

// EmitEm publica um evento com o instante escolhido.
//
// Existe para o teste medir o TEMPO DE TECLA (hotkeys.minHoldMs) sem dormir:
// um press e um release a 500 ms de distancia sao dois carimbos de tempo, nao
// meio segundo de espera multiplicado por cada caso de teste.
func (l *Listener) EmitEm(a ports.HotkeyAction, k ports.HotkeyKind, em time.Time) {
	select {
	case l.events <- ports.HotkeyEvent{Action: a, Kind: k, At: em}:
	case <-time.After(time.Second):
	}
}

// PressDictate e um atalho de conveniencia para os testes.
func (l *Listener) PressDictate()   { l.Emit(ports.ActionDictate, ports.KindPressed) }
func (l *Listener) ReleaseDictate() { l.Emit(ports.ActionDictate, ports.KindReleased) }
