package domain

import "time"

// Format descreve o PCM que circula no pipeline. O projeto normaliza tudo para
// float32 mono em 16 kHz (requisito do whisper.cpp); a conversao e
// responsabilidade do adaptador de captura, nunca das camadas de cima.
type Format struct {
	SampleRate int // Hz. Canonico: 16000.
	Channels   int // Canonico: 1 (mono).
}

// CanonicalFormat e o unico formato aceito por Transcriber.
func CanonicalFormat() Format { return Format{SampleRate: 16000, Channels: 1} }

// FrameSamples devolve quantas amostras cabem em d neste formato.
func (f Format) FrameSamples(d time.Duration) int {
	return int(float64(f.SampleRate)*d.Seconds()) * max(f.Channels, 1)
}

// Duration converte uma contagem de amostras em tempo de audio.
func (f Format) Duration(samples int) time.Duration {
	if f.SampleRate <= 0 {
		return 0
	}
	ch := max(f.Channels, 1)
	return time.Duration(float64(samples/ch) / float64(f.SampleRate) * float64(time.Second))
}

// Frame e um bloco curto de PCM (tipicamente 20 ms) vindo do microfone.
//
// Contrato: Samples pertence ao consumidor a partir do envio no canal; o
// adaptador de captura NAO reaproveita o slice. Seq e monotonico por sessao de
// captura e permite detectar descarte (gap) sem comparar relogio.
type Frame struct {
	Samples    []float32
	Seq        uint64
	CapturedAt time.Time
}

// Segment e o audio completo de uma fala, pronto para transcricao.
type Segment struct {
	Samples   []float32
	Format    Format
	StartedAt time.Time
	// Truncated indica que o limite MaxSegmentSeconds foi atingido e o inicio
	// da fala foi descartado pelo ring buffer.
	Truncated bool
}

// Duration devolve a duracao do audio contido no segmento.
func (s Segment) Duration() time.Duration { return s.Format.Duration(len(s.Samples)) }

// Device e um microfone disponivel no sistema.
type Device struct {
	ID        string // identificador estavel do sistema (WASAPI endpoint ID)
	Name      string // nome exibido ao usuario
	IsDefault bool
	Channels  int
}

// Levels e o quadro de visualizacao enviado a UI a ~30 fps.
//
// Contrato: RMS e Peak em 0..1 (ja normalizados); Bands tem tamanho fixo
// BandCount, em escala logaritmica, tambem 0..1. Este tipo e descartavel: se a
// UI nao consumir em tempo, o quadro e perdido de proposito (ver EventSink).
type Levels struct {
	RMS      float32
	Peak     float32
	Bands    []float32
	Clipping bool
	At       time.Time
}

// BandCount e o numero de bandas da onda de frequencia mostrada no pop-up.
const BandCount = 24
