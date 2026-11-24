package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/config"
	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/dsp"
	"github.com/Diniz-J/lunna-speak/internal/ports"
	"github.com/Diniz-J/lunna-speak/internal/uibridge"
)

// startRecording abre o microfone e sobe a goroutine de gravacao.
// Chamada apenas pela goroutine de Run.
func (o *Orchestrator) startRecording(ctx context.Context, at time.Time) {
	if o.State().Busy() {
		// Push-to-talk repetido durante um ciclo em andamento: ignorar e o
		// comportamento correto. Enfileirar geraria ditados fora de ordem.
		o.deps.Log.Debug("press ignorado: ciclo em andamento", slog.String("estado", string(o.State())))
		return
	}
	if !o.transition(domain.TriggerPressed) {
		return
	}

	cfg := o.deps.Config()
	der := cfg.Derive()
	o.cycleID.Add(1)
	o.recStart = at

	frames, err := o.deps.Capture.Start(ctx, captureConfigFrom(cfg))
	if err != nil {
		o.publishError(domain.Wrap("app.startRecording", "nao foi possivel abrir o microfone", err))
		o.transition(domain.TriggerFailed)
		return
	}

	stop := make(chan struct{})
	done := make(chan recResult, 1)
	o.recStop, o.recDone = stop, done

	maxSamples := cfg.Audio.SampleRate * cfg.Audio.MaxSegmentSeconds
	go o.recordLoop(frames, stop, done, maxSamples, cfg.Audio.Gain, der.LevelInterval, at)
}

// recordLoop consome frames, acumula o segmento e publica niveis a ~FPS.
//
// Por que agregar em um ticker em vez de publicar por frame: a captura entrega
// 50 frames/s (20 ms) e a UI so precisa de 30; publicar tudo gastaria banda da
// ponte JS sem ganho visual. O ticker tambem desacopla a taxa da UI do tamanho
// do frame de audio.
func (o *Orchestrator) recordLoop(
	frames <-chan domain.Frame,
	stop <-chan struct{},
	done chan<- recResult,
	maxSamples int,
	gain float32,
	levelInterval time.Duration,
	startedAt time.Time,
) {
	format := domain.CanonicalFormat()
	buf := newSegmentBuffer(format, maxSamples)
	analyzer := dsp.NewAnalyzer(format.SampleRate, 512, domain.BandCount)

	// window guarda as amostras mais recentes para a FFT, independente do
	// tamanho do frame que chegou.
	window := make([]float32, 0, 512)
	var peak, rms float32
	var clipping bool
	var dropped uint64
	var lastSeq uint64
	var gotFrame bool

	ticker := time.NewTicker(levelInterval)
	defer ticker.Stop()

	emit := func() {
		bands := analyzer.Bands(window)
		out := make([]float32, len(bands)) // copia: o analyzer reaproveita o slice
		copy(out, bands)
		o.deps.Events.Publish(uibridge.EventAudioLevels, uibridge.AudioLevels{
			RMS: rms, Peak: peak, Bands: out, Clipping: clipping,
			Elapsed: time.Since(startedAt).Milliseconds(),
		})
		peak, clipping = 0, false
	}

	for {
		select {
		case f, ok := <-frames:
			if !ok {
				// O adaptador fechou o canal: fim da captura (Stop, ctx ou falha).
				emit()
				done <- recResult{segment: buf.segment(startedAt), dropped: dropped, err: o.deps.Capture.Err()}
				return
			}
			if gotFrame && f.Seq > lastSeq+1 {
				dropped += f.Seq - lastSeq - 1
			}
			lastSeq, gotFrame = f.Seq, true

			buf.append(f.Samples, gain)

			if r := dsp.RMS(f.Samples); r > rms || rms == 0 {
				rms = r
			}
			if p := dsp.Peak(f.Samples); p > peak {
				peak = p
			}
			if dsp.Clipping(f.Samples) {
				clipping = true
			}
			window = appendWindow(window, f.Samples, 512)

		case <-ticker.C:
			emit()
			rms = 0

		case <-stop:
			// Para a captura e deixa o canal drenar; o caso "!ok" acima fecha.
			if err := o.deps.Capture.Stop(); err != nil {
				o.deps.Log.Warn("falha ao parar a captura", slog.Any("erro", err))
			}
			// Dreno limitado: se o adaptador nao fechar o canal, nao travamos
			// a goroutine para sempre.
			timeout := time.NewTimer(2 * time.Second)
			defer timeout.Stop()
			for {
				select {
				case f, ok := <-frames:
					if !ok {
						done <- recResult{segment: buf.segment(startedAt), dropped: dropped}
						return
					}
					buf.append(f.Samples, gain)
				case <-timeout.C:
					o.deps.Log.Warn("captura nao fechou o canal; encerrando por timeout")
					done <- recResult{segment: buf.segment(startedAt), dropped: dropped}
					return
				}
			}
		}
	}
}

// appendWindow mantem as ultimas n amostras em w, reaproveitando o buffer.
func appendWindow(w, in []float32, n int) []float32 {
	w = append(w, in...)
	if len(w) > n {
		copy(w, w[len(w)-n:])
		w = w[:n]
	}
	return w
}

// stopRecording sinaliza o fim da gravacao. Idempotente.
func (o *Orchestrator) stopRecording() {
	if o.recStop == nil {
		return
	}
	close(o.recStop)
	o.recStop = nil
}

// onRecordingFinished recebe o segmento e decide se vale transcrever.
func (o *Orchestrator) onRecordingFinished(ctx context.Context, r recResult) {
	o.recDone, o.recStop = nil, nil

	if o.State() == domain.StateRecording {
		o.transition(domain.TriggerReleased)
	}

	cfg := o.deps.Config()
	der := cfg.Derive()

	if r.err != nil {
		o.publishError(domain.Wrap("app.record", "a captura de audio falhou", r.err))
		o.transition(domain.TriggerFailed)
		return
	}
	if o.State() != domain.StateTranscribing {
		// Cancelado durante a gravacao: o audio e descartado.
		return
	}
	if d := r.segment.Duration(); d < der.MinSegment {
		o.publishError(domain.Wrap("app.record",
			"fala curta demais ("+d.Truncate(time.Millisecond).String()+")", domain.ErrAudioTooShort))
		o.transition(domain.TriggerCanceled)
		return
	}

	cctx, cancel := context.WithCancel(ctx)
	o.cancelCur = cancel
	go o.runCycle(cctx, r)
}

func captureConfigFrom(cfg config.Config) ports.CaptureConfig {
	return ports.CaptureConfig{
		DeviceID:    cfg.Audio.DeviceID,
		Format:      domain.CanonicalFormat(),
		FrameMillis: cfg.Audio.FrameMillis,
	}
}
