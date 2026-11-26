//go:build windows

package overlay

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"runtime"
	"syscall"
	"time"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"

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

	// Antes de tudo que usa COM, e antes dos outros defers: o encerramento dele
	// tem de rodar depois de a janela ser destruida.
	encerrarCOM, err := iniciarCOM()
	if err != nil {
		return domain.Wrap("overlay.Run", "nao foi possivel inicializar o COM para o pop-up", err)
	}
	defer encerrarCOM()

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

// iniciarCOM prepara o COM na thread corrente, em apartamento de thread unica,
// que e o que o WebView2 exige. A inicializacao vale POR THREAD: a que o Wails
// faz na janela principal nao alcanca a thread do pop-up.
//
// Sem isto o ambiente do WebView2 falha e o Embed fica esperando para sempre.
func iniciarCOM() (func(), error) {
	err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	// S_FALSE quer dizer "ja estava inicializado nesta thread": e sucesso, e
	// tambem precisa do CoUninitialize correspondente.
	if err != nil && !errors.Is(err, syscall.Errno(windows.S_FALSE)) {
		return nil, fmt.Errorf("CoInitializeEx: %w", err)
	}
	return windows.CoUninitialize, nil
}

// montarWebView embute o WebView2 na janela e carrega o documento do overlay.
func (o *Overlay) montarWebView(j *janela, assets *AssetServer) (*edge.Chromium, error) {
	c := edge.NewChromium()
	// Dados do WebView2 junto do resto do app: sem isto ele escreve cache em
	// %LOCALAPPDATA% sob o nome do executavel, e desinstalar deixaria lixo.
	c.DataPath = o.opts.DataPath

	// O controle nasce dentro de uma janela oculta e continua INVISIVEL quando
	// ela aparece: o usuario ve so o fundo da janela, um bloco branco. Esconder e
	// mostrar o controle ao fim da primeira navegacao o acorda; e o contorno que
	// o proprio Wails aplica (MicrosoftEdge/WebView2Feedback#1077).
	acordado := false
	c.NavigationCompletedCallback = func(*edge.ICoreWebView2, *edge.ICoreWebView2NavigationCompletedEventArgs) {
		if acordado {
			return
		}
		acordado = true
		if err := c.Hide(); err != nil {
			o.erro(domain.Wrap("overlay.webview", "nao foi possivel esconder o controle do pop-up", err))
		}
		if err := c.Show(); err != nil {
			o.erro(domain.Wrap("overlay.webview", "nao foi possivel mostrar o controle do pop-up", err))
		}
	}

	if !c.Embed(j.hwnd) {
		return nil, domain.Wrap("overlay.webview",
			"o WebView2 Runtime nao esta instalado ou nao pode ser carregado; o pop-up nao vai aparecer",
			domain.ErrUnsupportedPlatform)
	}
	c.Resize()
	// Fundo do controle transparente: o `background: transparent` do CSS so vale
	// ate aqui, e sem isto a margem em volta do cartao sai opaca.
	c.SetBackgroundColour(0, 0, 0, 0)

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
				// O WebView2 nao acompanha o rect do cliente sozinho: se a
				// janela mudou de tamanho (outro monitor, outra escala), o
				// controle fica com as medidas antigas e o cartao aparece
				// cortado ou com faixa vazia.
				if j.mostrar(o.opts.Position) && c != nil {
					c.Resize()
				}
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
