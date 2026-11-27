package app_test

import (
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/config"
	"github.com/Diniz-J/lunna-speak/internal/domain"
)

var campoRecortado = regexp.MustCompile(`recortado_ms=(\d+)`)

// ditarComPontas dita 600 ms de fala entre 800 ms de silencio de cada lado.
func ditarComPontas(t *testing.T, ligado bool) (*harness, string) {
	t.Helper()
	log := &logSeguro{}
	h := newHarnessComLog(t, func(c *config.Config) { c.Audio.VAD.Enabled = ligado },
		slog.New(slog.NewTextHandler(log, nil)))
	audio := append(silencio(800*time.Millisecond), tom(440, 600*time.Millisecond, 0.5)...)
	h.audio.SetSamples(append(audio, silencio(800*time.Millisecond)...))

	h.hot.PressDictate()
	h.waitState(domain.StateRecording)
	h.esperarAudio()
	h.hot.ReleaseDictate()
	h.waitState(domain.StateIdle)
	return h, log.String()
}

// A opcao e lida a cada ditado: o detector existe sempre e e a config que
// decide, para valer sem reiniciar o app.
func TestRecorteSoValeLigadoEVaiParaOLog(t *testing.T) {
	for _, ligado := range []bool{false, true} {
		h, saida := ditarComPontas(t, ligado)

		req, ok := h.whis.LastRequest()
		if !ok {
			t.Fatalf("ligado=%v: nada chegou ao motor", ligado)
		}
		cortado := 2200*time.Millisecond - req.Segment.Duration()
		m := campoRecortado.FindStringSubmatch(saida)
		if m == nil {
			t.Fatalf("ligado=%v: o log nao diz quanto foi cortado:\n%s", ligado, saida)
		}
		noLog, err := strconv.Atoi(m[1])
		if err != nil {
			t.Fatal(err)
		}
		if int64(noLog) != cortado.Milliseconds() {
			t.Errorf("ligado=%v: log diz %d ms, o motor recebeu %v a menos", ligado, noLog, cortado)
		}
		if ligado && cortado < 500*time.Millisecond {
			t.Errorf("ligado: cortou so %v", cortado)
		}
		if !ligado && cortado != 0 {
			t.Errorf("desligado: cortou %v", cortado)
		}
	}
}

// Se o recorte comer a fala inteira, o log tem de mostrar que foi ele.
func TestDitadoDescartadoPeloRecorteDizQuantoCortou(t *testing.T) {
	log := &logSeguro{}
	h := newHarnessComLog(t, func(c *config.Config) { c.Audio.VAD.Enabled = true },
		slog.New(slog.NewTextHandler(log, nil)))
	h.audio.SetSamples(silencio(800 * time.Millisecond))

	h.hot.PressDictate()
	h.waitState(domain.StateRecording)
	h.esperarAudio()
	h.hot.ReleaseDictate()
	h.waitState(domain.StateIdle)

	if saida := log.String(); !strings.Contains(saida, "recortados 800ms") {
		t.Errorf("faltou dizer o que foi cortado:\n%s", saida)
	}
}
