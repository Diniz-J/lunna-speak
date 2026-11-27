// Package app contem os servicos de aplicacao: a orquestracao do ciclo de
// ditado e os casos de uso expostos a UI. Depende apenas de domain, ports e
// config — nunca de um adaptador concreto.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/config"
	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
	"github.com/Diniz-J/lunna-speak/internal/uibridge"
)

// Deps sao as dependencias do orquestrador. Todas as de infraestrutura sao
// interfaces de ports, o que permite montar o ciclo completo nos testes com
// fakes e sem Windows.
type Deps struct {
	// Config e lido a cada ciclo (nao cacheado) para que mudanca de
	// configuracao valha no proximo ditado sem reiniciar o app.
	Config func() config.Config

	Capture     ports.AudioCapture
	Transcriber ports.Transcriber
	Hotkeys     ports.HotkeyListener
	Injector    ports.TextInjector
	History     ports.HistoryRepository
	Dictionary  ports.DictionaryRepository
	// Post e aplicado em cadeia, na ordem do slice. Pode ser vazio.
	Post []ports.TextPostProcessor
	// VAD e opcional (nil = desligado).
	VAD    ports.VoiceActivityDetector
	Events ports.EventSink
	Clock  ports.Clock
	Log    *slog.Logger
}

// Orchestrator executa a maquina de estados do ditado.
//
// Modelo de concorrencia (invariante central do projeto):
//
//	Run() e a UNICA goroutine que le e escreve o estado. Todo o resto
//	(hotkey, UI, gravacao, transcricao) se comunica com ela por canais.
//	Isso elimina lock no caminho quente e torna a maquina de estados
//	testavel passo a passo.
//
//	- goroutine de gravacao: consome frames do AudioCapture, acumula no
//	  segmentBuffer e publica niveis a ~FPS. Termina quando o canal de frames
//	  fecha ou quando recebe ordem de parada; entrega o segmento por canal.
//	- goroutine de ciclo: faz transcricao + pos-processamento + colagem +
//	  persistencia, tudo com context cancelavel; entrega o resultado por canal.
//	- Run nunca executa I/O bloqueante: so coordena.
type Orchestrator struct {
	deps Deps

	// commands traz pedidos da UI e dos atalhos. Buffer 1 e proposital: um
	// segundo comando identico em voo e redundante (press/press), e um comando
	// diferente (cancel) deve chegar mesmo com a fila cheia — por isso
	// enqueue() descarta o pendente quando o novo tem prioridade.
	commands chan command
	cmdMu    sync.Mutex

	state   atomic.Value // domain.State
	modeVal atomic.Value // string (domain.Mode)
	cycleID atomic.Uint64

	// recording guarda o controle da gravacao em andamento.
	recStop chan struct{}
	recDone chan recResult
	// pressadoEm e o instante do press que abriu a gravacao atual, usado para
	// medir quanto tempo a tecla ficou segurada (hotkeys.minHoldMs).
	pressadoEm time.Time
	// recCheio avisa que a gravacao do modo alternado chegou ao limite (nil no
	// modo segurar). cheio marca que foi por isso que ela parou, e pendente
	// guarda o audio ate o usuario responder.
	recCheio <-chan struct{}
	cheio    bool
	pendente *recResult

	cycleDone chan cycleResult
	cancelCur func()
}

type commandKind int

const (
	cmdPress commandKind = iota
	cmdRelease
	cmdCancel
	// cmdToggle e o toque no atalho no modo alternado.
	cmdToggle
	cmdSetMode
	cmdReset
)

type command struct {
	kind commandKind
	mode domain.Mode
	at   time.Time
}

// toqueAcidental diz se a tecla foi segurada por menos que hotkeys.minHoldMs.
//
// Mede o TEMPO DE TECLA, nao a duracao do audio: sao coisas diferentes, e so
// esta consegue distinguir "nao quis" de "quis e falou pouco". Com o piso de
// audio sozinho, rocar o atalho produzia um pop-up entrando com animacao e
// saindo com mensagem de erro.
//
// Devolve false sempre que NAO DA PARA MEDIR: minimo desligado, sem press
// registrado, instante zerado, ou duracao negativa. Na duvida o ditado segue --
// perder uma transcricao por uma medicao incerta e pior que atender um toque
// a toa.
//
// A DURACAO NEGATIVA nao e hipotese de laboratorio: os instantes vem do `At`
// dos eventos de atalho, carimbados pelo sistema, e um ajuste de relogio ou um
// par fora de ordem produz release antes do press. Sem a guarda, qualquer
// negativo e menor que o minimo e o ditado seria descartado em silencio --
// exatamente o modo de falha mais dificil de diagnosticar, porque nao deixa
// mensagem. Encontrada por teste de mutacao: a guarda de `minimo <= 0` sozinha
// nao era exercitada por nenhum teste, e investigar o porque revelou isto.
func (o *Orchestrator) toqueAcidental(soltoEm time.Time) bool {
	minimo := o.deps.Config().Derive().MinHold
	if minimo <= 0 || o.pressadoEm.IsZero() || soltoEm.IsZero() {
		return false
	}
	segurado := soltoEm.Sub(o.pressadoEm)
	if segurado < 0 {
		return false
	}
	return segurado < minimo
}

// priority define quem sobrepoe quem na fila de 1 posicao.
func (c command) priority() int {
	switch c.kind {
	case cmdCancel:
		return 3
	case cmdRelease:
		return 2
	default:
		return 1
	}
}

type recResult struct {
	segment domain.Segment
	// recortado e quanto de silencio saiu das pontas antes de transcrever.
	recortado time.Duration
	dropped   uint64
	err       error
}

type cycleResult struct {
	transcript domain.Transcript
	metrics    domain.Metrics
	historyID  int64
	err        error
}

// New monta o orquestrador. Falha se uma dependencia obrigatoria estiver nil —
// melhor um erro no boot que um nil panic no primeiro ditado.
func New(d Deps) (*Orchestrator, error) {
	if d.Config == nil {
		return nil, fmt.Errorf("app.New: Config e obrigatorio")
	}
	if d.Capture == nil || d.Transcriber == nil || d.Injector == nil {
		return nil, fmt.Errorf("app.New: Capture, Transcriber e Injector sao obrigatorios")
	}
	if d.Events == nil {
		return nil, fmt.Errorf("app.New: Events e obrigatorio")
	}
	if d.Clock == nil {
		d.Clock = ports.SystemClock{}
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	o := &Orchestrator{
		deps:      d,
		commands:  make(chan command, 1),
		cycleDone: make(chan cycleResult, 1),
	}
	o.state.Store(domain.StateIdle)
	return o, nil
}

// State devolve o estado atual. Seguro de chamar de qualquer goroutine.
func (o *Orchestrator) State() domain.State {
	s, _ := o.state.Load().(domain.State)
	return s
}

// A API de comando (Press, Release, Cancel, Reset, SetMode) nao bloqueia: um
// comando que nao couber na fila e descartado ou substitui o pendente conforme
// a prioridade. Travar a UI ou o bombeamento de mensagens do Windows por causa
// de uma fila cheia seria pior que perder um acionamento.

// Press inicia a gravacao (equivale a pressionar o atalho).
func (o *Orchestrator) Press() { o.enqueue(command{kind: cmdPress, at: o.deps.Clock.Now()}) }

// Release encerra a gravacao e dispara a transcricao.
func (o *Orchestrator) Release() { o.enqueue(command{kind: cmdRelease, at: o.deps.Clock.Now()}) }

// Cancel aborta o ciclo em andamento.
func (o *Orchestrator) Cancel() { o.enqueue(command{kind: cmdCancel, at: o.deps.Clock.Now()}) }

// Reset reconhece um erro e volta ao estado ocioso.
func (o *Orchestrator) Reset() { o.enqueue(command{kind: cmdReset, at: o.deps.Clock.Now()}) }

// SetMode alterna entre prose e prompt.
func (o *Orchestrator) SetMode(m domain.Mode) {
	o.enqueue(command{kind: cmdSetMode, mode: m, at: o.deps.Clock.Now()})
}

func (o *Orchestrator) enqueue(c command) {
	o.cmdMu.Lock()
	defer o.cmdMu.Unlock()
	select {
	case o.commands <- c:
		return
	default:
	}
	// Fila cheia: so substitui se o novo comando tiver prioridade maior.
	select {
	case old := <-o.commands:
		if c.priority() >= old.priority() {
			o.commands <- c
		} else {
			o.commands <- old
		}
	default:
		select {
		case o.commands <- c:
		default:
		}
	}
}

// Run executa o laco principal. Retorna nil quando ctx termina.
//
// Contrato: chamar uma unica vez. Encerrar ctx interrompe gravacao e ciclo em
// andamento (os sub-contextos sao filhos deste).
func (o *Orchestrator) Run(ctx context.Context) error {
	defer o.stopRecording()

	var hotkeys <-chan ports.HotkeyEvent
	if o.deps.Hotkeys != nil {
		hotkeys = o.deps.Hotkeys.Events()
	}

	for {
		// recDone e nil quando nao ha gravacao: um select sobre canal nil
		// simplesmente nunca dispara, o que dispensa flags de controle.
		var recDone <-chan recResult = o.recDone

		select {
		case <-ctx.Done():
			return nil

		case ev, ok := <-hotkeys:
			if !ok {
				hotkeys = nil
				continue
			}
			o.onHotkey(ctx, ev)

		case c := <-o.commands:
			o.onCommand(ctx, c)

		case <-o.recCheio:
			o.recCheio = nil
			if o.State() == domain.StateRecording {
				o.cheio = true
				o.stopRecording()
			}

		case r := <-recDone:
			o.onRecordingFinished(ctx, r)

		case r := <-o.cycleDone:
			o.onCycleFinished(r)
		}
	}
}

func (o *Orchestrator) onHotkey(ctx context.Context, ev ports.HotkeyEvent) {
	alternado := o.deps.Config().Hotkeys.Mode == config.HotkeyToggle
	switch {
	case ev.Action == ports.ActionCancel:
		o.onCommand(ctx, command{kind: cmdCancel, at: ev.At})
	case ev.Action == ports.ActionDictate && alternado:
		// Soltar a tecla nao significa nada aqui.
		if ev.Kind == ports.KindPressed {
			o.onCommand(ctx, command{kind: cmdToggle, at: ev.At})
		}
	case ev.Action == ports.ActionDictate && ev.Kind == ports.KindPressed:
		o.onCommand(ctx, command{kind: cmdPress, at: ev.At})
	case ev.Action == ports.ActionDictate && ev.Kind == ports.KindReleased:
		o.onCommand(ctx, command{kind: cmdRelease, at: ev.At})
	case ev.Action == ports.ActionTogglePromptMode && ev.Kind == ports.KindPressed:
		mode := domain.ModePrompt
		if o.mode() == domain.ModePrompt {
			mode = domain.ModeProse
		}
		o.onCommand(ctx, command{kind: cmdSetMode, mode: mode, at: ev.At})
	}
}

func (o *Orchestrator) onCommand(ctx context.Context, c command) {
	switch c.kind {
	case cmdPress:
		if o.State() == domain.StateAwaiting {
			o.confirmar(ctx)
			return
		}
		o.startRecording(ctx, c.at)
	case cmdToggle:
		switch o.State() {
		case domain.StateRecording:
			o.stopRecording()
		case domain.StateAwaiting:
			o.confirmar(ctx)
		default:
			o.startRecording(ctx, c.at)
		}
	case cmdRelease:
		// TOQUE ACIDENTAL: a tecla mal foi encostada. Cancelar em vez de
		// parar e transcrever -- cancelCycle ja descarta o audio em silencio
		// quando o cancelamento chega durante a gravacao, e silencio e
		// exatamente a resposta certa para algo que o usuario nao quis fazer.
		//
		// E DIFERENTE do piso de duracao do audio (audio.minSegmentMs), que
		// avisa "fala curta demais": la o usuario QUIS ditar e nao deu para
		// ouvir; aqui ele nao quis nada, e uma mensagem seria ruido.
		if o.toqueAcidental(c.at) {
			o.deps.Log.Debug("toque acidental no atalho; ciclo descartado",
				slog.Duration("segurado", c.at.Sub(o.pressadoEm)))
			o.cancelCycle()
			return
		}
		o.stopRecording()
	case cmdCancel:
		o.cancelCycle()
	case cmdReset:
		if o.State() == domain.StateError {
			o.transition(domain.TriggerReset)
		}
	case cmdSetMode:
		o.modeVal.Store(string(c.mode))
		o.deps.Events.Publish(uibridge.EventStateChanged, uibridge.StateChanged{
			From: string(o.State()), To: string(o.State()),
			CycleID: o.cycleIDString(), Mode: string(c.mode),
		})
	}
}

func (o *Orchestrator) mode() domain.Mode {
	if v, ok := o.modeVal.Load().(string); ok && v != "" {
		return domain.Mode(v)
	}
	return domain.Mode(o.deps.Config().Output.Mode)
}

// transition aplica a transicao e publica o evento. Chamada SOMENTE pela
// goroutine de Run. Uma transicao invalida e registrada em log e ignorada: o
// estado nunca fica inconsistente por causa de um gatilho fora de ordem
// (ex.: release chegando depois de um cancel).
func (o *Orchestrator) transition(t domain.Trigger) bool {
	from := o.State()
	to, err := from.Next(t)
	if err != nil {
		o.deps.Log.Debug("transicao ignorada",
			slog.String("de", string(from)), slog.String("gatilho", string(t)))
		return false
	}
	o.state.Store(to)
	var pergunta string
	switch hk := o.deps.Config().Hotkeys; {
	case to == domain.StateAwaiting:
		pergunta = perguntaDoLimite(hk)
	case to == domain.StateRecording && hk.Mode == config.HotkeyToggle:
		// No alternado soltar a tecla nao encerra: o pop-up diz como.
		pergunta = exibirCombo(hk.Dictate) + " para transcrever"
	}
	o.deps.Events.Publish(uibridge.EventStateChanged, uibridge.StateChanged{
		From: string(from), To: string(to), CycleID: o.cycleIDString(), Mode: string(o.mode()),
		Prompt: pergunta,
	})
	return true
}

func (o *Orchestrator) cycleIDString() string {
	return fmt.Sprintf("c%d", o.cycleID.Load())
}

// perguntaDoLimite e o texto do pop-up. A resposta vem pelos atalhos porque o
// pop-up nao aceita clique: aceitar tiraria o foco da janela de destino (R-01).
func perguntaDoLimite(h config.Hotkeys) string {
	return "Limite atingido. " + exibirCombo(h.Dictate) + " transcreve, " +
		exibirCombo(h.Cancel) + " descarta."
}

// exibirCombo escreve "ctrl+alt+j" como "Ctrl+Alt+J".
func exibirCombo(combo string) string {
	partes := strings.Split(combo, "+")
	for i, p := range partes {
		if p != "" {
			partes[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(partes, "+")
}

// publishError traduz um erro de dominio em um evento pronto para a UI.
func (o *Orchestrator) publishError(err error) {
	code, msg, recoverable := classify(err)
	o.deps.Events.Publish(uibridge.EventSessionError, uibridge.SessionError{
		Code: code, Message: msg, Detail: err.Error(),
		CycleID: o.cycleIDString(), Recoverable: recoverable,
	})
	o.deps.Log.Error("ciclo falhou", slog.String("codigo", code), slog.Any("erro", err))
}

// classify mapeia erro -> (codigo estavel, mensagem em pt-BR, recuperavel).
// Esta funcao e o unico lugar do projeto que transforma erro em texto de UI.
func classify(err error) (code, msg string, recoverable bool) {
	switch {
	case errors.Is(err, domain.ErrAudioTooShort):
		return "audio_too_short", "Fala curta demais. Grave um pouco mais e tente de novo.", true
	case errors.Is(err, domain.ErrDeviceUnavailable), errors.Is(err, domain.ErrDeviceNotFound):
		return "device_unavailable", "Microfone indisponivel. Verifique o dispositivo e a permissao do Windows.", true
	case errors.Is(err, domain.ErrEngineUnavailable):
		return "engine_unavailable", "O motor de transcricao nao esta respondendo.", true
	case errors.Is(err, domain.ErrEngineBusy):
		return "engine_busy", "Ainda transcrevendo o ditado anterior.", true
	case errors.Is(err, domain.ErrModelMissing), errors.Is(err, domain.ErrChecksumMismatch):
		return "model_missing", "O modelo de transcricao nao esta disponivel.", true
	case errors.Is(err, domain.ErrClipboardLocked):
		return "clipboard_locked", "Outro programa esta usando a area de transferencia.", true
	case errors.Is(err, domain.ErrNoFocusTarget):
		return "no_focus_target", "Nenhuma janela em foco para receber o texto.", true
	case errors.Is(err, domain.ErrUnsupportedPlatform):
		return "unsupported_platform", "Esta funcao existe apenas no Windows.", false
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout", "A transcricao passou do tempo limite.", true
	case errors.Is(err, context.Canceled), errors.Is(err, domain.ErrCanceled):
		return "canceled", "Ditado cancelado.", true
	default:
		if h := domain.Hint(err); h != "" {
			return "unknown", h, true
		}
		return "unknown", "Falha inesperada no ditado.", true
	}
}

// trimForLog corta textos longos no log para nao vazar transcricoes inteiras.
func trimForLog(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 48 {
		return s[:48] + "..."
	}
	return s
}
