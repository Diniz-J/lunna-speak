package app_test

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
)

// logSeguro protege o buffer: o orquestrador loga de varias goroutines.
type logSeguro struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logSeguro) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *logSeguro) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// Log de ditado e dado sensivel: em info so entra o tamanho. O trecho do texto
// so aparece para quem liga o nivel debug.
func TestTextoDitadoSoApareceNoLogEmDebug(t *testing.T) {
	for _, c := range []struct {
		nivel    slog.Level
		temTexto bool
	}{{slog.LevelInfo, false}, {slog.LevelDebug, true}} {
		t.Run(c.nivel.String(), func(t *testing.T) {
			log := &logSeguro{}
			h := newHarnessComLog(t, nil,
				slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: c.nivel})))
			// Acentos separam contagem de caracteres de contagem de bytes.
			h.whis.Text = "implantação concluída"

			h.hot.PressDictate()
			h.waitState(domain.StateRecording)
			time.Sleep(30 * time.Millisecond)
			h.hot.ReleaseDictate()
			h.waitState(domain.StateIdle)

			saida := log.String()
			// Com o espaco final, sao 22 caracteres (25 bytes).
			if !strings.Contains(saida, "caracteres=22") {
				t.Errorf("faltou o tamanho do ditado no log:\n%s", saida)
			}
			if got := strings.Contains(saida, "implantação"); got != c.temTexto {
				t.Errorf("texto no log = %v, quer %v:\n%s", got, c.temTexto, saida)
			}
		})
	}
}
