//go:build !windows

package win32

import (
	"context"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Injector e o stub de plataforma, para que o build e os testes rodem fora do
// Windows. Ver inject_windows.go para o contrato real.
type Injector struct{}

var _ ports.TextInjector = (*Injector)(nil)
var _ ports.Clipboard = (*Injector)(nil)

// New cria o stub.
func New() *Injector { return &Injector{} }

func (i *Injector) Inject(context.Context, string, ports.InjectOptions) error {
	return domain.Wrap("win32.Inject", "a colagem de texto existe apenas no Windows", domain.ErrUnsupportedPlatform)
}

func (i *Injector) FocusInfo(context.Context) (ports.FocusTarget, error) {
	return ports.FocusTarget{}, domain.Wrap("win32.FocusInfo",
		"a janela em foco existe apenas no Windows", domain.ErrUnsupportedPlatform)
}

func (i *Injector) Snapshot(context.Context) (ports.Snapshot, error) {
	return ports.Snapshot{}, domain.Wrap("win32.Snapshot",
		"o clipboard do Windows nao esta disponivel", domain.ErrUnsupportedPlatform)
}

func (i *Injector) SetText(context.Context, string) error {
	return domain.Wrap("win32.SetText", "o clipboard do Windows nao esta disponivel", domain.ErrUnsupportedPlatform)
}

func (i *Injector) Restore(context.Context, ports.Snapshot) error {
	return domain.Wrap("win32.Restore", "o clipboard do Windows nao esta disponivel", domain.ErrUnsupportedPlatform)
}
