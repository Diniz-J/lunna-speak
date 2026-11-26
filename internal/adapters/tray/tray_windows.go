//go:build windows

package tray

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32  = windows.NewLazySystemDLL("user32.dll")
	shell32 = windows.NewLazySystemDLL("shell32.dll")

	procRegisterClassExW       = user32.NewProc("RegisterClassExW")
	procUnregisterClassW       = user32.NewProc("UnregisterClassW")
	procCreateWindowExW        = user32.NewProc("CreateWindowExW")
	procDestroyWindow          = user32.NewProc("DestroyWindow")
	procDefWindowProcW         = user32.NewProc("DefWindowProcW")
	procGetMessageW            = user32.NewProc("GetMessageW")
	procDispatchMessageW       = user32.NewProc("DispatchMessageW")
	procPostMessageW           = user32.NewProc("PostMessageW")
	procRegisterWindowMessageW = user32.NewProc("RegisterWindowMessageW")
	procCreatePopupMenu        = user32.NewProc("CreatePopupMenu")
	procAppendMenuW            = user32.NewProc("AppendMenuW")
	procTrackPopupMenu         = user32.NewProc("TrackPopupMenu")
	procDestroyMenu            = user32.NewProc("DestroyMenu")
	procSetForegroundWindow    = user32.NewProc("SetForegroundWindow")
	procGetCursorPos           = user32.NewProc("GetCursorPos")
	procGetSystemMetrics       = user32.NewProc("GetSystemMetrics")
	procLoadImageW             = user32.NewProc("LoadImageW")
	procLoadIconW              = user32.NewProc("LoadIconW")
	procDestroyIcon            = user32.NewProc("DestroyIcon")

	procShellNotifyIconW = shell32.NewProc("Shell_NotifyIconW")

	kernel32            = windows.NewLazySystemDLL("kernel32.dll")
	procGetModuleHandle = kernel32.NewProc("GetModuleHandleW")
)

const (
	wmNull      = 0x0000
	wmClose     = 0x0010
	wmCommand   = 0x0111
	wmLButtonUp = 0x0202
	wmRButtonUp = 0x0205
	wmApp       = 0x8000
	wmIcone     = wmApp + 1 // aviso do shell sobre o icone
	wmEncerrar  = wmApp + 2 // pedido interno: o contexto acabou

	nimAdd     = 0
	nimDelete  = 2
	nifMessage = 0x01
	nifIcon    = 0x02
	nifTip     = 0x04

	mfString    = 0x0000
	mfSeparator = 0x0800
	tpmRightBtn = 0x0002

	imageIcon     = 1
	smCxSmIcon    = 49
	smCySmIcon    = 50
	idiAplicativo = 32512 // grupo de icone do executavel (ADR-015)
	idIcone       = 1

	idAbrir = 1
	idSair  = 2
)

const nomeClasse = "LunnaSpeakBandeja"

// notifyIconData espelha NOTIFYICONDATAW.
type notifyIconData struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         windows.GUID
	hBalloonIcon     uintptr
}

// wndClassExW espelha WNDCLASSEXW.
type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

// msg espelha MSG.
type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	x, y    int32
}

// Tamanhos conferidos pelo compilador: estes structs vao por ponteiro ao Win32.
var (
	_ [unsafe.Sizeof(notifyIconData{})]byte = [976]byte{}
	_ [unsafe.Sizeof(wndClassExW{})]byte    = [80]byte{}
	_ [unsafe.Sizeof(msg{})]byte            = [48]byte{}
)

// notificar e variavel para o teste observar o que seria enviado ao shell.
var notificar = func(acao uint32, dados *notifyIconData) bool {
	r, _, _ := procShellNotifyIconW.Call(uintptr(acao), uintptr(unsafe.Pointer(dados)))
	return r != 0
}

type bandeja struct {
	opcoes Opcoes
	dados  notifyIconData
	// barraRecriada e a mensagem que o Explorer transmite ao reiniciar.
	barraRecriada uint32
	encerrada     bool
}

var (
	// So ha uma bandeja por processo: o window proc a encontra por aqui.
	ativa atomic.Pointer[bandeja]

	// windows.NewCallback nunca libera o que aloca, entao e criado uma vez.
	callbackUnico sync.Once
	callback      uintptr
)

// Run mostra o icone e atende os cliques ate o contexto ser cancelado.
func Run(ctx context.Context, o Opcoes) error {
	return executar(ctx, o, nil)
}

// executar e o corpo de Run. `pronta`, quando nao nulo, recebe a janela assim
// que o icone foi pedido ao shell (usado no teste).
func executar(ctx context.Context, o Opcoes, pronta chan<- uintptr) error {
	// A janela e a fila de mensagens pertencem ao thread que as criou.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if ctx.Err() != nil {
		return nil
	}

	b := &bandeja{opcoes: o}
	if !ativa.CompareAndSwap(nil, b) {
		return errors.New("ja existe um icone na bandeja neste processo")
	}
	defer ativa.Store(nil)

	callbackUnico.Do(func() { callback = windows.NewCallback(wndProc) })

	classe, err := windows.UTF16PtrFromString(nomeClasse)
	if err != nil {
		return fmt.Errorf("nome de classe invalido: %w", err)
	}
	hInst, _, _ := procGetModuleHandle.Call(0)
	wc := wndClassExW{lpfnWndProc: callback, hInstance: hInst, lpszClassName: classe}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	if r, _, errno := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return fmt.Errorf("RegisterClassExW: %w", errno)
	}
	defer procUnregisterClassW.Call(uintptr(unsafe.Pointer(classe)), hInst)

	taskbar, err := windows.UTF16PtrFromString("TaskbarCreated")
	if err != nil {
		return fmt.Errorf("nome de mensagem invalido: %w", err)
	}
	r, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(taskbar)))
	b.barraRecriada = uint32(r)

	// Janela comum e nunca exibida. Uma janela message-only nao receberia o
	// TaskbarCreated, que e transmitido so para janelas de topo.
	hwnd, _, errno := procCreateWindowExW.Call(0,
		uintptr(unsafe.Pointer(classe)), uintptr(unsafe.Pointer(classe)),
		0, 0, 0, 0, 0, 0, 0, hInst, 0)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW: %w", errno)
	}
	defer procDestroyWindow.Call(hwnd)

	icone, proprio := carregarIcone(hInst)
	if proprio {
		defer procDestroyIcon.Call(icone)
	}

	b.dados = notifyIconData{
		hWnd: hwnd, uID: idIcone, uFlags: nifMessage | nifIcon | nifTip,
		uCallbackMessage: wmIcone, hIcon: icone,
	}
	b.dados.cbSize = uint32(unsafe.Sizeof(b.dados))
	dica, err := windows.UTF16FromString(o.Dica)
	if err != nil {
		return fmt.Errorf("dica invalida: %w", err)
	}
	// O ultimo elemento fica zerado, como terminador.
	copy(b.dados.szTip[:len(b.dados.szTip)-1], dica)

	b.adicionar()
	defer notificar(nimDelete, &b.dados)

	fim := make(chan struct{})
	defer close(fim)
	go func() {
		select {
		case <-ctx.Done():
			procPostMessageW.Call(hwnd, wmEncerrar, 0, 0)
		case <-fim:
		}
	}()

	if pronta != nil {
		pronta <- hwnd
	}

	// Sem PostQuitMessage: o WM_QUIT sobraria na fila de um thread que volta
	// ao pool do runtime (ver o comentario do wndProc do pop-up).
	var m msg
	for !b.encerrada {
		r, _, errno := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		switch int32(r) {
		case 0: // WM_QUIT vindo de fora
			return nil
		case -1:
			return fmt.Errorf("GetMessageW: %w", errno)
		}
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	return nil
}

// adicionar coloca o icone. Falhar nao encerra: no login o shell pode ainda
// nao estar de pe, e o TaskbarCreated chama isto de novo.
func (b *bandeja) adicionar() {
	if !notificar(nimAdd, &b.dados) {
		b.erro(errors.New("o Windows recusou o icone na bandeja"))
	}
}

func (b *bandeja) erro(err error) {
	if b.opcoes.AoErro != nil {
		b.opcoes.AoErro(err)
	}
}

// carregarIcone usa o icone do executavel; sem ele (binario de teste), o
// generico do sistema. `proprio` diz se o chamador deve destrui-lo.
func carregarIcone(hInst uintptr) (icone uintptr, proprio bool) {
	cx, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
	cy, _, _ := procGetSystemMetrics.Call(smCySmIcon)
	h, _, _ := procLoadImageW.Call(hInst, idiAplicativo, imageIcon, cx, cy, 0)
	if h != 0 {
		return h, true
	}
	h, _, _ = procLoadIconW.Call(0, idiAplicativo)
	return h, false
}

func wndProc(hwnd, message, wParam, lParam uintptr) uintptr {
	if b := ativa.Load(); b != nil {
		switch uint32(message) {
		case wmIcone:
			switch uint32(lParam) {
			case wmLButtonUp:
				chamar(b.opcoes.AoAbrir)
			case wmRButtonUp:
				b.mostrarMenu(hwnd)
			}
			return 0
		case wmCommand:
			switch uint16(wParam) {
			case idAbrir:
				chamar(b.opcoes.AoAbrir)
			case idSair:
				chamar(b.opcoes.AoSair)
			}
			return 0
		case wmEncerrar:
			b.encerrada = true
			return 0
		case wmClose:
			// Quem encerra e o contexto. Aceitar WM_CLOSE de fora deixaria o
			// app vivo e sem icone.
			return 0
		case b.barraRecriada:
			b.adicionar()
			return 0
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, message, wParam, lParam)
	return r
}

// chamar roda a funcao fora do thread da bandeja, que nao pode bloquear.
func chamar(f func()) {
	if f != nil {
		go f()
	}
}

// criarMenu monta o menu do icone. Quem recebe o handle o destroi.
func criarMenu() (uintptr, error) {
	menu, _, errno := procCreatePopupMenu.Call()
	if menu == 0 {
		return 0, fmt.Errorf("CreatePopupMenu: %w", errno)
	}
	for _, item := range []struct {
		tipo, id uintptr
		texto    string
	}{
		{mfString, idAbrir, "Abrir"},
		{mfSeparator, 0, ""},
		{mfString, idSair, "Sair"},
	} {
		texto, err := windows.UTF16PtrFromString(item.texto)
		if err != nil {
			procDestroyMenu.Call(menu)
			return 0, fmt.Errorf("texto de menu invalido: %w", err)
		}
		if r, _, errno := procAppendMenuW.Call(menu, item.tipo, item.id,
			uintptr(unsafe.Pointer(texto))); r == 0 {
			procDestroyMenu.Call(menu)
			return 0, fmt.Errorf("AppendMenuW: %w", errno)
		}
	}
	return menu, nil
}

// mostrarMenu abre o menu no cursor. A escolha volta como WM_COMMAND.
func (b *bandeja) mostrarMenu(hwnd uintptr) {
	menu, err := criarMenu()
	if err != nil {
		b.erro(err)
		return
	}
	defer procDestroyMenu.Call(menu)

	var p struct{ x, y int32 }
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	// As duas chamadas em volta sao o que a documentacao do TrackPopupMenu
	// exige para o menu fechar ao clicar fora dele.
	procSetForegroundWindow.Call(hwnd)
	procTrackPopupMenu.Call(menu, tpmRightBtn, uintptr(p.x), uintptr(p.y), 0, hwnd, 0)
	procPostMessageW.Call(hwnd, wmNull, 0, 0)
}
