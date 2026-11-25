//go:build windows

package win32

import (
	"fmt"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Este arquivo concentra as ligacoes Win32 do injetor. Fica separado de
// inject_windows.go para que a logica de colagem se leia como logica, e nao
// como uma sequencia de .Call() com uintptr.
//
// Nada aqui usa cgo: tudo passa por LazyDLL/LazyProc, que e o que permite
// compilar o projeto em Linux (ADR-009) e manter o build cruzado no CI.

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procGetWindowTextW           = user32.NewProc("GetWindowTextW")
	procGetWindowThreadProcessID = user32.NewProc("GetWindowThreadProcessId")
	procSendInput                = user32.NewProc("SendInput")
	procMapVirtualKeyW           = user32.NewProc("MapVirtualKeyW")

	procOpenClipboard            = user32.NewProc("OpenClipboard")
	procCloseClipboard           = user32.NewProc("CloseClipboard")
	procEmptyClipboard           = user32.NewProc("EmptyClipboard")
	procGetClipboardData         = user32.NewProc("GetClipboardData")
	procSetClipboardData         = user32.NewProc("SetClipboardData")
	procEnumClipboardFormats     = user32.NewProc("EnumClipboardFormats")
	procRegisterClipboardFormatW = user32.NewProc("RegisterClipboardFormatW")
	procGetClipboardFormatNameW  = user32.NewProc("GetClipboardFormatNameW")

	procGlobalAlloc   = kernel32.NewProc("GlobalAlloc")
	procGlobalFree    = kernel32.NewProc("GlobalFree")
	procGlobalLock    = kernel32.NewProc("GlobalLock")
	procGlobalUnlock  = kernel32.NewProc("GlobalUnlock")
	procGlobalSize    = kernel32.NewProc("GlobalSize")
	procRtlMoveMemory = kernel32.NewProc("RtlMoveMemory")
)

// Constantes do Win32 usadas aqui. Declaradas com o nome original para que
// quem conferir contra a documentacao da Microsoft encontre o termo exato.
const (
	inputKeyboard uint32 = 1

	keyEventFKeyUp   uint32 = 0x0002
	keyEventFUnicode uint32 = 0x0004

	vkControl uint32 = 0x11
	vkV       uint32 = 0x56

	mapVkToVsc uintptr = 0

	gmemMoveable uintptr = 0x0002

	cfText        uint32 = 1
	cfOEMText     uint32 = 7
	cfUnicodeText uint32 = 13
	cfLocale      uint32 = 16
	cfDIB         uint32 = 8
	cfDIBV5       uint32 = 17
	cfHDrop       uint32 = 15
)

// keyInput espelha INPUT na variante de teclado.
//
// O tamanho de INPUT e ditado pela MAIOR variante da uniao (MOUSEINPUT), e
// SendInput rejeita a chamada se cbSize nao casar: por isso os 8 bytes finais
// de preenchimento, que dao os 40 bytes do amd64.
//
// wScan nao e um campo morto aqui (ao contrario do prototipo, que so precisava
// de wVk): ver sendCtrlV para o motivo de preenche-lo.
type keyInput struct {
	typ     uint32
	_       uint32 // preenchimento de alinhamento da uniao
	wVk     uint16
	wScan   uint16
	dwFlags uint32
	time    uint32
	_       uint32  // preenchimento antes de dwExtraInfo
	_       uintptr // dwExtraInfo
	_       [8]byte // INPUT e dimensionado por MOUSEINPUT
}

// Assercao de layout verificada pelo COMPILADOR. Este struct vai por ponteiro
// para o Win32; um tamanho errado faz SendInput recusar a chamada por cbSize,
// e silenciosamente nada e colado. Se o layout mudar, o build quebra aqui em
// vez de falhar na maquina do usuario.
var _ [unsafe.Sizeof(keyInput{})]byte = [40]byte{}

// sendInputs envia os eventos em UMA chamada de SendInput.
//
// Uma chamada por bloco, e nao uma por evento, porque o Windows garante que os
// eventos de uma mesma chamada nao sao intercalados com entrada de outro
// processo. Mandar Ctrl-down e V-down separados abriria uma janela para o
// usuario (ou outro app) soltar o Ctrl no meio, e o destino receberia um "v"
// solto em vez de uma colagem.
func sendInputs(events []keyInput) error {
	if len(events) == 0 {
		return nil
	}
	n, _, errno := procSendInput.Call(
		uintptr(len(events)),
		uintptr(unsafe.Pointer(&events[0])),
		unsafe.Sizeof(keyInput{}),
	)
	if int(n) != len(events) {
		// SendInput devolve quantos eventos inseriu. Menos que o pedido
		// significa bloqueio (normalmente UIPI) ou parametro invalido.
		return fmt.Errorf("SendInput inseriu %d de %d eventos: %w", n, len(events), errno)
	}
	return nil
}

// scanCode traduz um virtual-key no scancode do teclado atual.
// Zero quando o mapeamento falha, o que e aceitavel: ver sendCtrlV.
func scanCode(vk uint32) uint16 {
	r, _, _ := procMapVirtualKeyW.Call(uintptr(vk), mapVkToVsc)
	return uint16(r)
}

// globalBytes copia para o heap do Go o conteudo de um HGLOBAL do clipboard.
//
// A copia sai por RtlMoveMemory, e nao por unsafe.Slice sobre o endereco
// devolvido por GlobalLock: converter em unsafe.Pointer um uintptr vindo de
// syscall viola as regras do coletor de lixo do Go, e o `go vet` reprova
// ("possible misuse of unsafe.Pointer"). Com o destino sendo um ponteiro Go de
// verdade e a origem um uintptr simples, nenhuma conversao proibida acontece.
func globalBytes(h uintptr) ([]byte, error) {
	size, _, _ := procGlobalSize.Call(h)
	if size == 0 {
		return nil, nil
	}
	p, _, errno := procGlobalLock.Call(h)
	if p == 0 {
		return nil, fmt.Errorf("GlobalLock: %w", errno)
	}
	defer procGlobalUnlock.Call(h)

	buf := make([]byte, size)
	if err := procRtlMoveMemory.Find(); err != nil {
		return nil, fmt.Errorf("RtlMoveMemory indisponivel: %w", err)
	}
	procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&buf[0])), p, size)
	return buf, nil
}

// newGlobalFrom aloca um HGLOBAL movivel com uma copia de b.
//
// O chamador que entregar o handle a SetClipboardData com SUCESSO nao deve
// liberta-lo: a partir dali a memoria pertence ao sistema. Se SetClipboardData
// falhar, o handle vaza se ninguem chamar GlobalFree — por isso todos os
// chamadores aqui tratam esse caso.
func newGlobalFrom(b []byte) (uintptr, error) {
	if len(b) == 0 {
		return 0, fmt.Errorf("bloco vazio")
	}
	h, _, errno := procGlobalAlloc.Call(gmemMoveable, uintptr(len(b)))
	if h == 0 {
		return 0, fmt.Errorf("GlobalAlloc(%d): %w", len(b), errno)
	}
	p, _, errno := procGlobalLock.Call(h)
	if p == 0 {
		procGlobalFree.Call(h)
		return 0, fmt.Errorf("GlobalLock: %w", errno)
	}
	if err := procRtlMoveMemory.Find(); err != nil {
		procGlobalUnlock.Call(h)
		procGlobalFree.Call(h)
		return 0, fmt.Errorf("RtlMoveMemory indisponivel: %w", err)
	}
	procRtlMoveMemory.Call(p, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	procGlobalUnlock.Call(h)
	return h, nil
}

// htmlFormat e rtfFormat sao ids de formatos REGISTRADOS, nao constantes CF_*:
// o Windows atribui o numero dinamicamente, igual para todos os processos da
// sessao. OnceValue para que o registro aconteca no primeiro uso, e nao no
// init do pacote — carregar user32 so porque o binario foi importado seria
// efeito colateral indesejado. Zero significa registro falhado, e ai o formato
// simplesmente nao entra no snapshot.
var (
	htmlFormat = sync.OnceValue(func() uint32 { return registerFormat("HTML Format") })
	rtfFormat  = sync.OnceValue(func() uint32 { return registerFormat("Rich Text Format") })
)

func registerFormat(name string) uint32 {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0
	}
	r, _, _ := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(p)))
	return uint32(r)
}

// formatName devolve o nome de um formato para mensagens de diagnostico.
// Vazio quando o formato nao tem nome registrado (os CF_* padrao nao tem).
func formatName(id uint32) string {
	var buf [128]uint16
	n, _, _ := procGetClipboardFormatNameW.Call(uintptr(id), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

// windowTitle le o titulo da janela. Vazio e um resultado legitimo (muita
// janela nao tem titulo), por isso o erro nao e propagado.
func windowTitle(hwnd uintptr) string {
	var buf [512]uint16
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}
