package ports

import (
	"context"
	"time"
)

// ClipboardFormat identifica um formato do clipboard do Windows que precisa ser
// preservado na restauracao.
type ClipboardFormat uint32

// Snapshot guarda o conteudo anterior do clipboard para restauracao.
//
// Contrato: o snapshot e opaco e pode ser grande (uma imagem colada). O
// adaptador tem liberdade para guardar apenas os formatos que sabe restaurar e
// marcar Lossy = true; a UI avisa o usuario uma unica vez quando isso acontece.
type Snapshot struct {
	Formats map[ClipboardFormat][]byte
	Lossy   bool
	TakenAt time.Time
	// Empty indica que o clipboard estava vazio; restaurar significa limpar.
	Empty bool
}

// Clipboard abstrai o clipboard do Windows.
//
// Contrato:
//   - O clipboard e um recurso global com lock: OpenClipboard pode falhar
//     porque outro processo o tem aberto. Toda operacao faz retry com backoff
//     curto (ate ~200 ms) e depois retorna ErrClipboardLocked.
//   - Snapshot/Restore devem ser chamados em par pelo mesmo ciclo. Restore e
//     best-effort: falhar nao invalida o ditado, apenas gera aviso.
type Clipboard interface {
	Snapshot(ctx context.Context) (Snapshot, error)
	SetText(ctx context.Context, text string) error
	Restore(ctx context.Context, s Snapshot) error
}

// InjectMethod escolhe como o texto chega no app em foco.
type InjectMethod string

const (
	// MethodPaste: clipboard + Ctrl+V. Rapido e correto para qualquer tamanho
	// de texto. Padrao.
	MethodPaste InjectMethod = "paste"
	// MethodType: SendInput tecla por tecla (KEYEVENTF_UNICODE). Reserva para
	// apps que ignoram Ctrl+V; lento e sujeito a perda de teclas.
	MethodType InjectMethod = "type"
)

// InjectOptions parametriza uma entrega.
type InjectOptions struct {
	Method InjectMethod
	// RestoreClipboard liga a restauracao do conteudo anterior.
	RestoreClipboard bool
	// RestoreDelay e a espera antes de restaurar. Necessaria porque o Ctrl+V e
	// assincrono: o app de destino le o clipboard depois de receber a tecla.
	// Restaurar cedo cola o conteudo antigo. Padrao: 150 ms.
	RestoreDelay time.Duration
	// TypeInterval e a pausa entre teclas em MethodType.
	TypeInterval time.Duration
}

// FocusTarget descreve a janela que vai receber o texto. Usado para o modo
// prompt automatico (terminal/IDE) e para o historico.
type FocusTarget struct {
	HWND       uintptr
	ProcessID  uint32
	Executable string // "WindowsTerminal.exe", "code.exe"
	Title      string
	// Elevated indica processo com privilegio maior que o nosso: SendInput
	// sera silenciosamente ignorado pelo UIPI do Windows. O app detecta isso
	// ANTES de colar e avisa, em vez de parecer quebrado.
	Elevated bool
}

// TextInjector entrega texto na janela em foco.
//
// Contrato:
//   - Inject nao altera o foco. O pop-up do atalho usa WS_EX_NOACTIVATE
//     exatamente para que a janela de destino continue sendo a ativa.
//   - A sequencia e: FocusInfo -> Snapshot -> SetText -> SendInput(Ctrl+V) ->
//     sleep(RestoreDelay) -> Restore. Um unico ciclo por vez (o orquestrador
//     garante); o adaptador ainda serializa internamente por seguranca.
//   - ctx cancelado antes do SendInput aborta sem efeito colateral; depois do
//     SendInput a colagem ja aconteceu e apenas a restauracao e interrompida.
//
// Erros esperados: ErrNoFocusTarget, ErrClipboardLocked,
// ErrUnsupportedPlatform. Quando Elevated e true, retorna erro com Hint
// explicando que o app precisa rodar como administrador para colar ali.
type TextInjector interface {
	Inject(ctx context.Context, text string, opts InjectOptions) error
	FocusInfo(ctx context.Context) (FocusTarget, error)
}
