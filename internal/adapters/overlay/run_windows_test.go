//go:build windows

package overlay_test

import (
	"context"
	"os"
	"testing"
	"time"
	"unsafe"

	"github.com/wailsapp/go-webview2/webviewloader"
	"golang.org/x/sys/windows"

	"github.com/Diniz-J/lunna-speak/frontend"
	"github.com/Diniz-J/lunna-speak/internal/adapters/overlay"
)

var (
	user32DeTeste        = windows.NewLazySystemDLL("user32.dll")
	procAcharJanela      = user32DeTeste.NewProc("FindWindowExW")
	procDonoDaJanela     = user32DeTeste.NewProc("GetWindowThreadProcessId")
	procJanelaEstaAVista = user32DeTeste.NewProc("IsWindowVisible")
)

// controleDoPopupVisivel diz se o pop-up DESTE processo esta na tela com o
// controle do WebView2 visivel dentro dele.
//
// O filtro por processo importa: com o app aberto na mesma maquina ha outra
// janela da mesma classe.
func controleDoPopupVisivel(t *testing.T) bool {
	t.Helper()
	classe, err := windows.UTF16PtrFromString("LunnaSpeakOverlay")
	if err != nil {
		t.Fatal(err)
	}
	var h uintptr
	for {
		h, _, _ = procAcharJanela.Call(0, h, uintptr(unsafe.Pointer(classe)), 0)
		if h == 0 {
			return false
		}
		var pid uint32
		procDonoDaJanela.Call(h, uintptr(unsafe.Pointer(&pid)))
		if pid != uint32(os.Getpid()) {
			continue
		}
		filho, _, _ := procAcharJanela.Call(h, 0, 0, 0)
		if filho == 0 {
			return false
		}
		// IsWindowVisible tambem exige que o pai esteja visivel.
		visivel, _, _ := procJanelaEstaAVista.Call(filho)
		return visivel != 0
	}
}

// O Run de verdade, com janela Win32 e WebView2. Dois defeitos reais, os dois
// invisiveis para quem so compila:
//
//   - sem CoInitializeEx na thread do pop-up o ambiente do WebView2 falha e o
//     Embed fica esperando para sempre: o controle nunca aparece e o Run nao
//     obedece ao cancelamento;
//   - o controle nasce dentro de uma janela oculta e continua invisivel quando
//     ela aparece: o usuario ve um bloco branco.
func TestRunMostraOWebView2EEncerra(t *testing.T) {
	versao, err := webviewloader.GetAvailableCoreWebView2BrowserVersionString("")
	if err != nil || versao == "" {
		t.Skipf("sem o WebView2 Runtime nesta maquina (versao=%q, erro=%v)", versao, err)
	}

	dados, err := os.MkdirTemp("", "lunna-webview2-")
	if err != nil {
		t.Fatal(err)
	}
	// Melhor esforco, e por isso nao e t.TempDir: os processos do WebView2
	// seguram arquivos ate o processo de teste sair, e a limpeza obrigatoria
	// reprovaria o teste por um motivo que nao e dele.
	t.Cleanup(func() { _ = os.RemoveAll(dados) })

	// Lida so depois de o Run retornar, o que ja sincroniza o acesso.
	var falhas []error
	o := overlay.New(overlay.Options{
		Assets:   frontend.Assets,
		DataPath: dados,
		OnError:  func(err error) { falhas = append(falhas, err) },
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fim := make(chan error, 1)
	go func() { fim <- o.Run(ctx) }()

	// O pedido fica na fila ate o laco comecar. Esperar o controle aparecer
	// tambem garante que o cancelamento so vem depois de o WebView2 montado:
	// cancelar antes faria o teste passar sem exercitar nada.
	o.Show()
	limite := time.After(30 * time.Second)
	for !controleDoPopupVisivel(t) {
		select {
		case err := <-fim:
			t.Fatalf("Run retornou antes do cancelamento: %v", err)
		case <-limite:
			t.Fatal("o controle do WebView2 nao ficou visivel no pop-up (COM nao inicializado, ou controle nunca acordado)")
		case <-time.After(100 * time.Millisecond):
		}
	}
	cancel()

	select {
	case err := <-fim:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Run nao encerrou: o Embed do WebView2 ficou preso (COM nao inicializado?)")
	}
	for _, f := range falhas {
		t.Errorf("falha reportada pelo pop-up: %v", f)
	}
}
