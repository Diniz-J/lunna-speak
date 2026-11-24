//go:build wails

package main

// Ponte com o Wails. Fica atras da tag `wails` por uma razao pratica: o Wails
// usa cgo (WebView2 no Windows, WebKitGTK no Linux), e deixa-lo no build
// padrao tornaria `go build ./...`, `go vet ./...` e o CI dependentes de um
// toolchain C. Ver docs/DECISOES.md, ADR-001.
//
// TODO(impl): esta funcao substitui runHeadless quando a tag esta ativa.
// Estrutura planejada:
//
//	wails.Run(&options.App{
//	    Title:  "lunna-speak",
//	    Width:  980, Height: 640,
//	    AssetServer: &assetserver.Options{Assets: frontendAssets}, // embed de frontend/dist
//	    OnStartup:   onStartup,   // guarda o ctx do Wails e sobe as goroutines
//	    OnShutdown:  onShutdown,
//	    Bind: []any{a.Service},  // expoe uibridge.API ao JS
//	    Windows: &windows.Options{WebviewIsTransparent: true, WindowIsTranslucent: true},
//	})
//
// A SEGUNDA janela (o pop-up do atalho) NAO sai do Wails v2 pronta: a
// biblioteca gerencia uma janela principal. O plano, registrado em
// docs/DECISOES.md (ADR-001) e docs/RISCOS.md (R-01), e criar o pop-up como
// uma janela Win32 propria, com:
//
//	WS_EX_NOACTIVATE  -> nao rouba o foco da janela de destino (requisito duro:
//	                     sem isso o Ctrl+V vai para o nosso proprio app)
//	WS_EX_TOPMOST     -> sempre no topo
//	WS_EX_TOOLWINDOW  -> fora do Alt+Tab e da barra de tarefas
//	WS_EX_LAYERED     -> transparencia
//	WS_POPUP          -> sem borda
//
// hospedando um segundo controle WebView2 que carrega frontend/overlay. A
// alternativa avaliada (desenhar o pop-up com GDI/Direct2D em Go) elimina o
// WebView2 extra (~40 MB de RAM) ao custo de escrever a onda de frequencia a
// mao; fica como plano B se a memoria incomodar.
