//go:build windows

package overlay

import (
	"context"
	"fmt"
	"io/fs"
	"runtime"
	"time"

	"github.com/wailsapp/go-webview2/pkg/edge"

	"github.com/Diniz-J/lunna-speak/internal/domain"
)

// intervaloDoLaco e quanto o laco dorme entre bombeadas quando nao ha pedido.
//
// 8 ms da ~120 passagens por segundo: folgado para os ~30 eventos/s de nivel
// de audio e barato o bastante para nao aparecer no uso de CPU.
const intervaloDoLaco = 8 * time.Millisecond

// run e o laco do pop-up. E DONO do thread do SO: a janela, a fila de
// mensagens e o WebView2 pertencem ao thread que os criou, e deixar a
// goroutine migrar deixaria as mensagens numa fila que ninguem le.
func (o *Overlay) run(ctx context.Context) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// O ctx primeiro, antes de montar qualquer coisa. Nada aqui e barato: um
	// servidor HTTP, uma classe de janela registrada no processo e o WebView2.
	// Num encerramento que corre com a inicializacao, montar tudo isso para
	// desistir na linha seguinte e trabalho jogado fora -- e o Embed do
	// WebView2 ainda pode BLOQUEAR, prendendo o encerramento.
	select {
	case <-ctx.Done():
		return nil
	default:
	}

	assets, err := StartAssetServer(o.opts.Assets)
	if err != nil {
		return err
	}
	defer func() { o.erro(assets.Close()) }()

	j, err := criarJanela("LunnaSpeakOverlay", o.opts.Size, o.opts.Opacity)
	if err != nil {
		return domain.Wrap("overlay.Run", "nao foi possivel criar a janela do pop-up", err)
	}
	defer j.destruir()

	// O WebView2 so carrega depois que a janela existe. Falhar aqui NAO e
	// fatal: sem WebView2 Runtime o usuario perde o pop-up, mas o ditado
	// continua funcionando -- e derrubar o app inteiro por causa da janela
	// decorativa seria desproporcional.
	chromium, erroWeb := o.montarWebView(j, assets)
	if erroWeb != nil {
		o.erro(erroWeb)
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		if !bombear() {
			return nil
		}

		if !o.atenderPedidos(j, chromium) {
			return nil
		}

		time.Sleep(intervaloDoLaco)
	}
}

// montarWebView embute o WebView2 na janela e carrega o documento do overlay.
func (o *Overlay) montarWebView(j *janela, assets *AssetServer) (*edge.Chromium, error) {
	c := edge.NewChromium()
	// Dados do WebView2 junto do resto do app: sem isto ele escreve cache em
	// %LOCALAPPDATA% sob o nome do executavel, e desinstalar deixaria lixo.
	c.DataPath = o.opts.DataPath

	if !c.Embed(j.hwnd) {
		return nil, domain.Wrap("overlay.webview",
			"o WebView2 Runtime nao esta instalado ou nao pode ser carregado; o pop-up nao vai aparecer",
			domain.ErrUnsupportedPlatform)
	}
	c.Resize()

	// O shim ANTES de qualquer script da pagina: o bridge.js le
	// globalThis.runtime no instante em que assina um evento.
	if shim, err := leiaShim(o.opts.Assets); err == nil {
		c.Init(shim)
	} else {
		return c, domain.Wrap("overlay.webview", "shim do pop-up ausente", err)
	}

	c.Navigate(assets.URL("overlay/index.html"))

	// Aparencia inicial, antes de a janela aparecer pela primeira vez. Sem
	// isto o primeiro ditado sairia no tema padrao e so o segundo respeitaria
	// a configuracao.
	if js, err := o.chamadaJS(EventUISettings, o.uiAtual()); err == nil {
		c.Eval(js)
	} else {
		o.erro(err)
	}
	return c, nil
}

// atenderPedidos drena a fila de ordens. Devolve false para encerrar o laco.
func (o *Overlay) atenderPedidos(j *janela, c *edge.Chromium) bool {
	for {
		select {
		case p := <-o.pedidos:
			switch p.tipo {
			case pedidoMostrar:
				j.mostrar(o.opts.Position)
			case pedidoOcultar:
				j.ocultar()
			case pedidoAparencia:
				// Sem a guarda de visibilidade: ver pedidoAparencia.
				if c == nil {
					continue
				}
				js, err := o.chamadaJS(p.evento, p.payload)
				if err != nil {
					o.erro(err)
					continue
				}
				c.Eval(js)
			case pedidoEvento:
				// So manda com a janela visivel: o documento nao esta
				// desenhando nada quando oculto, e atravessar a ponte para o
				// WebView2 a 30/s sem ninguem olhando e desperdicio puro.
				if c == nil || !j.estaVisivel() {
					continue
				}
				js, err := o.chamadaJS(p.evento, p.payload)
				if err != nil {
					o.erro(err)
					continue
				}
				c.Eval(js)
			}
		default:
			return true
		}
	}
}

// leiaShim carrega o shim do runtime embutido.
func leiaShim(arquivos fs.FS) (string, error) {
	b, err := fs.ReadFile(arquivos, "overlay/webview2-shim.js")
	if err != nil {
		return "", fmt.Errorf("overlay/webview2-shim.js: %w", err)
	}
	return string(b), nil
}
