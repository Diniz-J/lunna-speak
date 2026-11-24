//go:build !windows

package win32

import (
	"context"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Listener e o stub de plataforma. Existe para que `go build ./...` e os
// testes de ParseCombo rodem em Linux/macOS no CI de desenvolvimento; o app so
// e distribuido para Windows.
type Listener struct {
	events chan ports.HotkeyEvent
}

var _ ports.HotkeyListener = (*Listener)(nil)

// New cria o stub.
func New(pollMillis int) *Listener {
	return &Listener{events: make(chan ports.HotkeyEvent)}
}

func (l *Listener) Register(context.Context, ports.Binding) error {
	return domain.Wrap("win32.Register", "atalhos globais existem apenas no Windows", domain.ErrUnsupportedPlatform)
}

func (l *Listener) Unregister(context.Context, ports.HotkeyAction) error {
	return domain.Wrap("win32.Unregister", "atalhos globais existem apenas no Windows", domain.ErrUnsupportedPlatform)
}

func (l *Listener) Events() <-chan ports.HotkeyEvent { return l.events }

func (l *Listener) Run(ctx context.Context) error {
	<-ctx.Done()
	return nil
}

func (l *Listener) Close() error { return nil }
