// Package fake implementa ports.TextInjector e ports.Clipboard em memoria.
//
// Alem de servir aos testes, documenta por contrato a ordem exigida da
// colagem: snapshot -> set -> paste -> restore. O fake registra a sequencia em
// Calls para que o teste possa afirmar essa ordem.
package fake

import (
	"context"
	"sync"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Injector guarda o que foi "colado".
type Injector struct {
	mu sync.Mutex
	// Pasted acumula os textos entregues, em ordem.
	Pasted []string
	// Calls registra a sequencia de operacoes do clipboard.
	Calls []string
	// Target e devolvido por FocusInfo.
	Target ports.FocusTarget
	// FailWith, quando nao nil, faz Inject falhar.
	FailWith error
	// FocusErr, quando nao nil, faz FocusInfo falhar.
	FocusErr error
	// ClipboardContents simula o conteudo anterior do clipboard.
	ClipboardContents string
}

var _ ports.TextInjector = (*Injector)(nil)
var _ ports.Clipboard = (*Injector)(nil)

// New cria o injetor fake com um alvo de foco generico.
func New() *Injector {
	return &Injector{Target: ports.FocusTarget{Executable: "notepad.exe", Title: "Sem titulo"}}
}

// Inject implementa ports.TextInjector.
func (i *Injector) Inject(ctx context.Context, text string, opts ports.InjectOptions) error {
	if i.FailWith != nil {
		return i.FailWith
	}
	snap, err := i.Snapshot(ctx)
	if err != nil {
		return err
	}
	if err := i.SetText(ctx, text); err != nil {
		return err
	}

	i.mu.Lock()
	i.Calls = append(i.Calls, "paste")
	i.Pasted = append(i.Pasted, text)
	i.mu.Unlock()

	if opts.RestoreClipboard {
		// O fake nao dorme RestoreDelay: testes nao devem esperar 150 ms.
		return i.Restore(ctx, snap)
	}
	return nil
}

// FocusInfo implementa ports.TextInjector.
func (i *Injector) FocusInfo(context.Context) (ports.FocusTarget, error) {
	if i.FocusErr != nil {
		return ports.FocusTarget{}, i.FocusErr
	}
	return i.Target, nil
}

// Snapshot implementa ports.Clipboard.
func (i *Injector) Snapshot(context.Context) (ports.Snapshot, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.Calls = append(i.Calls, "snapshot")
	return ports.Snapshot{
		Formats: map[ports.ClipboardFormat][]byte{1: []byte(i.ClipboardContents)},
		Empty:   i.ClipboardContents == "",
		TakenAt: time.Now(),
	}, nil
}

// SetText implementa ports.Clipboard.
func (i *Injector) SetText(_ context.Context, text string) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.Calls = append(i.Calls, "set")
	i.ClipboardContents = text
	return nil
}

// Restore implementa ports.Clipboard.
func (i *Injector) Restore(_ context.Context, s ports.Snapshot) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.Calls = append(i.Calls, "restore")
	if s.Empty {
		i.ClipboardContents = ""
		return nil
	}
	i.ClipboardContents = string(s.Formats[1])
	return nil
}

// Texts devolve uma copia dos textos colados.
func (i *Injector) Texts() []string {
	i.mu.Lock()
	defer i.mu.Unlock()
	out := make([]string, len(i.Pasted))
	copy(out, i.Pasted)
	return out
}

// Sequence devolve uma copia da sequencia de chamadas.
func (i *Injector) Sequence() []string {
	i.mu.Lock()
	defer i.mu.Unlock()
	out := make([]string, len(i.Calls))
	copy(out, i.Calls)
	return out
}

// Elevated marca o alvo como processo elevado, para testar a mensagem de erro.
func (i *Injector) Elevated() *Injector {
	i.Target.Elevated = true
	i.FailWith = domain.Wrap("fake.Inject",
		"a janela em foco roda como administrador; execute o lunna-speak como administrador para colar nela",
		domain.ErrNoFocusTarget)
	return i
}
