package app_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/config"
	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
	"github.com/Diniz-J/lunna-speak/internal/uibridge"
)

// alternado monta o ciclo no modo alternado, com o limite no minimo aceito.
func alternado(t *testing.T) *harness {
	t.Helper()
	return newHarness(t, func(c *config.Config) {
		c.Hotkeys.Mode = config.HotkeyToggle
		// Ligado de proposito: dois toques rapidos nao podem virar "toque
		// acidental".
		c.Hotkeys.MinHoldMillis = 250
		c.Audio.MaxSegmentSeconds = 5
	})
}

// falaLonga passa do limite de 5 s; a primeira amostra marca o comeco.
func falaLonga() []float32 {
	s := tom(440, 8*time.Second, 0.5)
	s[0] = 0.9
	return s
}

func captureCanonica() ports.CaptureConfig {
	return ports.CaptureConfig{Format: domain.CanonicalFormat(), FrameMillis: 20}
}

// esperarAudio espera o duble entregar todas as amostras. O estado vira
// "recording" ANTES de a captura comecar, e ate la Drained devolve um canal
// nulo, que nunca fecha.
func (h *harness) esperarAudio() {
	h.t.Helper()
	prazo := time.After(3 * time.Second)
	for h.audio.Drained() == nil {
		select {
		case <-prazo:
			h.t.Fatal("a captura falsa nao comecou")
		case <-time.After(time.Millisecond):
		}
	}
	select {
	case <-h.audio.Drained():
	case <-prazo:
		h.t.Fatal("o audio falso nao terminou de ser entregue")
	}
}

// segue confirma que o estado nao muda por um tempo.
func (h *harness) segue(estado domain.State) {
	h.t.Helper()
	time.Sleep(80 * time.Millisecond)
	if got := h.orq.State(); got != estado {
		h.t.Fatalf("estado = %s, deveria continuar %s", got, estado)
	}
}

// ateOLimite grava ate o app parar e perguntar.
func ateOLimite(t *testing.T) *harness {
	t.Helper()
	h := alternado(t)
	h.audio.SetSamples(falaLonga())
	h.hot.PressDictate()
	h.hot.ReleaseDictate()
	h.waitState(domain.StateAwaiting)
	return h
}

func TestModoAlternadoUmToqueComecaEOutroTranscreve(t *testing.T) {
	h := alternado(t)

	h.hot.PressDictate()
	h.waitState(domain.StateRecording)
	h.hot.ReleaseDictate()
	h.segue(domain.StateRecording)

	h.hot.PressDictate()
	h.hot.ReleaseDictate()
	h.waitState(domain.StateIdle)

	if got := h.inj.Texts(); len(got) != 1 {
		t.Fatalf("quer 1 colagem, got %v", got)
	}
}

// O pop-up precisa dizer como encerrar: no alternado soltar a tecla nao basta.
func TestSoOModoAlternadoDizComoParar(t *testing.T) {
	for _, c := range []struct {
		modo, quer string
	}{
		{config.HotkeyToggle, "Ctrl+Alt+Space para transcrever"},
		{config.HotkeyHold, ""},
	} {
		h := newHarness(t, func(cfg *config.Config) { cfg.Hotkeys.Mode = c.modo })
		h.hot.PressDictate()
		h.waitState(domain.StateRecording)

		sc, ok := h.waitEvent(uibridge.EventStateChanged).Payload.(uibridge.StateChanged)
		if !ok || sc.To != string(domain.StateRecording) || sc.Prompt != c.quer {
			t.Errorf("%s: evento = %+v, quer prompt %q", c.modo, sc, c.quer)
		}
	}
}

func TestLimiteParaDeGravarEPergunta(t *testing.T) {
	h := alternado(t)
	h.audio.SetSamples(falaLonga())
	h.hot.PressDictate()

	var pergunta string
	limite := time.Now().Add(2 * time.Second)
	for pergunta == "" && time.Now().Before(limite) {
		for _, e := range h.bus.Drain() {
			if sc, ok := e.Payload.(uibridge.StateChanged); ok && sc.To == string(domain.StateAwaiting) {
				pergunta = sc.Prompt
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	for _, trecho := range []string{"Ctrl+Alt+Space transcreve", "Ctrl+Alt+Escape descarta"} {
		if !strings.Contains(pergunta, trecho) {
			t.Errorf("pergunta = %q, falta %q", pergunta, trecho)
		}
	}
	// Sem resposta, nada e transcrito nem colado.
	h.segue(domain.StateAwaiting)
	if h.whis.Count() != 0 || len(h.inj.Texts()) != 0 {
		t.Errorf("motor=%d colagens=%v antes da resposta", h.whis.Count(), h.inj.Texts())
	}
	// E o microfone ja foi solto.
	if _, err := h.audio.Start(t.Context(), captureCanonica()); err != nil {
		t.Errorf("o microfone continua aberto: %v", err)
	}
}

func TestNoLimiteOAtalhoDeDitadoTranscreveDesdeOComeco(t *testing.T) {
	h := ateOLimite(t)

	h.hot.PressDictate()
	h.hot.ReleaseDictate()
	h.waitState(domain.StateIdle)

	if got := h.inj.Texts(); len(got) != 1 {
		t.Fatalf("quer 1 colagem, got %v", got)
	}
	req, ok := h.whis.LastRequest()
	if !ok {
		t.Fatal("nada chegou ao motor")
	}
	if d := req.Segment.Duration(); d < 5*time.Second || d > 5*time.Second+100*time.Millisecond {
		t.Errorf("duracao = %v, quer os 5 s do limite", d)
	}
	if req.Segment.Samples[0] != 0.9 || req.Segment.Truncated {
		t.Errorf("o comeco da fala se perdeu (primeira=%v truncado=%v)",
			req.Segment.Samples[0], req.Segment.Truncated)
	}
}

func TestNoLimiteOCancelarDescarta(t *testing.T) {
	h := ateOLimite(t)

	h.hot.Emit(ports.ActionCancel, ports.KindPressed)
	h.waitState(domain.StateIdle)
	if h.whis.Count() != 0 || len(h.inj.Texts()) != 0 {
		t.Fatalf("motor=%d colagens=%v depois de descartar", h.whis.Count(), h.inj.Texts())
	}

	// O proximo toque grava de novo, em vez de reaproveitar o audio velho.
	h.audio.SetSamples(tom(440, 600*time.Millisecond, 0.5))
	h.hot.PressDictate()
	h.waitState(domain.StateRecording)
}

func TestBotaoDaJanelaTambemRespondeAPergunta(t *testing.T) {
	h := ateOLimite(t)
	h.orq.Press()
	h.waitState(domain.StateIdle)
	if len(h.inj.Texts()) != 1 {
		t.Fatal("o texto deveria ter sido colado")
	}
}

func TestModoSegurarNaoPerguntaNoLimite(t *testing.T) {
	h := newHarness(t, func(c *config.Config) { c.Audio.MaxSegmentSeconds = 5 })
	h.audio.SetSamples(falaLonga())

	h.hot.PressDictate()
	h.waitState(domain.StateRecording)
	h.esperarAudio()
	h.segue(domain.StateRecording)
	h.hot.ReleaseDictate()
	h.waitState(domain.StateIdle)

	req, ok := h.whis.LastRequest()
	if !ok || !req.Segment.Truncated {
		t.Errorf("no modo segurar o comeco e descartado, como antes (ok=%v)", ok)
	}
}
