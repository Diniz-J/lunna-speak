//go:build windows

package tray

import (
	"context"
	"sync"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procSendMessageW     = user32.NewProc("SendMessageW")
	procGetMenuItemCount = user32.NewProc("GetMenuItemCount")
	procGetMenuItemID    = user32.NewProc("GetMenuItemID")
	procGetMenuStringW   = user32.NewProc("GetMenuStringW")
)

// shellFalso guarda o que seria enviado ao Windows.
type shellFalso struct {
	mu    sync.Mutex
	acoes []uint32
	dados notifyIconData
}

func (s *shellFalso) lista() []uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]uint32(nil), s.acoes...)
}

type cenario struct {
	shell       *shellFalso
	hwnd        uintptr
	abriu, saiu chan struct{}
	cancelar    context.CancelFunc
	encerrou    chan error
}

func montar(t *testing.T) *cenario {
	t.Helper()
	c := &cenario{
		shell: &shellFalso{}, abriu: make(chan struct{}, 8), saiu: make(chan struct{}, 8),
		encerrou: make(chan error, 1),
	}
	original := notificar
	notificar = func(acao uint32, d *notifyIconData) bool {
		c.shell.mu.Lock()
		defer c.shell.mu.Unlock()
		c.shell.acoes = append(c.shell.acoes, acao)
		c.shell.dados = *d
		return true
	}

	ctx, cancelar := context.WithCancel(context.Background())
	c.cancelar = cancelar
	pronta := make(chan uintptr, 1)
	fim := make(chan struct{})
	go func() {
		defer close(fim)
		c.encerrou <- executar(ctx, Opcoes{
			Dica:    "lunna-speak",
			AoAbrir: func() { c.abriu <- struct{}{} },
			AoSair:  func() { c.saiu <- struct{}{} },
		}, pronta)
	}()
	t.Cleanup(func() {
		cancelar()
		select {
		case <-fim:
		case <-time.After(3 * time.Second):
			t.Error("a bandeja nao encerrou")
		}
		notificar = original
	})

	select {
	case c.hwnd = <-pronta:
	case err := <-c.encerrou:
		t.Fatalf("a bandeja nao subiu: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("a bandeja nao ficou pronta")
	}
	return c
}

func enviar(hwnd uintptr, mensagem uint32, wParam, lParam uintptr) {
	procSendMessageW.Call(hwnd, uintptr(mensagem), wParam, lParam)
}

func espera(t *testing.T, canal <-chan struct{}, o string) {
	t.Helper()
	select {
	case <-canal:
	case <-time.After(time.Second):
		t.Fatalf("%s nao foi chamado", o)
	}
}

func naoChama(t *testing.T, canal <-chan struct{}, o string) {
	t.Helper()
	select {
	case <-canal:
		t.Fatalf("%s foi chamado sem pedido", o)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestIconeVaiComDicaECallback(t *testing.T) {
	c := montar(t)
	if got := c.shell.lista(); len(got) != 1 || got[0] != nimAdd {
		t.Fatalf("acoes = %v, quer um NIM_ADD", got)
	}
	c.shell.mu.Lock()
	d := c.shell.dados
	c.shell.mu.Unlock()
	// O Windows tolera um cbSize errado, entao a chamada real nao o pegaria.
	if d.cbSize != 976 {
		t.Errorf("cbSize = %d", d.cbSize)
	}
	if d.hWnd != c.hwnd || d.uCallbackMessage != wmIcone || d.hIcon == 0 {
		t.Errorf("dados incompletos: hwnd=%#x callback=%#x icone=%#x",
			d.hWnd, d.uCallbackMessage, d.hIcon)
	}
	if d.uFlags != nifMessage|nifIcon|nifTip {
		t.Errorf("flags = %#x", d.uFlags)
	}
	if dica := windows.UTF16ToString(d.szTip[:]); dica != "lunna-speak" {
		t.Errorf("dica = %q", dica)
	}
}

func TestCliqueEsquerdoAbre(t *testing.T) {
	c := montar(t)
	enviar(c.hwnd, wmIcone, idIcone, 0x0200) // WM_MOUSEMOVE
	naoChama(t, c.abriu, "AoAbrir")
	enviar(c.hwnd, wmIcone, idIcone, wmLButtonUp)
	espera(t, c.abriu, "AoAbrir")
	naoChama(t, c.saiu, "AoSair")
}

func TestItensDoMenuChamamAAcaoCerta(t *testing.T) {
	c := montar(t)
	enviar(c.hwnd, wmCommand, idAbrir, 0)
	espera(t, c.abriu, "AoAbrir")
	naoChama(t, c.saiu, "AoSair")

	enviar(c.hwnd, wmCommand, idSair, 0)
	espera(t, c.saiu, "AoSair")
	naoChama(t, c.abriu, "AoAbrir")
}

// Reiniciar o Explorer apaga todos os icones; o app tem de repor o dele.
func TestIconeVoltaQuandoABarraEhRecriada(t *testing.T) {
	c := montar(t)
	nome, err := windows.UTF16PtrFromString("TaskbarCreated")
	if err != nil {
		t.Fatal(err)
	}
	m, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(nome)))
	enviar(c.hwnd, uint32(m), 0, 0)
	if got := c.shell.lista(); len(got) != 2 || got[1] != nimAdd {
		t.Fatalf("acoes = %v, quer um segundo NIM_ADD", got)
	}
}

func TestSoOContextoEncerraERemoveOIcone(t *testing.T) {
	c := montar(t)
	enviar(c.hwnd, wmClose, 0, 0)
	enviar(c.hwnd, wmCommand, idAbrir, 0)
	espera(t, c.abriu, "AoAbrir depois do WM_CLOSE")

	c.cancelar()
	select {
	case err := <-c.encerrou:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("o cancelamento nao encerrou a bandeja")
	}
	if got := c.shell.lista(); got[len(got)-1] != nimDelete {
		t.Errorf("acoes = %v, quer NIM_DELETE no fim", got)
	}
}

func TestMenuTemAbrirESair(t *testing.T) {
	menu, err := criarMenu()
	if err != nil {
		t.Fatal(err)
	}
	defer procDestroyMenu.Call(menu)

	if n, _, _ := procGetMenuItemCount.Call(menu); n != 3 {
		t.Fatalf("itens = %d, quer 3", n)
	}
	for _, quer := range []struct {
		posicao uintptr
		id      uint32
		texto   string
	}{{0, idAbrir, "Abrir"}, {2, idSair, "Sair"}} {
		id, _, _ := procGetMenuItemID.Call(menu, quer.posicao)
		var buf [32]uint16
		procGetMenuStringW.Call(menu, quer.posicao, uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)), 0x0400) // MF_BYPOSITION
		if got := windows.UTF16ToString(buf[:]); uint32(id) != quer.id || got != quer.texto {
			t.Errorf("posicao %d: id=%d texto=%q", quer.posicao, id, got)
		}
	}
}

// Chamada real ao shell: prova que o Windows aceita o struct. Mostra um icone
// por um instante.
func TestShellAceitaOIconeDeVerdade(t *testing.T) {
	recusa := make(chan error, 1)
	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()
	pronta := make(chan uintptr, 1)
	fim := make(chan error, 1)
	go func() {
		fim <- executar(ctx, Opcoes{Dica: "teste", AoErro: func(err error) { recusa <- err }}, pronta)
	}()
	select {
	case <-pronta:
	case err := <-fim:
		t.Fatalf("a bandeja nao subiu: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("a bandeja nao ficou pronta")
	}
	cancelar()
	if err := <-fim; err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-recusa:
		// Com a barra de tarefas de pe, a recusa e defeito nosso.
		if !haBarraDeTarefas(t) {
			t.Skipf("sem area de notificacao neste ambiente: %v", err)
		}
		t.Fatal(err)
	default:
	}
}

func haBarraDeTarefas(t *testing.T) bool {
	t.Helper()
	classe, err := windows.UTF16PtrFromString("Shell_TrayWnd")
	if err != nil {
		t.Fatal(err)
	}
	h, _, _ := user32.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(classe)), 0)
	return h != 0
}
