//go:build windows

package overlay

import (
	"fmt"
	"sync"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Janela Win32 do pop-up.
//
// Os estilos abaixo nao sao escolha de gosto: cada um responde a uma medicao
// do experimento de R-01 (ver docs/RISCOS.md), e trocar qualquer um deles
// quebra o produto de um jeito que so aparece em uso real.

var (
	user32 = windows.NewLazySystemDLL("user32.dll")

	procRegisterClassExW           = user32.NewProc("RegisterClassExW")
	procUnregisterClassW           = user32.NewProc("UnregisterClassW")
	procCreateWindowExW            = user32.NewProc("CreateWindowExW")
	procDestroyWindow              = user32.NewProc("DestroyWindow")
	procDefWindowProcW             = user32.NewProc("DefWindowProcW")
	procShowWindow                 = user32.NewProc("ShowWindow")
	procSetWindowPos               = user32.NewProc("SetWindowPos")
	procSetLayeredWindowAttributes = user32.NewProc("SetLayeredWindowAttributes")
	procGetWindowLongPtrW          = user32.NewProc("GetWindowLongPtrW")
	procPeekMessageW               = user32.NewProc("PeekMessageW")
	procTranslateMessage           = user32.NewProc("TranslateMessage")
	procDispatchMessageW           = user32.NewProc("DispatchMessageW")
	procSystemParametersInfoW      = user32.NewProc("SystemParametersInfoW")
	procGetCursorPos               = user32.NewProc("GetCursorPos")
	procMonitorFromPoint           = user32.NewProc("MonitorFromPoint")
	procGetMonitorInfoW            = user32.NewProc("GetMonitorInfoW")

	kernel32            = windows.NewLazySystemDLL("kernel32.dll")
	procGetModuleHandle = kernel32.NewProc("GetModuleHandleW")

	// shcore.dll existe desde o Windows 8.1. A chamada tem recuo para 96,
	// entao nem a DLL ausente nem o HRESULT de erro derrubam o pop-up.
	shcore               = windows.NewLazySystemDLL("shcore.dll")
	procGetDpiForMonitor = shcore.NewProc("GetDpiForMonitor")
)

// dpiPadrao e o DPI de referencia do Windows: 100% de escala.
const dpiPadrao = 96

// mdtEffectiveDPI e o MONITOR_DPI_TYPE que leva a escala escolhida pelo
// usuario, e nao o DPI fisico do painel.
const mdtEffectiveDPI = 0

const (
	wsPopup   uint32 = 0x80000000
	wsVisible uint32 = 0x10000000

	// WS_EX_NOACTIVATE: a janela nao vira a ativa ao aparecer. E o requisito
	// duro -- sem ele o SendInput(Ctrl+V) entrega o texto no nosso app.
	wsExNoActivate uint32 = 0x08000000
	// WS_EX_TOPMOST: acima das outras janelas.
	wsExTopmost uint32 = 0x00000008
	// WS_EX_TOOLWINDOW: fora do Alt+Tab e da barra de tarefas.
	wsExToolWindow uint32 = 0x00000080
	// WS_EX_LAYERED: necessario para a opacidade E para o WS_EX_TRANSPARENT
	// levar o clique ate a janela de outro processo. Sem ele o clique no centro
	// do pop-up volta a cair no pop-up (medido, ADR-001).
	wsExLayered uint32 = 0x00080000
	// WS_EX_NOREDIRECTIONBITMAP: a janela nao tem superficie propria, e o que
	// aparece e so o que o WebView2 compoe. Sem ele a margem transparente do
	// documento mostra o pincel branco da classe.
	wsExNoRedirectionBitmap uint32 = 0x00200000
	// WS_EX_TRANSPARENT: o clique ATRAVESSA para a janela de baixo.
	//
	// Este foi acrescentado DEPOIS da medicao do R-01, e e o unico estilo aqui
	// que nao estava no desenho original. O experimento mostrou que clicar em
	// conteudo focavel dentro do pop-up o ativa apesar do MA_NOACTIVATE; com
	// WS_EX_TRANSPARENT o clique nem chega nele, e a situacao deixa de ser
	// alcancavel. Ver RISCOS.md, R-01.
	wsExTransparent uint32 = 0x00000020

	swHide         uintptr = 0
	swShowNoActive uintptr = 4

	swpNoActivate uintptr = 0x0010
	swpNoZOrder   uintptr = 0x0004
	swpShowWindow uintptr = 0x0040

	hwndTopmost = ^uintptr(0) // (HWND)-1

	wmActivate      uint32 = 0x0006
	wmSetFocus      uint32 = 0x0007
	wmMouseActivate uint32 = 0x0021
	wmQuit          uint32 = 0x0012

	// MA_NOACTIVATE recusa a ativacao por clique. Fica aqui como cinto e
	// suspensorio: com WS_EX_TRANSPARENT o clique nao deveria chegar, mas se
	// um controle filho (o WebView2) tiver teste de acerto proprio, esta e a
	// segunda linha de defesa.
	maNoActivate uintptr = 3

	pmRemove uintptr = 0x0001

	lwaAlpha uintptr = 0x00000002

	colorWindowBrush = 6

	// SPI_GETWORKAREA devolve a area util do monitor PRIMARIO.
	spiGetWorkArea uintptr = 0x0030

	monitorDefaultToNearest uintptr = 0x00000002
)

// wndClassExW espelha WNDCLASSEXW.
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

// rect espelha RECT (Right/Bottom exclusivos).
type rect struct{ Left, Top, Right, Bottom int32 }

// point espelha POINT.
type point struct{ X, Y int32 }

// monitorInfo espelha MONITORINFO.
type monitorInfo struct {
	cbSize    uint32
	rcMonitor rect
	rcWork    rect
	dwFlags   uint32
}

// Assercoes de layout verificadas pelo COMPILADOR: estes structs vao por
// ponteiro para o Win32, e um tamanho errado faz a API ler lixo em vez de
// falhar. Se um campo ou preenchimento mudar, o build quebra aqui.
var (
	_ [unsafe.Sizeof(wndClassExW{})]byte = [80]byte{} // WNDCLASSEXW, amd64
	_ [unsafe.Sizeof(monitorInfo{})]byte = [40]byte{} // MONITORINFO
	_ [unsafe.Sizeof(rect{})]byte        = [16]byte{} // RECT
)

// Contadores de ativacao, alimentados pelo window proc.
//
// Nao sao instrumentacao de depuracao: o R-01 e o risco critico do projeto, e
// estes numeros sao o que o diagnostico mostra para responder "o pop-up roubou
// o foco?" sem o usuario ter de reproduzir nada.
var (
	cntActivate      atomic.Uint64
	cntSetFocus      atomic.Uint64
	cntMouseActivate atomic.Uint64
)

// ActivationCounters devolve quantas vezes o pop-up foi ativado, recebeu foco,
// e teve clique recusado. Qualquer valor diferente de zero nos dois primeiros
// significa que a premissa do ADR-001 foi violada em producao.
func ActivationCounters() (ativacoes, focos, cliquesRecusados uint64) {
	return cntActivate.Load(), cntSetFocus.Load(), cntMouseActivate.Load()
}

// wndProc trata so o que interessa ao R-01 e devolve o resto ao sistema.
//
// NAO HA PostQuitMessage no WM_DESTROY, e isso e deliberado. O manual manda
// chamar, e seria o certo num app cuja vida e a janela -- mas aqui ninguem le
// esse WM_QUIT: a janela e destruida APENAS quando o laco de run() ja esta
// saindo, por ctx ou por pedido.
//
// O WM_QUIT que sobrasse seria pior que inutil. A fila de mensagens pertence
// ao THREAD, e o thread que run() travou com LockOSThread volta ao pool do
// runtime quando o pop-up encerra -- com o WM_QUIT dentro. O proximo a pegar
// esse thread e drenar a fila recebe um encerramento que nao e dele, e o
// candidato obvio e o listener do atalho global (listener_windows.go, case
// wmQuit: return nil), que travaria o push-to-talk em silencio.
//
// Quem encerra este laco e o ctx. O WM_QUIT continua sendo respeitado em
// bombear(), para o caso de vir de fora -- do desligamento da sessao, por
// exemplo -- mas nao o fabricamos.
func wndProc(h, message, wParam, lParam uintptr) uintptr {
	switch uint32(message) {
	case wmActivate:
		if uint16(wParam) != 0 { // WA_INACTIVE == 0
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

// janela e a janela nativa do pop-up.
type janela struct {
	hwnd      uintptr
	classe    *uint16
	hInstance windows.Handle
	// tamanho e LOGICO (96 dpi). O fisico sai de escalarPorDpi na exibicao.
	tamanho Size
	// ultimoFisico e o tamanho em pixels com que a janela foi posicionada da
	// ultima vez, para saber quando o WebView2 precisa ser reposicionado.
	ultimoFisico Size

	mu      sync.Mutex
	visivel bool
}

// criarJanela registra a classe e cria a janela, oculta.
//
// Criada OCULTA e so entao posicionada e mostrada: criar visivel faria o
// pop-up piscar no canto superior esquerdo antes de ir para o lugar certo.
func criarJanela(nomeClasse string, tamanho Size, opacidade float64) (*janela, error) {
	hInst, _, _ := procGetModuleHandle.Call(0)

	cls, err := windows.UTF16PtrFromString(nomeClasse)
	if err != nil {
		return nil, fmt.Errorf("nome de classe invalido: %w", err)
	}

	var wc wndClassExW
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	wc.lpfnWndProc = windows.NewCallback(wndProc)
	wc.hInstance = windows.Handle(hInst)
	wc.hbrBackground = windows.Handle(colorWindowBrush)
	wc.lpszClassName = cls

	if r, _, errno := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return nil, fmt.Errorf("RegisterClassExW: %w", errno)
	}

	titulo, err := windows.UTF16PtrFromString("lunna-speak overlay")
	if err != nil {
		procUnregisterClassW.Call(uintptr(unsafe.Pointer(cls)), hInst)
		return nil, err
	}

	estilosEstendidos := wsExNoActivate | wsExTopmost | wsExToolWindow | wsExLayered | wsExTransparent |
		wsExNoRedirectionBitmap

	hwnd, _, errno := procCreateWindowExW.Call(
		uintptr(estilosEstendidos),
		uintptr(unsafe.Pointer(cls)),
		uintptr(unsafe.Pointer(titulo)),
		uintptr(wsPopup), // sem wsVisible: nasce oculta
		0, 0, uintptr(tamanho.W), uintptr(tamanho.H),
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		procUnregisterClassW.Call(uintptr(unsafe.Pointer(cls)), hInst)
		return nil, fmt.Errorf("CreateWindowExW: %w", errno)
	}

	alfa := uint8(255)
	if opacidade > 0 && opacidade < 1 {
		alfa = uint8(opacidade * 255)
	}
	procSetLayeredWindowAttributes.Call(hwnd, 0, uintptr(alfa), lwaAlpha)

	return &janela{hwnd: hwnd, classe: cls, hInstance: windows.Handle(hInst), tamanho: tamanho}, nil
}

// mostrar posiciona e exibe o pop-up SEM ativar.
//
// SW_SHOWNOACTIVATE e SWP_NOACTIVATE sao os dois lugares onde a ativacao
// poderia entrar por descuido; ambos tem de recusa-la.
// Devolve true quando o tamanho em pixels fisicos mudou desde a ultima vez:
// o chamador precisa reposicionar o controle do WebView2, que nao acompanha o
// rect do cliente sozinho.
func (j *janela) mostrar(posicao string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()

	// O TAMANHO E RECALCULADO A CADA EXIBICAO, e nao fixado na criacao.
	// `j.tamanho` e logico (96 dpi); o fisico depende do monitor onde o
	// pop-up vai cair, que muda quando o cursor anda para uma tela de outra
	// escala. Fixar na criacao daria o tamanho do monitor onde o APP subiu.
	area, dpi := areaUtil()
	tam := escalarPorDpi(j.tamanho, dpi)
	mudou := tam != j.ultimoFisico
	j.ultimoFisico = tam

	p := Place(posicao, area, tam, cursor())
	procSetWindowPos.Call(j.hwnd, hwndTopmost,
		uintptr(int32(p.X)), uintptr(int32(p.Y)),
		uintptr(tam.W), uintptr(tam.H),
		swpNoActivate|swpShowWindow)
	procShowWindow.Call(j.hwnd, swShowNoActive)
	j.visivel = true
	return mudou
}

func (j *janela) ocultar() {
	j.mu.Lock()
	defer j.mu.Unlock()
	procShowWindow.Call(j.hwnd, swHide)
	j.visivel = false
}

func (j *janela) estaVisivel() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.visivel
}

// estilosEstendidos le os estilos de volta da janela.
//
// Existe para o teste poder afirmar o que o Windows REGISTROU, em vez de o que
// pedimos: uma constante errada ou um estilo recusado passaria despercebido se
// o teste olhasse so o valor que passamos a CreateWindowExW.
func (j *janela) estilosEstendidos() uint32 {
	const gwlExStyle = ^uintptr(19) // -20
	r, _, _ := procGetWindowLongPtrW.Call(j.hwnd, gwlExStyle)
	return uint32(r)
}

func (j *janela) destruir() {
	if j.hwnd != 0 {
		procDestroyWindow.Call(j.hwnd)
		j.hwnd = 0
	}
	if j.classe != nil {
		procUnregisterClassW.Call(uintptr(unsafe.Pointer(j.classe)), uintptr(j.hInstance))
		j.classe = nil
	}
}

// bombear processa as mensagens pendentes. Devolve false quando chega WM_QUIT.
//
// PeekMessage e nao GetMessage: o laco do pop-up tambem atende pedidos de
// mostrar/ocultar vindos de outras goroutines, e GetMessage bloquearia sem
// prazo.
func bombear() bool {
	var m [6]uintptr
	for {
		r, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(&m[0])), 0, 0, 0, pmRemove)
		if r == 0 {
			return true
		}
		if uint32(m[1]) == wmQuit {
			return false
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m[0])))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m[0])))
	}
}

// areaUtil devolve a area de trabalho do monitor sob o cursor E o DPI dele.
//
// Do monitor sob o CURSOR, e nao do primario: quem dita num monitor secundario
// espera o pop-up ali, nao do outro lado da mesa. SPI_GETWORKAREA so conhece o
// primario, por isso o caminho e MonitorFromPoint.
//
// O DPI vem junto porque sai do MESMO HMONITOR: pedi-lo depois, numa segunda
// chamada, abriria a chance de responder sobre outro monitor se o cursor
// andasse no meio -- e e exatamente em monitor com escala diferente que isso
// importa (R-17).
func areaUtil() (Rect, int) {
	c := cursor()
	hmon, _, _ := procMonitorFromPoint.Call(
		uintptr(uint32(int32(c.X))), uintptr(uint32(int32(c.Y))), monitorDefaultToNearest)
	if hmon != 0 {
		var mi monitorInfo
		mi.cbSize = uint32(unsafe.Sizeof(mi))
		if r, _, _ := procGetMonitorInfoW.Call(hmon, uintptr(unsafe.Pointer(&mi))); r != 0 {
			return Rect{
				Left: int(mi.rcWork.Left), Top: int(mi.rcWork.Top),
				Right: int(mi.rcWork.Right), Bottom: int(mi.rcWork.Bottom),
			}, dpiDoMonitor(hmon)
		}
	}

	// Recuo para o monitor primario. Melhor um pop-up na tela errada que
	// nenhum pop-up.
	var r rect
	if ok, _, _ := procSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&r)), 0); ok != 0 {
		return Rect{Left: int(r.Left), Top: int(r.Top), Right: int(r.Right), Bottom: int(r.Bottom)}, dpiPadrao
	}
	return Rect{}, dpiPadrao
}

// dpiDoMonitor devolve o DPI efetivo de um monitor, ou 96 se nao der para
// saber.
//
// Qualquer falha cai em 96, que e o comportamento de antes do manifest: o
// pop-up sai no tamanho logico. Um pop-up do tamanho errado e um defeito
// visual; derrubar o pop-up por causa de um HRESULT seria desproporcional.
func dpiDoMonitor(hmon uintptr) int {
	var x, y uint32
	hr, _, _ := procGetDpiForMonitor.Call(hmon, mdtEffectiveDPI,
		uintptr(unsafe.Pointer(&x)), uintptr(unsafe.Pointer(&y)))
	if hr != 0 || x == 0 {
		return dpiPadrao
	}
	// So o eixo X: o Windows nao expoe escala nao uniforme desde o Vista, e
	// escalar largura e altura por fatores diferentes deformaria o cartao.
	return int(x)
}

func cursor() Point {
	var p point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	return Point{X: int(p.X), Y: int(p.Y)}
}
