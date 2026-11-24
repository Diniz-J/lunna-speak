package app_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	audiofake "github.com/Diniz-J/lunna-speak/internal/adapters/audio/fake"
	hotkeyfake "github.com/Diniz-J/lunna-speak/internal/adapters/hotkey/fake"
	injectfake "github.com/Diniz-J/lunna-speak/internal/adapters/inject/fake"
	"github.com/Diniz-J/lunna-speak/internal/adapters/storage/memory"
	whisperfake "github.com/Diniz-J/lunna-speak/internal/adapters/whisper/fake"
	"github.com/Diniz-J/lunna-speak/internal/app"
	"github.com/Diniz-J/lunna-speak/internal/config"
	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/events"
	"github.com/Diniz-J/lunna-speak/internal/ports"
	"github.com/Diniz-J/lunna-speak/internal/uibridge"
)

// harness monta o ciclo completo com fakes. Nenhuma chamada a Windows,
// whisper-server ou SQLite: e exatamente o que ports/adapters compra.
type harness struct {
	t      *testing.T
	orq    *app.Orchestrator
	bus    *events.Bus
	audio  *audiofake.Capture
	hot    *hotkeyfake.Listener
	inj    *injectfake.Injector
	whis   *whisperfake.Transcriber
	hist   *memory.History
	dict   *memory.Dictionary
	cancel context.CancelFunc
	done   chan error
}

func newHarness(t *testing.T, tune func(*config.Config)) *harness {
	t.Helper()

	cfg := config.Default()
	// Audio de teste e curto: baixa o piso para nao cair em ErrAudioTooShort.
	cfg.Audio.MinSegmentMillis = 50
	cfg.UI.Overlay.FPS = 120 // ticker rapido, teste nao espera 33 ms
	if tune != nil {
		tune(&cfg)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("config do teste invalida: %v", err)
	}

	h := &harness{
		t:     t,
		bus:   events.New(1024),
		audio: audiofake.NewWithTone(440, 600*time.Millisecond, 0.5),
		hot:   hotkeyfake.New(),
		inj:   injectfake.New(),
		whis:  whisperfake.New("deploy do cluster concluido"),
		hist:  memory.NewHistory(),
		dict: memory.NewDictionary(
			domain.Term{Term: "kubectl", Weight: 10, Enabled: true},
			domain.Term{Term: "Terraform", Weight: 5, Enabled: true},
		),
		done: make(chan error, 1),
	}

	orq, err := app.New(app.Deps{
		Config:      func() config.Config { return cfg },
		Capture:     h.audio,
		Transcriber: h.whis,
		Hotkeys:     h.hot,
		Injector:    h.inj,
		History:     h.hist,
		Dictionary:  h.dict,
		Events:      h.bus,
		Clock:       ports.SystemClock{},
		Log:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	h.orq = orq

	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	go func() { h.done <- orq.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-h.done:
		case <-time.After(3 * time.Second):
			t.Error("Run nao terminou apos o cancelamento do contexto")
		}
	})
	return h
}

// waitState espera o estado desejado por ate 2 s.
func (h *harness) waitState(want domain.State) {
	h.t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if h.orq.State() == want {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	h.t.Fatalf("estado = %s, esperava %s", h.orq.State(), want)
}

// waitEvent espera um evento de um tipo por ate 2 s.
func (h *harness) waitEvent(eventType string) ports.Event {
	h.t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, e := range h.bus.Drain() {
			if e.Type == eventType {
				return e
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	h.t.Fatalf("evento %s nao chegou", eventType)
	return ports.Event{}
}

func TestCicloCompletoColaOTexto(t *testing.T) {
	h := newHarness(t, nil)

	h.hot.PressDictate()
	h.waitState(domain.StateRecording)
	time.Sleep(30 * time.Millisecond) // deixa alguns frames entrarem
	h.hot.ReleaseDictate()
	h.waitState(domain.StateIdle)

	got := h.inj.Texts()
	if len(got) != 1 {
		t.Fatalf("quer 1 colagem, got %d (%v)", len(got), got)
	}
	// TrailingSpace padrao esta ligado.
	if got[0] != "deploy do cluster concluido " {
		t.Errorf("texto colado = %q", got[0])
	}
}

func TestOrdemDoClipboardEhSnapshotSetPasteRestore(t *testing.T) {
	h := newHarness(t, nil)
	h.inj.ClipboardContents = "conteudo anterior"

	h.hot.PressDictate()
	h.waitState(domain.StateRecording)
	time.Sleep(30 * time.Millisecond)
	h.hot.ReleaseDictate()
	h.waitState(domain.StateIdle)

	quer := []string{"snapshot", "set", "paste", "restore"}
	got := h.inj.Sequence()
	if len(got) != len(quer) {
		t.Fatalf("sequencia = %v", got)
	}
	for i := range quer {
		if got[i] != quer[i] {
			t.Fatalf("sequencia = %v, quer %v", got, quer)
		}
	}
	if h.inj.ClipboardContents != "conteudo anterior" {
		t.Errorf("o clipboard anterior nao foi restaurado: %q", h.inj.ClipboardContents)
	}
}

func TestDicionarioVaiNoInitialPrompt(t *testing.T) {
	h := newHarness(t, nil)

	h.hot.PressDictate()
	h.waitState(domain.StateRecording)
	time.Sleep(30 * time.Millisecond)
	h.hot.ReleaseDictate()
	h.waitState(domain.StateIdle)

	req, ok := h.whis.LastRequest()
	if !ok {
		t.Fatal("nenhum pedido chegou ao transcritor")
	}
	if req.InitialPrompt == "" {
		t.Fatal("initial_prompt vazio")
	}
	if req.Language != "pt" {
		t.Errorf("language = %q, quer pt", req.Language)
	}
}

func TestFalaCurtaNaoChamaOMotor(t *testing.T) {
	h := newHarness(t, func(c *config.Config) { c.Audio.MinSegmentMillis = 5000 })

	h.hot.PressDictate()
	h.waitState(domain.StateRecording)
	h.hot.ReleaseDictate()
	h.waitState(domain.StateIdle)

	if h.whis.Count() != 0 {
		t.Errorf("o motor foi chamado %d vez(es) com audio curto", h.whis.Count())
	}
	ev := h.waitEvent(uibridge.EventSessionError)
	se, _ := ev.Payload.(uibridge.SessionError)
	if se.Code != "audio_too_short" {
		t.Errorf("code = %q", se.Code)
	}
}

func TestFalhaDoMotorLevaAoEstadoDeErro(t *testing.T) {
	h := newHarness(t, nil)
	h.whis.FailWith = domain.Wrap("whisper", "processo caiu", domain.ErrEngineUnavailable)

	h.hot.PressDictate()
	h.waitState(domain.StateRecording)
	time.Sleep(30 * time.Millisecond)
	h.hot.ReleaseDictate()
	h.waitState(domain.StateError)

	ev := h.waitEvent(uibridge.EventSessionError)
	se, _ := ev.Payload.(uibridge.SessionError)
	if se.Code != "engine_unavailable" || !se.Recoverable {
		t.Errorf("payload inesperado: %+v", se)
	}
	if len(h.inj.Texts()) != 0 {
		t.Error("nada deveria ter sido colado")
	}

	// Falar de novo limpa o erro sem exigir reset explicito.
	h.whis.FailWith = nil
	h.hot.PressDictate()
	h.waitState(domain.StateRecording)
}

func TestCancelDuranteGravacaoDescartaOAudio(t *testing.T) {
	h := newHarness(t, nil)

	h.hot.PressDictate()
	h.waitState(domain.StateRecording)
	h.orq.Cancel()
	h.waitState(domain.StateIdle)

	time.Sleep(50 * time.Millisecond)
	if h.whis.Count() != 0 {
		t.Errorf("o motor nao deveria ser chamado apos cancelamento, got %d", h.whis.Count())
	}
	if len(h.inj.Texts()) != 0 {
		t.Error("nada deveria ter sido colado")
	}
}

func TestPressRepetidoDuranteCicloEhIgnorado(t *testing.T) {
	h := newHarness(t, nil)
	h.whis.Latency = 200 * time.Millisecond

	h.hot.PressDictate()
	h.waitState(domain.StateRecording)
	time.Sleep(30 * time.Millisecond)
	h.hot.ReleaseDictate()
	h.waitState(domain.StateTranscribing)

	h.hot.PressDictate() // deve ser ignorado
	if got := h.orq.State(); got != domain.StateTranscribing {
		t.Fatalf("estado = %s, deveria continuar transcribing", got)
	}
	h.waitState(domain.StateIdle)
	if h.whis.Count() != 1 {
		t.Errorf("o motor foi chamado %d vezes, quer 1", h.whis.Count())
	}
}

func TestFalhaAoGravarHistoricoNaoImpedeAColagem(t *testing.T) {
	h := newHarness(t, nil)
	h.hist.FailWith = errors.New("disco cheio")

	h.hot.PressDictate()
	h.waitState(domain.StateRecording)
	time.Sleep(30 * time.Millisecond)
	h.hot.ReleaseDictate()
	h.waitState(domain.StateIdle)

	if len(h.inj.Texts()) != 1 {
		t.Fatal("o texto deveria ter sido colado mesmo com o historico falhando")
	}
}

func TestFalhaNaColagemRegistraHistoricoComInjectedFalse(t *testing.T) {
	h := newHarness(t, nil)
	h.inj.FailWith = domain.Wrap("inject", "clipboard travado", domain.ErrClipboardLocked)

	h.hot.PressDictate()
	h.waitState(domain.StateRecording)
	time.Sleep(30 * time.Millisecond)
	h.hot.ReleaseDictate()
	h.waitState(domain.StateError)

	entries, err := h.hist.List(context.Background(), ports.HistoryQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("quer 1 entrada no historico, got %d", len(entries))
	}
	if entries[0].Injected {
		t.Error("Injected deveria ser false")
	}
	if entries[0].Text == "" {
		t.Error("o texto deveria estar salvo para recolagem manual")
	}
}

func TestModoPromptLigaPeloAppEmFoco(t *testing.T) {
	h := newHarness(t, nil)
	h.inj.Target.Executable = "WindowsTerminal.exe"

	h.hot.PressDictate()
	h.waitState(domain.StateRecording)
	time.Sleep(30 * time.Millisecond)
	h.hot.ReleaseDictate()
	h.waitState(domain.StateIdle)

	entries, _ := h.hist.List(context.Background(), ports.HistoryQuery{})
	if len(entries) != 1 {
		t.Fatalf("got %d entradas", len(entries))
	}
	if entries[0].Mode != domain.ModePrompt {
		t.Errorf("mode = %q, quer prompt", entries[0].Mode)
	}
}

func TestNiveisDeAudioSaoPublicados(t *testing.T) {
	h := newHarness(t, nil)

	h.hot.PressDictate()
	h.waitState(domain.StateRecording)
	ev := h.waitEvent(uibridge.EventAudioLevels)
	lv, ok := ev.Payload.(uibridge.AudioLevels)
	if !ok {
		t.Fatalf("payload = %T", ev.Payload)
	}
	if len(lv.Bands) != domain.BandCount {
		t.Errorf("len(bands) = %d, quer %d", len(lv.Bands), domain.BandCount)
	}
	h.orq.Cancel()
}

func TestTransicoesSaoPublicadasNaOrdem(t *testing.T) {
	h := newHarness(t, nil)

	h.hot.PressDictate()
	h.waitState(domain.StateRecording)
	time.Sleep(30 * time.Millisecond)
	h.hot.ReleaseDictate()
	h.waitState(domain.StateIdle)

	var seq []string
	for _, e := range h.bus.Drain() {
		if e.Type == uibridge.EventStateChanged {
			sc, _ := e.Payload.(uibridge.StateChanged)
			seq = append(seq, sc.To)
		}
	}
	quer := []string{"recording", "transcribing", "injecting", "idle"}
	if len(seq) < len(quer) {
		t.Fatalf("transicoes = %v", seq)
	}
	for i := range quer {
		if seq[i] != quer[i] {
			t.Fatalf("transicoes = %v, quer prefixo %v", seq, quer)
		}
	}
}

func TestNewRejeitaDependenciasFaltando(t *testing.T) {
	if _, err := app.New(app.Deps{}); err == nil {
		t.Fatal("deveria falhar sem Config")
	}
	if _, err := app.New(app.Deps{Config: config.Default}); err == nil {
		t.Fatal("deveria falhar sem adaptadores")
	}
}
