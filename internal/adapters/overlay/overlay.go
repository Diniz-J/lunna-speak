// Package overlay e o pop-up do atalho: uma janela Win32 propria, sem foco,
// hospedando um WebView2 com frontend/overlay.
//
// POR QUE UMA JANELA PROPRIA. O Wails v2 gerencia UMA janela (ADR-001), e o
// pop-up precisa de estilos que a janela principal nao pode ter.
//
// AS REGRAS DESTE PACOTE VIERAM DE MEDICAO, nao de suposicao. O experimento de
// prototypes/popup-sem-foco rodou num Windows real (25/11/2026) e estabeleceu:
//
//  1. WS_POPUP + WS_EX_NOACTIVATE|TOPMOST|TOOLWINDOW|LAYERED aparece sobre a
//     janela do usuario SEM roubar o foco, e o SendInput(Ctrl+V) entrega o
//     texto no destino certo com o pop-up visivel;
//  2. clicar em conteudo FOCAVEL dentro do pop-up o ativa, apesar do
//     MA_NOACTIVATE -- e a partir dali o ditado iria para o nosso proprio app.
//
// Dai as duas regras que este pacote impoe, e que nao sao negociaveis sem
// repetir o experimento:
//
//   - WS_EX_TRANSPARENT no estilo: o clique atravessa para a janela de baixo,
//     entao a situacao do item 2 nao e alcancavel pelo usuario;
//   - o documento do overlay nao contem nada focavel (a regra esta escrita
//     tambem em frontend/overlay/index.html, onde alguem tentaria adicionar um
//     botao de fechar).
//
// Ver docs/RISCOS.md, R-01, para os numeros.
package overlay

import (
	"context"
	"encoding/json"
	"io/fs"
	"sync"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/uibridge"
)

// Options parametriza o pop-up.
type Options struct {
	// Assets e a arvore da interface (frontend.Assets).
	Assets fs.FS
	// Position vem de ui.overlay.position.
	Position string
	// Opacity vem de ui.overlay.opacity (0..1).
	Opacity float64
	// HideDelay e quanto o pop-up fica visivel apos o fim do ciclo.
	HideDelay time.Duration
	// UI sao os ajustes de aparencia que o documento aplica sozinho.
	UI UISettings
	// Size em pixels. Zero usa o padrao.
	Size Size
	// DataPath e onde o WebView2 guarda cache e estado. Vazio deixa ele
	// escolher, o que significa %LOCALAPPDATA% sob o nome do executavel --
	// lixo que sobra depois de desinstalar.
	DataPath string
	// OnError recebe falhas que nao derrubam o pop-up, para o log. Nulo =
	// silencio.
	OnError func(error)
}

// tamanhoPadrao e o tamanho do cartao do pop-up.
//
// Casa com frontend/overlay/overlay.css, e a conta e esta: 6px de margem de
// cada lado (o espaco da sombra), 16px de padding de cada lado, a lua de 62px,
// 14px de intervalo e a onda de 320px -- 436 no total, com folga dentro dos
// 440. Na altura: os 62px da lua mais padding e margem, com espaco para as
// duas linhas do texto.
//
// Mudar aqui sem mudar la corta a onda ou deixa borda sobrando.
var tamanhoPadrao = Size{W: 440, H: 132}

// Overlay controla o pop-up.
//
// Ciclo de vida: New monta, Run bloqueia ate o ctx terminar, Show/Hide e Post
// podem ser chamados de qualquer goroutine.
type Overlay struct {
	opts Options

	// pedidos leva ordens para a goroutine que e dona da janela. O Win32
	// amarra a janela e a fila de mensagens ao THREAD que a criou, entao tudo
	// que toca a janela passa por aqui.
	pedidos chan pedido

	mu      sync.Mutex
	rodando bool
}

// UISettings sao os ajustes de ui.* que o DOCUMENTO do pop-up aplica.
//
// Vem do Go e nao de uma chamada do proprio pop-up porque ele nao fala com o
// backend: nao ha `go.app.Service` ali, de proposito (R-01, ele e nao
// interativo). O host le a config e empurra.
type UISettings struct {
	// Theme: "system", "light" ou "dark", como em ui.theme.
	Theme string `json:"theme"`
	// ShowWaveform e ShowText vem de ui.overlay.*.
	ShowWaveform bool `json:"showWaveform"`
	ShowText     bool `json:"showText"`
}

// EventUISettings e o tipo da mensagem que leva UISettings ao documento.
//
// Nao e um evento de uibridge: e uma conversa interna entre o host do pop-up e
// o seu proprio documento, e misturar os dois faria parecer que o backend
// publica aparencia no barramento.
const EventUISettings = "ui.settings"

type tipoPedido int

const (
	pedidoMostrar tipoPedido = iota
	pedidoOcultar
	pedidoEvento
	// pedidoAparencia atravessa a ponte MESMO com a janela oculta: o ajuste
	// precisa estar valendo quando ela aparecer, e o pop-up aparece e some
	// varias vezes por dia sem recarregar o documento.
	pedidoAparencia
)

type pedido struct {
	tipo    tipoPedido
	evento  string
	payload any
}

// New monta o pop-up. Nao cria janela nem sobe servidor: isso e do Run.
func New(opts Options) *Overlay {
	if opts.Size.W <= 0 || opts.Size.H <= 0 {
		opts.Size = tamanhoPadrao
	}
	if opts.Position == "" {
		opts.Position = PositionBottomCenter
	}
	if opts.HideDelay <= 0 {
		opts.HideDelay = 1500 * time.Millisecond
	}
	return &Overlay{
		opts: opts,
		// Buffer pequeno e envio nao-bloqueante: os eventos de nivel de audio
		// chegam a ~30/s e sao descartaveis por contrato. Travar quem publica
		// para entregar um quadro de onda seria o pior negocio possivel.
		pedidos: make(chan pedido, 16),
	}
}

// SetUI troca os ajustes de aparencia em tempo de execucao.
//
// Chamada quando a config muda em qualquer janela: sem isto, trocar o tema nas
// configuracoes mudaria a janela principal e deixaria o pop-up no tema
// anterior ate reiniciar o app.
func (o *Overlay) SetUI(ui UISettings) {
	o.mu.Lock()
	o.opts.UI = ui
	o.mu.Unlock()
	o.enviar(pedido{tipo: pedidoAparencia, evento: EventUISettings, payload: ui})
}

// uiAtual devolve os ajustes correntes sob o lock.
func (o *Overlay) uiAtual() UISettings {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.opts.UI
}

// Show pede para o pop-up aparecer. Nao bloqueia.
func (o *Overlay) Show() { o.enviar(pedido{tipo: pedidoMostrar}) }

// Hide pede para o pop-up sumir. Nao bloqueia.
func (o *Overlay) Hide() { o.enviar(pedido{tipo: pedidoOcultar}) }

// Post encaminha um evento do backend ao documento do pop-up.
//
// Tambem decide sozinho quando aparecer e sumir, a partir de state.changed:
// deixar essa decisao para quem publica espalharia a regra "o pop-up aparece
// ao gravar" por varios lugares.
func (o *Overlay) Post(evento string, payload any) {
	if evento == uibridge.EventStateChanged {
		if sc, ok := payload.(uibridge.StateChanged); ok {
			switch sc.To {
			case string(domain.StateRecording), string(domain.StateAwaiting):
				o.Show()
			case string(domain.StateIdle), string(domain.StateError):
				o.esconderDepois()
			}
		}
	}
	o.enviar(pedido{tipo: pedidoEvento, evento: evento, payload: payload})
}

// esconderDepois agenda o desaparecimento.
//
// A espera existe para o usuario conseguir LER o resultado: sumir no mesmo
// instante em que o texto e colado faria o pop-up piscar sem informar nada.
func (o *Overlay) esconderDepois() {
	go func() {
		time.Sleep(o.opts.HideDelay)
		o.Hide()
	}()
}

// enviar entrega um pedido sem nunca bloquear quem chamou.
func (o *Overlay) enviar(p pedido) {
	select {
	case o.pedidos <- p:
	default:
		// Fila cheia: descarta. Um quadro de onda perdido nao se nota; travar
		// o orquestrador por causa do pop-up se notaria muito.
	}
}

// mensagem e o que chega ao JS. O formato casa com o shim em
// frontend/overlay/webview2-shim.js.
type mensagem struct {
	Type    string `json:"type"`
	Payload any    `json:"payload"`
}

// chamadaJS monta a chamada que o host executa dentro do documento.
//
// A biblioteca go-webview2 nao expoe PostWebMessageAsJSON, so Eval -- entao a
// entrega e uma chamada de funcao com o payload serializado como literal.
//
// json.Marshal e o que torna isso seguro: ele escapa `<`, `>`, `&` e tambem
// U+2028/U+2029, que sao validos em JSON mas quebram um literal de string em
// JS. Sem esse escape, uma transcricao seria vetor de injecao, porque o texto
// vem do que o usuario falou. Nada e concatenado a mao aqui.
func (o *Overlay) chamadaJS(evento string, payload any) (string, error) {
	b, err := json.Marshal(mensagem{Type: evento, Payload: payload})
	if err != nil {
		return "", domain.Wrap("overlay.post", "evento nao serializavel", err)
	}
	return "window.__lunnaOverlayPost(" + string(b) + ")", nil
}

func (o *Overlay) erro(err error) {
	if err != nil && o.opts.OnError != nil {
		o.opts.OnError(err)
	}
}

// Run bloqueia ate o ctx terminar. A implementacao real esta em
// window_windows.go; fora do Windows, window_other.go devolve
// ErrUnsupportedPlatform sem gastar goroutine.
func (o *Overlay) Run(ctx context.Context) error {
	o.mu.Lock()
	if o.rodando {
		o.mu.Unlock()
		return domain.Wrap("overlay.Run", "o pop-up ja esta rodando", domain.ErrInvalidConfig)
	}
	o.rodando = true
	o.mu.Unlock()
	defer func() {
		o.mu.Lock()
		o.rodando = false
		o.mu.Unlock()
	}()

	return o.run(ctx)
}
