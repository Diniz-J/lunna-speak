//go:build windows

package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procRegisterClassExW           = user32.NewProc("RegisterClassExW")
	procUnregisterClassW           = user32.NewProc("UnregisterClassW")
	procCreateWindowExW            = user32.NewProc("CreateWindowExW")
	procDestroyWindow              = user32.NewProc("DestroyWindow")
	procDefWindowProcW             = user32.NewProc("DefWindowProcW")
	procShowWindow                 = user32.NewProc("ShowWindow")
	procSetWindowPos               = user32.NewProc("SetWindowPos")
	procSetLayeredWindowAttributes = user32.NewProc("SetLayeredWindowAttributes")
	procPeekMessageW               = user32.NewProc("PeekMessageW")
	procTranslateMessage           = user32.NewProc("TranslateMessage")
	procDispatchMessageW           = user32.NewProc("DispatchMessageW")
	procGetForegroundWindow        = user32.NewProc("GetForegroundWindow")
	procGetActiveWindow            = user32.NewProc("GetActiveWindow")
	procGetWindowTextW             = user32.NewProc("GetWindowTextW")
	procGetWindowThreadProcessID   = user32.NewProc("GetWindowThreadProcessId")
	procGetSystemMetrics           = user32.NewProc("GetSystemMetrics")
	procSendInput                  = user32.NewProc("SendInput")
	procOpenClipboard              = user32.NewProc("OpenClipboard")
	procCloseClipboard             = user32.NewProc("CloseClipboard")
	procEmptyClipboard             = user32.NewProc("EmptyClipboard")
	procSetClipboardData           = user32.NewProc("SetClipboardData")

	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	procGlobalAlloc      = kernel32.NewProc("GlobalAlloc")
	procGlobalLock       = kernel32.NewProc("GlobalLock")
	procGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
	procRtlMoveMemory    = kernel32.NewProc("RtlMoveMemory")
)

// Estilos e mensagens do Win32 usados aqui. Cada um dos quatro estilos
// estendidos do pop-up existe por um motivo distinto, registrado no ADR-001:
//
//	WS_EX_NOACTIVATE  nao ativa a janela ao aparecer — o requisito duro
//	WS_EX_TOPMOST     fica sobre a janela de destino
//	WS_EX_TOOLWINDOW  fora do Alt+Tab e da barra de tarefas
//	WS_EX_LAYERED     permite transparencia
//	WS_POPUP          sem borda e sem barra de titulo
const (
	wsExNoActivate = 0x08000000
	wsExTopmost    = 0x00000008
	wsExToolWindow = 0x00000080
	wsExLayered    = 0x00080000

	wsPopup   = 0x80000000
	wsChild   = 0x40000000
	wsVisible = 0x10000000
	wsBorder  = 0x00800000

	csHRedraw = 0x0002
	csVRedraw = 0x0001

	// SW_SHOWNOACTIVATE e critico: SW_SHOW ativaria a janela e reprovaria o
	// experimento por culpa da chamada, nao do estilo.
	swShowNoActivate = 4

	swpNoActivate = 0x0010
	swpNoMove     = 0x0002
	swpNoSize     = 0x0001
	swpShowWindow = 0x0040

	wmActivate      = 0x0006
	wmSetFocus      = 0x0007
	wmMouseActivate = 0x0021

	// Recusar a ativacao no clique: sem isto, clicar no pop-up o ativaria
	// mesmo com WS_EX_NOACTIVATE.
	maNoActivate = 3

	lwaAlpha = 0x00000002

	// COLOR_WINDOW+1 como hbrBackground evita depender do gdi32 so para ter
	// um fundo pintado.
	colorWindowBrush = 6

	pmRemove = 0x0001

	smCxScreen = 0
	smCyScreen = 1

	cfUnicodeText = 13
	gmemMoveable  = 0x0002

	inputKeyboard  = 1
	keyEventFKeyUp = 0x0002
	vkControl      = 0x11
	vkV            = 0x56

	popupW = 420
	popupH = 92
)

// hwndTopmost e (HWND)-1 em SetWindowPos.
var hwndTopmost = ^uintptr(0)

// wndClassExW espelha WNDCLASSEXW. Os campos que nao usamos ficam como `_`
// para a disposicao de memoria continuar exata (80 bytes no amd64) sem
// declarar campo morto.
type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	_             int32 // cbClsExtra
	_             int32 // cbWndExtra
	hInstance     windows.Handle
	_             windows.Handle // hIcon
	_             windows.Handle // hCursor
	hbrBackground windows.Handle
	_             *uint16 // lpszMenuName
	lpszClassName *uint16
	_             windows.Handle // hIconSm
}

// keyInput espelha INPUT na variante de teclado. O tamanho de INPUT e ditado
// pela maior variante da uniao (MOUSEINPUT), por isso os 8 bytes finais de
// preenchimento: 40 bytes no amd64, e SendInput rejeita cbSize diferente.
type keyInput struct {
	typ     uint32
	_       uint32
	wVk     uint16
	_       uint16 // wScan
	dwFlags uint32
	_       uint32  // time
	_       uint32  // preenchimento antes de dwExtraInfo
	_       uintptr // dwExtraInfo
	_       [8]byte // INPUT e dimensionado por MOUSEINPUT
}

// Assercoes de layout verificadas pelo COMPILADOR, nao por confianca: estes
// structs sao passados por ponteiro para o Win32, e um tamanho errado faz a
// API ler lixo (ou, no caso de SendInput, rejeitar a chamada por cbSize). Se
// algum tamanho mudar, o build quebra aqui em vez de falhar em tempo de
// execucao na maquina do usuario.
var (
	_ [unsafe.Sizeof(wndClassExW{})]byte = [80]byte{} // WNDCLASSEXW, amd64
	_ [unsafe.Sizeof(keyInput{})]byte    = [40]byte{} // INPUT, amd64
)

// Contadores alimentados pela janela: provam se o Windows tentou nos ativar.
var (
	cntActivate      atomic.Int32
	cntSetFocus      atomic.Int32
	cntMouseActivate atomic.Int32
)

func wndProc(h, message, wParam, lParam uintptr) uintptr {
	switch uint32(message) {
	case wmActivate:
		// WA_INACTIVE == 0; qualquer outro valor e ativacao de fato.
		if uint16(wParam) != 0 {
			cntActivate.Add(1)
		}
	case wmSetFocus:
		cntSetFocus.Add(1)
	case wmMouseActivate:
		cntMouseActivate.Add(1)
		return maNoActivate
	}
	r, _, _ := procDefWindowProcW.Call(h, message, wParam, lParam)
	return r
}

// probe executa o experimento. A criacao da janela e o bombeamento de
// mensagens tem de acontecer na MESMA thread do SO, dai o LockOSThread.
func probe(o options) (result, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	res := result{OS: "windows"}

	fmt.Printf("Clique agora na janela que deve receber o texto (Notepad, terminal...).\n")
	for s := int(o.Wait.Seconds()); s > 0; s-- {
		fmt.Printf("\rmedindo em %2ds ", s)
		time.Sleep(time.Second)
	}
	fmt.Printf("\r%s\r", "                    ")

	res.Baseline = observe("baseline (antes de criar o pop-up)")
	if res.Baseline.ForegroundHWND == 0 {
		return res, errors.New("GetForegroundWindow devolveu 0: nao ha janela em primeiro plano para medir")
	}

	className := fmt.Sprintf("LunnaProtoPopup_%d", windows.GetCurrentProcessId())
	popup, cls, err := createPopup(className)
	if err != nil {
		return res, err
	}
	defer func() {
		procDestroyWindow.Call(popup)
		procUnregisterClassW.Call(uintptr(unsafe.Pointer(cls)), 0)
	}()

	pump(400 * time.Millisecond)
	res.Stages = append(res.Stages, observe("1: pop-up sem borda, topmost, NOACTIVATE"))

	if o.Stage2 {
		if err := addFocusableChild(popup); err != nil {
			res.Notes = append(res.Notes, "estagio 2 nao pode ser montado: "+err.Error())
		} else {
			pump(400 * time.Millisecond)
			res.Stages = append(res.Stages, observe("2: o mesmo, com um EDIT focavel dentro"))
		}
	}

	if o.Paste {
		res.PasteMarker = fmt.Sprintf("[lunna-proto-%d]", time.Now().Unix())
		if err := setClipboardText(res.PasteMarker); err != nil {
			res.Notes = append(res.Notes, "clipboard falhou, colagem nao testada: "+err.Error())
		} else if err := sendCtrlV(); err != nil {
			res.Notes = append(res.Notes, "SendInput falhou: "+err.Error())
		} else {
			res.PasteSent = true
			pump(500 * time.Millisecond)
			res.Stages = append(res.Stages, observe("3: depois de Ctrl+V por SendInput"))
		}
	}

	if o.Hold > 0 {
		fmt.Printf("Pop-up visivel por %ds. TENTE CLICAR NELE: um clique que ative a\n", int(o.Hold.Seconds()))
		fmt.Printf("janela reprova, e o contador de WM_MOUSEACTIVATE registra a tentativa.\n")
		pump(o.Hold)
		res.Stages = append(res.Stages, observe("4: apos a janela ficar visivel e receber cliques"))
	}

	res.Notes = append(res.Notes,
		"este experimento cobre a janela Win32 nua; o WebView2 dentro dela e o estagio 3 (ver README)")
	return res, nil
}

// observe tira uma medicao dos tres sinais do veredito.
func observe(label string) observation {
	o := observation{
		Label:              label,
		ActivateCount:      int(cntActivate.Load()),
		SetFocusCount:      int(cntSetFocus.Load()),
		MouseActivateCount: int(cntMouseActivate.Load()),
	}
	o.ForegroundHWND, o.ForegroundTitle, o.ForegroundExe = foregroundInfo()
	active, _, _ := procGetActiveWindow.Call()
	o.OurActiveHWND = active
	return o
}

func foregroundInfo() (uintptr, string, string) {
	h, _, _ := procGetForegroundWindow.Call()
	if h == 0 {
		return 0, "", ""
	}
	buf := make([]uint16, 512)
	procGetWindowTextW.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	title := windows.UTF16ToString(buf)

	var pid uint32
	procGetWindowThreadProcessID.Call(h, uintptr(unsafe.Pointer(&pid)))
	return h, title, processExe(pid)
}

func processExe(pid uint32) string {
	if pid == 0 {
		return ""
	}
	ph, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(ph)

	buf := make([]uint16, windows.MAX_PATH)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(ph, 0, &buf[0], &n); err != nil {
		return ""
	}
	return filepath.Base(windows.UTF16ToString(buf[:n]))
}

func createPopup(className string) (uintptr, *uint16, error) {
	hInst, _, _ := procGetModuleHandleW.Call(0)

	cls, err := windows.UTF16PtrFromString(className)
	if err != nil {
		return 0, nil, fmt.Errorf("nome de classe invalido: %w", err)
	}
	title, err := windows.UTF16PtrFromString("lunna-speak — protótipo do pop-up")
	if err != nil {
		return 0, nil, fmt.Errorf("titulo invalido: %w", err)
	}

	wc := wndClassExW{
		style:         csHRedraw | csVRedraw,
		lpfnWndProc:   syscall.NewCallback(wndProc),
		hInstance:     windows.Handle(hInst),
		hbrBackground: windows.Handle(colorWindowBrush),
		lpszClassName: cls,
	}
	wc.cbSize = uint32(unsafe.Sizeof(wc))

	if r, _, e := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return 0, nil, fmt.Errorf("RegisterClassExW: %w", e)
	}

	cx, _, _ := procGetSystemMetrics.Call(smCxScreen)
	cy, _, _ := procGetSystemMetrics.Call(smCyScreen)
	x := (int(cx) - popupW) / 2
	y := int(cy) - popupH - 120
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}

	h, _, e := procCreateWindowExW.Call(
		wsExNoActivate|wsExTopmost|wsExToolWindow|wsExLayered,
		uintptr(unsafe.Pointer(cls)),
		uintptr(unsafe.Pointer(title)),
		wsPopup,
		uintptr(x), uintptr(y), uintptr(popupW), uintptr(popupH),
		0, 0, hInst, 0,
	)
	if h == 0 {
		procUnregisterClassW.Call(uintptr(unsafe.Pointer(cls)), 0)
		return 0, nil, fmt.Errorf("CreateWindowExW: %w", e)
	}

	procSetLayeredWindowAttributes.Call(h, 0, 242, lwaAlpha)
	procShowWindow.Call(h, swShowNoActivate)
	procSetWindowPos.Call(h, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate|swpShowWindow)
	return h, cls, nil
}

// addFocusableChild coloca um EDIT dentro do pop-up. Um EDIT quer o foco, o
// que o aproxima do WebView2 com um campo de texto — a situacao que o ADR-001
// identifica como a de maior risco.
func addFocusableChild(parent uintptr) error {
	hInst, _, _ := procGetModuleHandleW.Call(0)
	cls, err := windows.UTF16PtrFromString("EDIT")
	if err != nil {
		return err
	}
	text, err := windows.UTF16PtrFromString("controle focavel")
	if err != nil {
		return err
	}
	h, _, e := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(cls)),
		uintptr(unsafe.Pointer(text)),
		wsChild|wsVisible|wsBorder,
		12, 12, popupW-24, 28,
		parent, 0, hInst, 0,
	)
	if h == 0 {
		return fmt.Errorf("CreateWindowExW(EDIT): %w", e)
	}
	return nil
}

// pump bombeia a fila de mensagens por d. PeekMessage em vez de GetMessage
// porque GetMessage bloqueia sem timeout e impediria as medicoes no tempo.
//
// MSG tem 48 bytes no amd64 e so passa por aqui, por isso um buffer de 6
// uintptr em vez de um struct com campos que ninguem le.
func pump(d time.Duration) {
	var m [6]uintptr
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		for {
			r, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(&m[0])), 0, 0, 0, pmRemove)
			if r == 0 {
				break
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&m[0])))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m[0])))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func setClipboardText(s string) error {
	u16, err := windows.UTF16FromString(s)
	if err != nil {
		return err
	}
	hMem, _, e := procGlobalAlloc.Call(gmemMoveable, uintptr(len(u16)*2))
	if hMem == 0 {
		return fmt.Errorf("GlobalAlloc: %w", e)
	}
	p, _, e := procGlobalLock.Call(hMem)
	if p == 0 {
		return fmt.Errorf("GlobalLock: %w", e)
	}

	// A copia vai por RtlMoveMemory, e nao por unsafe.Slice sobre o endereco
	// devolvido por GlobalLock, de proposito: converter um uintptr vindo de
	// uma syscall em unsafe.Pointer viola as regras do coletor de lixo do Go e
	// o `go vet` reprova (possible misuse of unsafe.Pointer). Passando o
	// destino como uintptr simples e a origem como ponteiro de verdade,
	// nenhuma conversao proibida acontece.
	if err := procRtlMoveMemory.Find(); err != nil {
		procGlobalUnlock.Call(hMem)
		return fmt.Errorf("RtlMoveMemory indisponivel: %w", err)
	}
	procRtlMoveMemory.Call(p, uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16)*2))
	procGlobalUnlock.Call(hMem)

	// O clipboard e global e tem lock: outro processo pode te-lo aberto por um
	// instante. Retry curto, como o adaptador de producao fara.
	opened := false
	for i := 0; i < 8; i++ {
		if r, _, _ := procOpenClipboard.Call(0); r != 0 {
			opened = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !opened {
		return errors.New("OpenClipboard falhou depois de 8 tentativas")
	}
	defer procCloseClipboard.Call()

	procEmptyClipboard.Call()
	// Em caso de sucesso o sistema passa a ser dono de hMem: nao liberar.
	if r, _, e := procSetClipboardData.Call(cfUnicodeText, hMem); r == 0 {
		return fmt.Errorf("SetClipboardData: %w", e)
	}
	return nil
}

func sendCtrlV() error {
	in := []keyInput{
		{typ: inputKeyboard, wVk: vkControl},
		{typ: inputKeyboard, wVk: vkV},
		{typ: inputKeyboard, wVk: vkV, dwFlags: keyEventFKeyUp},
		{typ: inputKeyboard, wVk: vkControl, dwFlags: keyEventFKeyUp},
	}
	r, _, e := procSendInput.Call(
		uintptr(len(in)),
		uintptr(unsafe.Pointer(&in[0])),
		unsafe.Sizeof(in[0]),
	)
	if int(r) != len(in) {
		return fmt.Errorf("SendInput entregou %d de %d eventos: %w", r, len(in), e)
	}
	return nil
}
