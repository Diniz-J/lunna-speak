// Package fake implementa ports.AudioCapture em memoria, sem microfone.
//
// Existe para que o ciclo completo de ditado seja testavel em qualquer
// plataforma: e o adaptador usado pelos testes de internal/app e pelo
// subcomando "lunnactl bench", que precisa alimentar audio de arquivos WAV.
package fake

import (
	"context"
	"math"
	"sync"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Capture entrega frames a partir de um buffer pre-carregado.
type Capture struct {
	mu      sync.Mutex
	samples []float32
	// Realtime true entrega os frames no ritmo do audio (util para testar a
	// taxa de ~30 fps dos niveis); false entrega o mais rapido possivel.
	Realtime bool
	// FailOnStart, quando nao nil, e devolvido por Start.
	FailOnStart error
	// CloseErr e devolvido por Err() depois do canal fechar.
	CloseErr error

	running bool
	stop    chan struct{}
	err     error
}

var _ ports.AudioCapture = (*Capture)(nil)
var _ ports.DeviceEnumerator = (*Capture)(nil)

// NewWithSamples cria um Capture que entrega exatamente estas amostras.
func NewWithSamples(samples []float32) *Capture {
	return &Capture{samples: samples}
}

// NewWithTone cria um Capture com uma senoide de freq Hz e duracao d, util
// para checar niveis e bandas sem arquivo de audio.
func NewWithTone(freq float64, d time.Duration, amp float32) *Capture {
	f := domain.CanonicalFormat()
	n := f.FrameSamples(d)
	s := make([]float32, n)
	for i := range s {
		s[i] = amp * float32(math.Sin(2*math.Pi*freq*float64(i)/float64(f.SampleRate)))
	}
	return &Capture{samples: s}
}

// SetSamples troca o audio entregue na proxima captura.
func (c *Capture) SetSamples(s []float32) {
	c.mu.Lock()
	c.samples = s
	c.mu.Unlock()
}

// Start implementa ports.AudioCapture.
func (c *Capture) Start(ctx context.Context, cfg ports.CaptureConfig) (<-chan domain.Frame, error) {
	if c.FailOnStart != nil {
		return nil, c.FailOnStart
	}
	c.mu.Lock()
	if c.running {
		c.mu.Unlock()
		return nil, domain.Wrap("fake.Start", "captura ja em andamento", domain.ErrDeviceUnavailable)
	}
	c.running = true
	c.err = nil
	samples := c.samples
	c.stop = make(chan struct{})
	stop := c.stop
	c.mu.Unlock()

	frameMs := cfg.FrameMillis
	if frameMs <= 0 {
		frameMs = 20
	}
	format := cfg.Format
	if format.SampleRate == 0 {
		format = domain.CanonicalFormat()
	}
	per := format.FrameSamples(time.Duration(frameMs) * time.Millisecond)

	out := make(chan domain.Frame, 4)
	go func() {
		defer close(out)
		defer func() {
			c.mu.Lock()
			c.running = false
			c.err = c.CloseErr
			c.mu.Unlock()
		}()

		var seq uint64
		for off := 0; off < len(samples); off += per {
			end := min(off+per, len(samples))
			chunk := make([]float32, end-off)
			copy(chunk, samples[off:end])
			seq++
			f := domain.Frame{Samples: chunk, Seq: seq, CapturedAt: time.Now()}
			select {
			case out <- f:
			case <-stop:
				return
			case <-ctx.Done():
				return
			}
			if c.Realtime {
				select {
				case <-time.After(time.Duration(frameMs) * time.Millisecond):
				case <-stop:
					return
				case <-ctx.Done():
					return
				}
			}
		}
		// Audio esgotado: espera a ordem de parada, como um microfone real que
		// continuaria entregando silencio ate o Stop.
		select {
		case <-stop:
		case <-ctx.Done():
		}
	}()
	return out, nil
}

// Stop implementa ports.AudioCapture. Idempotente.
func (c *Capture) Stop() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stop != nil {
		close(c.stop)
		c.stop = nil
	}
	return nil
}

// Err implementa ports.AudioCapture.
func (c *Capture) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Close implementa ports.AudioCapture.
func (c *Capture) Close() error { return c.Stop() }

// Devices implementa ports.DeviceEnumerator.
func (c *Capture) Devices(context.Context) ([]domain.Device, error) {
	return []domain.Device{{ID: "fake-0", Name: "Microfone falso", IsDefault: true, Channels: 1}}, nil
}
