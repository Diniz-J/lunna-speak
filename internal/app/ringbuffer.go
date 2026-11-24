package app

import (
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
)

// segmentBuffer acumula o audio de uma fala com teto de memoria.
//
// Politica de backpressure: ao estourar o limite, o INICIO e descartado
// (janela deslizante). O usuario que fala 10 minutos com o limite em 2 perde o
// comeco, nao o fim — e e avisado por Truncated. A alternativa (parar de
// gravar no limite) perderia justamente o que ele acabou de dizer.
//
// Nao e seguro para uso concorrente: pertence a goroutine de gravacao.
type segmentBuffer struct {
	samples   []float32
	max       int
	truncated bool
	format    domain.Format
}

func newSegmentBuffer(format domain.Format, maxSamples int) *segmentBuffer {
	if maxSamples <= 0 {
		maxSamples = format.SampleRate * 120
	}
	return &segmentBuffer{
		// Reserva 2 s para evitar realocacao no caso comum (ditado curto).
		samples: make([]float32, 0, min(maxSamples, format.SampleRate*2)),
		max:     maxSamples,
		format:  format,
	}
}

// append adiciona um frame, aplicando ganho. Devolve true se houve descarte.
func (b *segmentBuffer) append(frame []float32, gain float32) bool {
	if gain != 1 && gain > 0 {
		// Copia com ganho: o frame pertence ao consumidor, mas alterar in-place
		// esconderia o ganho de quem reaproveitasse o slice.
		scaled := make([]float32, len(frame))
		for i, s := range frame {
			v := s * gain
			if v > 1 {
				v = 1
			} else if v < -1 {
				v = -1
			}
			scaled[i] = v
		}
		frame = scaled
	}
	b.samples = append(b.samples, frame...)
	if len(b.samples) <= b.max {
		return false
	}
	excess := len(b.samples) - b.max
	b.samples = b.samples[excess:]
	b.truncated = true
	return true
}

// segment fecha o buffer e devolve o audio acumulado. O slice e entregue ao
// chamador; o buffer nao deve ser reutilizado depois.
func (b *segmentBuffer) segment(startedAt time.Time) domain.Segment {
	return domain.Segment{
		Samples:   b.samples,
		Format:    b.format,
		StartedAt: startedAt,
		Truncated: b.truncated,
	}
}
