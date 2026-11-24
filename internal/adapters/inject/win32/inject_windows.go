//go:build windows

package win32

import (
	"context"
	"sync"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Injector implementa ports.TextInjector e ports.Clipboard no Windows.
//
// Serializa internamente: duas colagens simultaneas embaralhariam o clipboard
// e a restauracao.
type Injector struct {
	mu sync.Mutex
	// warnedLossy evita repetir o aviso de clipboard nao restauravel.
	warnedLossy bool
}

var _ ports.TextInjector = (*Injector)(nil)
var _ ports.Clipboard = (*Injector)(nil)

// New cria o injetor.
func New() *Injector { return &Injector{} }

// clipboardRetry e a politica de retry do OpenClipboard. Totaliza ~200 ms, o
// que cobre o caso comum (outro app abriu o clipboard por um instante) sem
// travar o ciclo de ditado.
var clipboardRetry = []time.Duration{0, 10 * time.Millisecond, 20 * time.Millisecond,
	40 * time.Millisecond, 60 * time.Millisecond, 80 * time.Millisecond}

// Inject implementa ports.TextInjector.
//
// Sequencia obrigatoria (testada contra o fake em internal/app):
//
//	FocusInfo -> Snapshot -> SetText -> SendInput(Ctrl+V) -> sleep -> Restore
//
// TODO(impl):
//  1. FocusInfo e recusar se Elevated (erro com Hint explicativo);
//  2. Snapshot do clipboard;
//  3. SetText (CF_UNICODETEXT via GlobalAlloc/SetClipboardData);
//  4. SendInput com 4 eventos: Ctrl down, V down, V up, Ctrl up — com
//     KEYEVENTF_SCANCODE e o scancode correto, porque alguns jogos e
//     terminais ignoram eventos sem scancode;
//  5. esperar opts.RestoreDelay e restaurar (best-effort).
func (i *Injector) Inject(ctx context.Context, text string, opts ports.InjectOptions) error {
	if text == "" {
		return nil
	}
	i.mu.Lock()
	defer i.mu.Unlock()

	switch opts.Method {
	case ports.MethodType:
		return i.typeText(ctx, text, opts)
	case ports.MethodPaste, "":
		return i.pasteText(ctx, text, opts)
	default:
		return domain.Wrap("win32.Inject", "metodo de entrega desconhecido: "+string(opts.Method),
			domain.ErrInvalidConfig)
	}
}

// pasteText implementa o caminho clipboard + Ctrl+V.
func (i *Injector) pasteText(ctx context.Context, text string, opts ports.InjectOptions) error {
	return domain.Wrap("win32.pasteText", "colagem via clipboard ainda nao implementada", domain.ErrNotImplemented)
}

// typeText implementa o caminho SendInput tecla por tecla (KEYEVENTF_UNICODE).
//
// Reserva para apps que ignoram Ctrl+V. Cada rune vira um par down/up com
// wVk = 0 e wScan = rune; pares surrogate (emoji) precisam de dois eventos.
func (i *Injector) typeText(ctx context.Context, text string, opts ports.InjectOptions) error {
	return domain.Wrap("win32.typeText", "digitacao tecla por tecla ainda nao implementada", domain.ErrNotImplemented)
}

// FocusInfo implementa ports.TextInjector.
//
// TODO(impl): GetForegroundWindow -> GetWindowThreadProcessId ->
// OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION) ->
// QueryFullProcessImageNameW (executavel) + GetTokenInformation/TokenIntegrityLevel
// (para preencher Elevated comparando com o nivel do proprio processo).
func (i *Injector) FocusInfo(ctx context.Context) (ports.FocusTarget, error) {
	return ports.FocusTarget{}, domain.Wrap("win32.FocusInfo",
		"leitura da janela em foco ainda nao implementada", domain.ErrNotImplemented)
}

// Snapshot implementa ports.Clipboard.
//
// TODO(impl): OpenClipboard (com clipboardRetry) -> EnumClipboardFormats ->
// copiar os formatos conhecidos (CF_UNICODETEXT, CF_HTML, CF_BITMAP) ->
// CloseClipboard. Formatos desconhecidos marcam Lossy = true.
func (i *Injector) Snapshot(ctx context.Context) (ports.Snapshot, error) {
	return ports.Snapshot{}, domain.Wrap("win32.Snapshot",
		"leitura do clipboard ainda nao implementada", domain.ErrNotImplemented)
}

// SetText implementa ports.Clipboard.
func (i *Injector) SetText(ctx context.Context, text string) error {
	return domain.Wrap("win32.SetText",
		"escrita no clipboard ainda nao implementada", domain.ErrNotImplemented)
}

// Restore implementa ports.Clipboard. Best-effort por contrato: falhar aqui
// nao invalida o ditado que ja foi colado.
func (i *Injector) Restore(ctx context.Context, s ports.Snapshot) error {
	return domain.Wrap("win32.Restore",
		"restauracao do clipboard ainda nao implementada", domain.ErrNotImplemented)
}
