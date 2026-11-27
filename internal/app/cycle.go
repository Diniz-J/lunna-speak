package app

import (
	"context"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
	"github.com/Diniz-J/lunna-speak/internal/uibridge"
)

// runCycle executa transcricao -> pos-processamento -> colagem -> persistencia.
//
// Roda em goroutine propria e NAO toca o estado: devolve tudo por canal para
// que Run aplique as transicoes. Qualquer erro aqui vira TriggerFailed la.
//
// Orcamento de tempo (ver docs/BENCHMARK.md): o relogio de EndToEnd comeca no
// instante em que o usuario solta o atalho, nao quando a transcricao comeca —
// e essa a latencia que ele sente.
func (o *Orchestrator) runCycle(ctx context.Context, rec recResult) {
	cfg := o.deps.Config()
	der := cfg.Derive()
	startedAt := o.deps.Clock.Now()

	m := domain.Metrics{
		AudioDuration:      rec.segment.Duration(),
		DroppedLevelFrames: rec.dropped,
	}

	// 1. Dicionario no initial_prompt. Falha aqui nao aborta o ciclo: ditar sem
	// o vocabulario e melhor que nao ditar.
	var initialPrompt string
	if cfg.Post.DictionaryInPrompt && o.deps.Dictionary != nil {
		pctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		p, err := o.deps.Dictionary.PromptFor(pctx, cfg.Whisper.InitialPromptBudget)
		cancel()
		if err != nil {
			o.deps.Log.Warn("dicionario indisponivel; seguindo sem initial_prompt", slog.Any("erro", err))
		} else {
			initialPrompt = p
		}
	}

	// 2. Transcricao.
	tctx, cancelT := context.WithTimeout(ctx, der.RequestTimeout)
	tStart := o.deps.Clock.Now()
	res, err := o.deps.Transcriber.Transcribe(tctx, ports.TranscribeRequest{
		Segment:       rec.segment,
		Language:      cfg.Model.Language,
		InitialPrompt: initialPrompt,
		Temperature:   cfg.Whisper.Temperature,
		AudioContext:  cfg.Whisper.AudioContext,
	})
	cancelT()
	m.TranscribeTime = o.deps.Clock.Since(tStart)
	m.ModelID = res.ModelID
	if err != nil {
		o.cycleDone <- cycleResult{metrics: m, err: domain.Wrap("app.cycle", "a transcricao falhou", err)}
		return
	}

	tr := res.Transcript
	tr.Mode = o.mode()

	// 3. Alvo do foco, lido ANTES do pos-processamento porque o modo prompt
	// depende do app de destino.
	target, ferr := o.deps.Injector.FocusInfo(ctx)
	if ferr != nil {
		o.deps.Log.Warn("sem informacao de foco", slog.Any("erro", ferr))
	}
	if promptModeFor(cfg.Output.PromptModeApps, target.Executable) {
		tr.Mode = domain.ModePrompt
	}

	// 4. Pos-processamento em cadeia. Contrato: erro nunca descarta o texto.
	raw := tr.Text
	ppStart := o.deps.Clock.Now()
	for _, pp := range o.deps.Post {
		out, perr := pp.Process(ctx, tr, target)
		if perr != nil {
			o.deps.Log.Warn("pos-processador falhou; mantendo texto anterior",
				slog.String("processador", pp.Name()), slog.Any("erro", perr))
			continue
		}
		tr = out
	}
	m.PostProcessTime = o.deps.Clock.Since(ppStart)

	if cfg.Output.TrailingSpace && tr.Text != "" && !strings.HasSuffix(tr.Text, " ") {
		tr.Text += " "
	}
	if strings.TrimSpace(tr.Text) == "" {
		o.cycleDone <- cycleResult{metrics: m, err: domain.Wrap("app.cycle",
			"nada foi reconhecido no audio", domain.ErrAudioTooShort)}
		return
	}

	o.deps.Events.Publish(uibridge.EventTranscriptFinal, uibridge.Transcript{
		Text: tr.Text, Partial: false, Language: tr.Language, CycleID: o.cycleIDString(),
	})

	// 5. Colagem. O estado vai para "injecting" em Run, nao aqui; a UI ja sabe
	// pelo evento acima que o texto existe.
	iStart := o.deps.Clock.Now()
	ierr := o.deps.Injector.Inject(ctx, tr.Text, ports.InjectOptions{
		Method:           ports.InjectMethod(cfg.Output.Method),
		RestoreClipboard: cfg.Output.RestoreClipboard,
		RestoreDelay:     der.RestoreDelay,
		TypeInterval:     der.TypeInterval,
	})
	m.InjectTime = o.deps.Clock.Since(iStart)
	m.EndToEnd = o.deps.Clock.Since(startedAt)

	// 6. Persistencia. Falha aqui NAO invalida o ditado: o texto ja foi colado.
	var historyID int64
	if cfg.History.Enabled && o.deps.History != nil {
		entry := domain.HistoryEntry{
			CreatedAt:     startedAt,
			Text:          tr.Text,
			Language:      tr.Language,
			Mode:          tr.Mode,
			ModelID:       res.ModelID,
			AudioMillis:   m.AudioDuration.Milliseconds(),
			LatencyMillis: m.EndToEnd.Milliseconds(),
			AppName:       target.Executable,
			Injected:      ierr == nil,
		}
		if cfg.History.StoreRawText {
			entry.TextRaw = raw
		}
		hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		saved, herr := o.deps.History.Append(hctx, entry)
		cancel()
		if herr != nil {
			o.deps.Log.Warn("historico nao gravado", slog.Any("erro", herr))
		} else {
			historyID = saved.ID
		}
	}

	o.deps.Events.Publish(uibridge.EventMetrics, uibridge.CycleMetrics{
		CycleID: o.cycleIDString(), AudioMillis: m.AudioDuration.Milliseconds(),
		TranscribeMillis: m.TranscribeTime.Milliseconds(),
		InjectMillis:     m.InjectTime.Milliseconds(),
		EndToEndMillis:   m.EndToEnd.Milliseconds(),
		RealTimeFactor:   m.RealTimeFactor(), ModelID: res.ModelID,
		DroppedFrames: m.DroppedLevelFrames,
	})

	if ierr != nil {
		o.cycleDone <- cycleResult{transcript: tr, metrics: m, historyID: historyID,
			err: domain.Wrap("app.cycle", "o texto foi transcrito mas nao foi colado", ierr)}
		return
	}

	// O que foi dito so aparece em debug; em info, apenas o tamanho.
	o.deps.Log.Debug("texto do ditado", slog.String("texto", trimForLog(tr.Text)))
	o.deps.Log.Info("ditado concluido",
		slog.Int("caracteres", utf8.RuneCountInString(tr.Text)),
		slog.Int64("audio_ms", m.AudioDuration.Milliseconds()),
		slog.Int64("recortado_ms", rec.recortado.Milliseconds()),
		slog.Int64("e2e_ms", m.EndToEnd.Milliseconds()),
		slog.Float64("rtf", m.RealTimeFactor()))

	o.cycleDone <- cycleResult{transcript: tr, metrics: m, historyID: historyID}
}

// onCycleFinished aplica o resultado do ciclo a maquina de estados.
func (o *Orchestrator) onCycleFinished(r cycleResult) {
	o.cancelCur = nil

	if r.err != nil {
		o.publishError(r.err)
		o.transition(domain.TriggerFailed)
		return
	}
	// transcribing -> injecting -> idle. As duas transicoes acontecem juntas
	// porque a colagem ja terminou quando o resultado chega aqui; o evento
	// intermediario existe para a UI poder piscar o icone de "colando".
	o.transition(domain.TriggerTranscribed)
	o.transition(domain.TriggerInjected)
}

// cancelCycle aborta o que estiver em andamento.
func (o *Orchestrator) cancelCycle() {
	switch o.State() {
	case domain.StateRecording:
		o.stopRecording()
		o.transition(domain.TriggerCanceled)
	case domain.StateAwaiting:
		o.pendente = nil
		o.transition(domain.TriggerCanceled)
	case domain.StateTranscribing, domain.StateInjecting:
		if o.cancelCur != nil {
			o.cancelCur()
			o.cancelCur = nil
		}
		o.transition(domain.TriggerCanceled)
	case domain.StateError:
		o.transition(domain.TriggerReset)
	}
}

// promptModeFor decide se o executavel em foco pede modo prompt.
func promptModeFor(apps []string, exe string) bool {
	if exe == "" {
		return false
	}
	for _, a := range apps {
		if strings.EqualFold(a, exe) {
			return true
		}
	}
	return false
}
