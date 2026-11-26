//go:build wails

package main

// Ponte com o Wails. Fica atras da tag `wails` por uma razao pratica: o Wails
// usa cgo (WebView2 no Windows, WebKitGTK no Linux), e deixa-lo no build
// padrao tornaria `go build ./...`, `go vet ./...` e o CI dependentes de um
// toolchain C. Ver docs/DECISOES.md, ADR-001.
//
// A SEGUNDA janela (o pop-up do atalho) NAO sai daqui: o Wails v2 gerencia uma
// janela so. O plano, registrado em ADR-001 e em docs/RISCOS.md (R-01), e cria-
// la como janela Win32 propria com WS_EX_NOACTIVATE, hospedando um segundo
// controle WebView2 com frontend/overlay. Isso continua pendente porque
// depende do resultado do prototipo em prototypes/popup-sem-foco: se o
// WS_EX_NOACTIVATE nao impedir o roubo de foco na pratica, o desenho muda, e
// implementar antes de saber seria construir sobre uma suposicao.

import (
	"context"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/Diniz-J/lunna-speak/frontend"
	"github.com/Diniz-J/lunna-speak/internal/adapters/overlay"
	"github.com/Diniz-J/lunna-speak/internal/adapters/tray"
	"github.com/Diniz-J/lunna-speak/internal/adapters/wintheme"
	"github.com/Diniz-J/lunna-speak/internal/bootstrap"
	"github.com/Diniz-J/lunna-speak/internal/config"
	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/uibridge"
)

// runApp sobe a janela principal. Substitui a versao headless quando a tag
// `wails` esta ativa (ver headless.go, que tem a tag inversa).
//
// A inversao de controle aqui e o ponto a entender: wails.Run BLOQUEIA e e
// dono do laco principal, entao o nucleo nao pode ser iniciado antes dele.
// Quem inicia e OnStartup, que o Wails chama com um ctx proprio -- e esse ctx
// e obrigatorio para runtime.EventsEmit. Sem ele nao ha como falar com o JS.
func runApp(ctx context.Context, a *bootstrap.App, chamados <-chan struct{}) error {
	p := &ponte{app: a, ctxPai: ctx, chamados: chamados}

	erro := wails.Run(&options.App{
		Title:  "lunna-speak",
		Width:  980,
		Height: 640,
		// Minimos para a tela de configuracoes nao virar uma coluna ilegivel.
		MinWidth:  720,
		MinHeight: 480,
		// StartHidden segue a configuracao: quem usa ditado por atalho global
		// normalmente quer o app fora do caminho ao ligar o computador.
		StartHidden: a.Store.Current().UI.StartMinimized,
		// HideWindowOnClose: fechar a janela NAO encerra o app. O ditado vive
		// no atalho global; encerrar no X deixaria o usuario sem o recurso
		// principal por um clique que ele leu como "minimizar".
		HideWindowOnClose: true,

		AssetServer: &assetserver.Options{
			Assets: frontend.JanelaPrincipal(),
		},

		Bind: []any{a.Service},

		OnStartup:  p.aoIniciar,
		OnShutdown: p.aoEncerrar,

		Windows: &windows.Options{
			// WebviewUserDataPath junto dos dados do app: sem isto o WebView2
			// escreve cache e cookies em %LOCALAPPDATA% sob o nome do
			// executavel, e uma desinstalacao deixaria lixo para tras.
			WebviewUserDataPath: filepath.Join(a.DataDir, "webview2"),

			// A barra de titulo segue `ui.theme`, e nao o Windows. Antes
			// disto ela ficava em SystemDefault enquanto o CONTEUDO seguia a
			// config: com o sistema no claro e ui.theme="dark", a janela saia
			// com barra clara e corpo escuro. Ver ADR-016.
			Theme:       wintheme.Modo(a.Store.Current().UI.Theme),
			CustomTheme: wintheme.Cores(),
		},
	})
	if erro != nil {
		return erro
	}
	return p.esperarNucleo()
}

// aparenciaDe extrai de uma Config os ajustes que o DOCUMENTO do pop-up
// aplica sozinho: tema, onda e texto.
//
// O pop-up nao le a config por conta propria porque nao fala com o backend --
// nao ha `go.app.Service` ali, de proposito (R-01: ele e nao interativo).
func aparenciaDe(cfg config.Config) overlay.UISettings {
	return overlay.UISettings{
		Theme:        cfg.UI.Theme,
		ShowWaveform: cfg.UI.Overlay.ShowWaveform,
		ShowText:     cfg.UI.Overlay.ShowText,
	}
}

// aplicarTemaDaJanela manda a barra de titulo nativa seguir `ui.theme`.
//
// As tres funcoes do runtime do Wails acabam na MESMA Window.SetTheme, que
// marca o tema como alterado e reaplica o CustomTheme inteiro -- inclusive
// quando o modo escolhido e SystemDefault, caso em que quem decide entre
// claro e escuro e o registro do Windows. Por isso basta chamar uma delas.
func (p *ponte) aplicarTemaDaJanela(ctxWails context.Context) {
	switch wintheme.Modo(p.app.Store.Current().UI.Theme) {
	case windows.Dark:
		wailsruntime.WindowSetDarkTheme(ctxWails)
	case windows.Light:
		wailsruntime.WindowSetLightTheme(ctxWails)
	default:
		wailsruntime.WindowSetSystemDefaultTheme(ctxWails)
	}
}

// ponte amarra o ciclo de vida do nucleo ao da janela.
type ponte struct {
	app *bootstrap.App
	// ctxPai carrega o cancelamento por SIGINT/SIGTERM vindo do main.
	ctxPai context.Context
	// chamados avisa que o app foi aberto de novo (ver ADR-017).
	chamados <-chan struct{}

	cancelar context.CancelFunc
	// popup e o pop-up do atalho. Nulo ate aoIniciar montar.
	popup *overlay.Overlay
	// bandejaFim fecha quando o icone da bandeja ja foi removido.
	bandejaFim chan struct{}
	// erros recebe o resultado das goroutines do nucleo. Buffer 4 para que
	// nenhuma fique presa tentando reportar depois do encerramento.
	erros chan error
	// paradas garante que esperarNucleo funcione mesmo se aoEncerrar nao for
	// chamado (wails.Run falhando antes de iniciar, por exemplo).
	paradas sync.Once
}

// aoIniciar sobe o nucleo. Chamado pelo Wails com o ctx DELE, que e o unico
// aceito por runtime.EventsEmit.
func (p *ponte) aoIniciar(ctxWails context.Context) {
	ctx, cancelar := context.WithCancel(p.ctxPai)
	p.cancelar = cancelar
	p.erros = make(chan error, 4)

	// O cancelamento do pai (Ctrl+C no terminal) tem de fechar a janela
	// tambem, senao o processo ficaria vivo com a UI aberta e o nucleo morto.
	go func() {
		<-ctx.Done()
		wailsruntime.Quit(ctxWails)
	}()

	// Abrir o app de novo traz de volta a janela que o X escondeu.
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-p.chamados:
				wailsruntime.WindowShow(ctxWails)
			}
		}
	}()

	go func() { p.erros <- p.app.Hotkeys.Run(ctx) }()

	if err := p.app.RegisterHotkeys(ctx); err != nil {
		// Conflito de atalho nao derruba o app: com a janela aberta o usuario
		// pode ditar pelo botao e trocar a combinacao nas configuracoes. E
		// justamente aqui que a UI vale mais que o modo headless.
		p.app.Logger.Warn("nenhum atalho ativo", slog.Any("erro", err))
		p.app.Bus.Publish(uibridge.EventSessionError, uibridge.SessionError{
			Code:        "hotkey_conflict",
			Message:     "o atalho configurado esta em uso por outro programa; escolha outro em Configuracoes",
			Recoverable: true,
		})
	}

	go func() { p.erros <- p.app.Orchestrator.Run(ctx) }()

	// Retencao do historico: varre na entrada e a cada seis horas.
	go func() { p.erros <- p.app.Retention.Run(ctx) }()

	// O pop-up e uma janela Win32 propria, nao uma janela do Wails (ADR-001).
	// Sobe aqui porque precisa dos mesmos eventos e do mesmo ciclo de vida.
	//
	// Falhar NAO derruba o app: sem WebView2 Runtime o usuario perde o
	// pop-up, mas o ditado continua funcionando -- o atalho, a transcricao e
	// a colagem nao dependem dele. Derrubar tudo por causa da janela
	// decorativa seria desproporcional.
	cfg := p.app.Store.Current()
	p.popup = overlay.New(overlay.Options{
		Assets:    frontend.Assets,
		Position:  cfg.UI.Overlay.Position,
		Opacity:   cfg.UI.Overlay.Opacity,
		HideDelay: time.Duration(cfg.UI.Overlay.HideDelayMillis) * time.Millisecond,
		// Pasta PROPRIA, e nao a da janela principal. O WebView2 recusa dois
		// ambientes com opcoes diferentes sobre a mesma pasta (0x8007139F), e o
		// Wails cria o dele com argumentos que o pop-up nao passa. Essa recusa
		// derruba o processo inteiro (ADR-013).
		DataPath: filepath.Join(p.app.DataDir, "webview2-popup"),
		UI:       aparenciaDe(cfg),
		OnError: func(err error) {
			p.app.Logger.Warn("pop-up do ditado", slog.Any("erro", err))
		},
	})
	go func() {
		if err := p.popup.Run(ctx); err != nil {
			p.app.Logger.Warn("o pop-up do ditado nao subiu; o ditado continua funcionando",
				slog.String("motivo", domain.Hint(err)), slog.Any("erro", err))
		}
	}()

	go func() { p.erros <- p.encaminharEventos(ctx, ctxWails) }()

	// Icone na bandeja: e por onde se encerra o app, ja que o X so esconde a
	// janela (ADR-018). Falhar nao derruba o ditado.
	p.bandejaFim = make(chan struct{})
	go func() {
		defer close(p.bandejaFim)
		err := tray.Run(ctx, tray.Opcoes{
			Dica:    "lunna-speak",
			AoAbrir: func() { wailsruntime.WindowShow(ctxWails) },
			AoSair:  func() { wailsruntime.Quit(ctxWails) },
			AoErro: func(err error) {
				p.app.Logger.Warn("icone na bandeja", slog.Any("erro", err))
			},
		})
		if err != nil {
			p.app.Logger.Warn("o icone na bandeja nao subiu; o ditado continua funcionando",
				slog.Any("erro", err))
		}
	}()

	p.app.Logger.Info("lunna-speak em execucao (janela)",
		slog.String("atalho", p.app.Store.Current().Hotkeys.Dictate))
}

// aoEncerrar para o nucleo quando a janela fecha de vez.
func (p *ponte) aoEncerrar(context.Context) {
	p.paradas.Do(func() {
		if p.cancelar != nil {
			p.cancelar()
		}
	})
}

// esperarNucleo devolve o primeiro erro das goroutines, se houver.
//
// Nao bloqueia esperando as tres: wails.Run ja retornou, a janela sumiu, e
// prender o processo aqui so atrasaria a saida. O que interessa e nao
// descartar em silencio um erro que ja aconteceu.
func (p *ponte) esperarNucleo() error {
	p.paradas.Do(func() {
		if p.cancelar != nil {
			p.cancelar()
		}
	})
	// Sair antes de a bandeja remover o icone deixaria um icone fantasma ate o
	// mouse passar por cima. O prazo evita prender o encerramento.
	if p.bandejaFim != nil {
		select {
		case <-p.bandejaFim:
		case <-time.After(2 * time.Second):
		}
	}
	if p.erros == nil {
		return nil
	}
	for {
		select {
		case err := <-p.erros:
			if err != nil {
				return err
			}
		default:
			return nil
		}
	}
}

// encaminharEventos drena o Bus e entrega cada evento ao JS.
//
// O payload vai CRU, sem o envelope ports.Event: o frontend assina pelo nome
// do evento (uibridge.EventXxx) e espera o payload direto, como esta no
// contrato em internal/uibridge. Mandar o envelope obrigaria cada handler do
// JS a desempacotar.
//
// Nao ha buffer nem fila aqui de proposito. O Bus ja aplica a politica de
// descarte (audio.levels e descartavel, state.changed nao), e uma segunda fila
// nesta camada so adicionaria atraso entre a voz e a onda na tela.
func (p *ponte) encaminharEventos(ctx, ctxWails context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-p.app.Bus.Notify():
			for _, ev := range p.app.Bus.Drain() {
				wailsruntime.EventsEmit(ctxWails, ev.Type, ev.Payload)
				// A config mudou em alguma janela. Sem isto o pop-up ficaria
				// no tema anterior ate o app reiniciar.
				if ev.Type == uibridge.EventConfigChanged {
					if p.popup != nil {
						p.popup.SetUI(aparenciaDe(p.app.Store.Current()))
					}
					// E a barra de titulo nativa tambem: ela nao e HTML, logo
					// nao muda quando o documento troca de data-theme. Sem
					// esta linha, trocar o tema nas configuracoes deixaria a
					// barra no tema anterior ate reiniciar o app.
					p.aplicarTemaDaJanela(ctxWails)
				}
				// O pop-up e a outra consumidora dos MESMOS eventos. Ele
				// decide sozinho quando aparecer e sumir, a partir de
				// state.changed -- espalhar essa regra por aqui so criaria um
				// segundo lugar para ela sair de sincronia.
				if p.popup != nil {
					p.popup.Post(ev.Type, ev.Payload)
				}
			}
		}
	}
}
