//go:build windows

package win32

import (
	"context"
	"sync"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Listener implementa ports.HotkeyListener no Windows.
type Listener struct {
	mu sync.Mutex
	// events tem buffer pequeno: perder um press e preferivel a travar o
	// bombeamento de mensagens do Windows (ver doc.go).
	events chan ports.HotkeyEvent
	// requests leva pedidos de registro para o thread que roda Run.
	requests chan registerRequest
	// pollMillis e o intervalo de GetAsyncKeyState para detectar o release.
	pollMillis int
	closed     bool
}

type registerRequest struct {
	binding    ports.Binding
	unregister bool
	reply      chan error
}

var _ ports.HotkeyListener = (*Listener)(nil)

// New cria o listener. pollMillis vem de config.Hotkeys.ReleasePollMillis.
func New(pollMillis int) *Listener {
	if pollMillis <= 0 {
		pollMillis = 15
	}
	return &Listener{
		events:     make(chan ports.HotkeyEvent, 8),
		requests:   make(chan registerRequest, 4),
		pollMillis: pollMillis,
	}
}

// Register implementa ports.HotkeyListener.
//
// Valida o combo imediatamente (erro de configuracao aparece na hora) e
// delega o RegisterHotKey para o thread de Run.
func (l *Listener) Register(ctx context.Context, b ports.Binding) error {
	if _, err := ParseCombo(b.Combo); err != nil {
		return err
	}
	return l.send(ctx, registerRequest{binding: b})
}

// Unregister implementa ports.HotkeyListener.
func (l *Listener) Unregister(ctx context.Context, a ports.HotkeyAction) error {
	return l.send(ctx, registerRequest{binding: ports.Binding{Action: a}, unregister: true})
}

func (l *Listener) send(ctx context.Context, req registerRequest) error {
	req.reply = make(chan error, 1)
	select {
	case l.requests <- req:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-req.reply:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Events implementa ports.HotkeyListener.
func (l *Listener) Events() <-chan ports.HotkeyEvent { return l.events }

// Run implementa ports.HotkeyListener.
//
// TODO(impl): esta e a parte mais sensivel do adaptador. Passos:
//
//  1. runtime.LockOSThread() + defer runtime.UnlockOSThread(): RegisterHotKey e
//     a fila de mensagens pertencem a ESTE thread do SO.
//  2. laco com PeekMessageW(..., PM_REMOVE) + espera curta
//     (MsgWaitForMultipleObjects com o timeout de pollMillis), para atender ao
//     mesmo tempo: mensagens do Windows, pedidos de registro e o polling de
//     release.
//  3. ao receber WM_HOTKEY (0x0312): identificar a acao pelo id registrado,
//     publicar KindPressed e marcar a tecla como "segurada".
//  4. enquanto houver tecla segurada: a cada pollMillis, GetAsyncKeyState(vk);
//     quando o bit 0x8000 cair, publicar KindReleased.
//  5. no encerramento: UnregisterHotKey de todos os ids.
//
// Observacao: NAO usar GetMessageW, que bloqueia sem timeout e impediria o
// polling do release.
func (l *Listener) Run(ctx context.Context) error {
	return domain.Wrap("win32.Run",
		"listener de atalhos globais ainda nao implementado", domain.ErrNotImplemented)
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
