//go:build windows

package overlay_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/wailsapp/go-webview2/webviewloader"

	"github.com/Diniz-J/lunna-speak/frontend"
	"github.com/Diniz-J/lunna-speak/internal/adapters/overlay"
)

// O Run de verdade, com janela Win32 e WebView2.
//
// Sem CoInitializeEx na thread do pop-up o ambiente do WebView2 falha e o Embed
// fica esperando para sempre uma resposta que nao vem: o sintoma e o Run nao
// obedecer ao cancelamento, e por isso a assercao principal e de prazo.
func TestRunMontaOWebView2EEncerra(t *testing.T) {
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

	// Tempo para o Run passar da checagem inicial do ctx e montar o WebView2.
	// Cancelar antes disso faria o teste passar sem exercitar nada.
	select {
	case err := <-fim:
		t.Fatalf("Run retornou antes do cancelamento: %v", err)
	case <-time.After(5 * time.Second):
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
