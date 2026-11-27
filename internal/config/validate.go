package config

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/Diniz-J/lunna-speak/internal/domain"
)

// Problem e um problema de validacao em um campo especifico.
type Problem struct {
	Field  string
	Reason string
}

func (p Problem) String() string { return p.Field + ": " + p.Reason }

// ValidationError agrega todos os problemas de uma vez. Reportar um erro por
// chamada obrigaria o usuario a salvar varias vezes para descobrir todos.
type ValidationError struct{ Problems []Problem }

func (e *ValidationError) Error() string {
	parts := make([]string, 0, len(e.Problems))
	for _, p := range e.Problems {
		parts = append(parts, p.String())
	}
	return "configuracao invalida: " + strings.Join(parts, "; ")
}

func (e *ValidationError) Unwrap() error { return domain.ErrInvalidConfig }

var (
	validMethods = []string{"paste", "type"}
	validModes   = []string{"prose", "prompt"}
	// Sem "vulkan": o whisper.cpp nao publica pacote Vulkan para Windows em
	// release nenhuma (conferido no release.yml do proprio whisper.cpp, que
	// empacota cpu, blas e cublas e nada mais), e a aceleracao vem do PACOTE,
	// nao de uma flag. Aceitar o valor seria oferecer uma escolha que nao da
	// para cumprir.
	validGPU       = []string{"auto", "off", "cuda"}
	validThemes    = []string{"system", "light", "dark"}
	validLevels    = []string{"debug", "info", "warn", "error"}
	validPositions = []string{"bottom-center", "top-center", "near-cursor"}
	validModifiers = []string{"ctrl", "alt", "shift", "win"}
)

// Validate verifica invariantes e devolve *ValidationError (que embrulha
// domain.ErrInvalidConfig) quando algo esta fora. Nao altera c.
func (c Config) Validate() error {
	var ps []Problem
	add := func(field, reason string) { ps = append(ps, Problem{field, reason}) }

	if c.Version <= 0 || c.Version > Version {
		add("version", fmt.Sprintf("esperado 1..%d, got %d", Version, c.Version))
	}

	// Atalhos
	if err := ValidateCombo(c.Hotkeys.Dictate); err != nil {
		add("hotkeys.dictate", err.Error())
	}
	for field, combo := range map[string]string{
		"hotkeys.cancel":           c.Hotkeys.Cancel,
		"hotkeys.togglePromptMode": c.Hotkeys.TogglePromptMode,
	} {
		if combo == "" {
			continue // vazio desabilita
		}
		if err := ValidateCombo(combo); err != nil {
			add(field, err.Error())
		}
	}
	switch c.Hotkeys.Mode {
	case HotkeyHold:
	case HotkeyToggle:
		// E a unica resposta para "descartar" quando a gravacao chega ao limite.
		if c.Hotkeys.Cancel == "" {
			add("hotkeys.cancel", "obrigatorio no modo alternado")
		}
	default:
		add("hotkeys.mode", "esperado hold ou toggle")
	}
	if c.Hotkeys.ReleasePollMillis < 5 || c.Hotkeys.ReleasePollMillis > 100 {
		add("hotkeys.releasePollMs", "esperado 5..100")
	}
	if c.Hotkeys.MinHoldMillis < 0 || c.Hotkeys.MinHoldMillis > 5000 {
		add("hotkeys.minHoldMs", "esperado 0..5000")
	}

	// Audio: o formato canonico e imposto, nao configuravel.
	canon := domain.CanonicalFormat()
	if c.Audio.SampleRate != canon.SampleRate {
		add("audio.sampleRate", fmt.Sprintf("o whisper.cpp exige %d Hz", canon.SampleRate))
	}
	if c.Audio.Channels != canon.Channels {
		add("audio.channels", "o pipeline exige mono (1)")
	}
	if c.Audio.FrameMillis < 10 || c.Audio.FrameMillis > 100 {
		add("audio.frameMs", "esperado 10..100")
	}
	if c.Audio.MaxSegmentSeconds < 5 || c.Audio.MaxSegmentSeconds > 600 {
		add("audio.maxSegmentSeconds", "esperado 5..600")
	}
	if c.Audio.MinSegmentMillis < 0 || c.Audio.MinSegmentMillis > 5000 {
		add("audio.minSegmentMs", "esperado 0..5000")
	}
	if c.Audio.Gain <= 0 || c.Audio.Gain > 10 {
		add("audio.gain", "esperado (0, 10]")
	}
	if c.Audio.VAD.ThresholdDB > 0 || c.Audio.VAD.ThresholdDB < -120 {
		add("audio.vad.thresholdDb", "esperado -120..0")
	}

	// Modelo
	if c.Model.Active == "" {
		add("model.active", "obrigatorio")
	}
	if len(c.Model.Language) != 2 && c.Model.Language != "" {
		add("model.language", "esperado ISO-639-1 de 2 letras, ex.: pt")
	}

	// Whisper
	if !isLoopback(c.Whisper.Host) {
		add("whisper.host", "o motor so pode escutar em loopback (127.0.0.1 / localhost / ::1)")
	}
	if c.Whisper.Port < 0 || c.Whisper.Port > 65535 {
		add("whisper.port", "esperado 0..65535 (0 = automatico)")
	}
	if c.Whisper.Threads < 0 || c.Whisper.Threads > 256 {
		add("whisper.threads", "esperado 0..256 (0 = automatico)")
	}
	if !slices.Contains(validGPU, c.Whisper.GPU) {
		add("whisper.gpu", "esperado um de "+strings.Join(validGPU, ", "))
	}
	if c.Whisper.Temperature < 0 || c.Whisper.Temperature > 1 {
		add("whisper.temperature", "esperado 0..1")
	}
	for i, a := range c.Whisper.ExtraArgs {
		if strings.TrimSpace(a) == "" {
			add(fmt.Sprintf("whisper.extraArgs[%d]", i), "argumento vazio: provavelmente erro de digitacao na config")
		}
	}
	if c.Whisper.BeamSize < 0 || c.Whisper.BeamSize > 16 {
		add("whisper.beamSize", "esperado 0..16 (0 = greedy)")
	}
	// O teto e o n_audio_ctx do modelo: o whisper.cpp recusa valor maior e
	// registra ERROR (whisper.cpp, whisper_full_with_state). Nao ha piso alem
	// de zero -- so o limite de cima e validado la, e um valor pequeno demais
	// corta a cauda do audio em silencio, que e exatamente por que o padrao e
	// calculado e nao fixo.
	if c.Whisper.AudioContext < 0 || c.Whisper.AudioContext > 1500 {
		add("whisper.audioContext", "esperado 0..1500 (0 = calculado pela duracao, 1500 = contexto cheio)")
	}
	if c.Whisper.StartupTimeoutMillis < 1000 {
		add("whisper.startupTimeoutMs", "esperado >= 1000")
	}
	if c.Whisper.RequestTimeoutMillis < 1000 {
		add("whisper.requestTimeoutMs", "esperado >= 1000")
	}
	if c.Whisper.MaxRestarts < 0 || c.Whisper.MaxRestarts > 20 {
		add("whisper.maxRestarts", "esperado 0..20")
	}
	if c.Whisper.InitialPromptBudget < 0 || c.Whisper.InitialPromptBudget > 2000 {
		add("whisper.initialPromptBudget", "esperado 0..2000")
	}

	// Saida
	if !slices.Contains(validMethods, c.Output.Method) {
		add("output.method", "esperado um de "+strings.Join(validMethods, ", "))
	}
	if !slices.Contains(validModes, c.Output.Mode) {
		add("output.mode", "esperado um de "+strings.Join(validModes, ", "))
	}
	if c.Output.RestoreClipboard && c.Output.RestoreDelayMillis < 50 {
		add("output.restoreDelayMs", "esperado >= 50 quando restoreClipboard esta ligado")
	}
	if c.Output.TypeIntervalMillis < 0 || c.Output.TypeIntervalMillis > 100 {
		add("output.typeIntervalMs", "esperado 0..100")
	}

	// Pos-processamento
	if c.Post.NoSpeechThreshold < 0 || c.Post.NoSpeechThreshold > 1 {
		add("postprocess.noSpeechThreshold", "esperado 0..1")
	}
	if c.Post.LLM.Enabled {
		u, err := url.Parse(c.Post.LLM.Endpoint)
		switch {
		case err != nil || u.Host == "":
			add("postprocess.llm.endpoint", "URL invalida")
		case !isLoopback(u.Hostname()):
			// Garantia de "100% local": o pos-processamento por LLM nao pode
			// apontar para a internet.
			add("postprocess.llm.endpoint", "somente loopback (127.0.0.1 / localhost / ::1)")
		}
		if c.Post.LLM.TimeoutMillis < 100 || c.Post.LLM.TimeoutMillis > 30000 {
			add("postprocess.llm.timeoutMs", "esperado 100..30000")
		}
	}

	// Historico
	if c.History.RetentionDays < 0 {
		add("history.retentionDays", "esperado >= 0 (0 = sem expurgo)")
	}

	// UI
	if !slices.Contains(validThemes, c.UI.Theme) {
		add("ui.theme", "esperado um de "+strings.Join(validThemes, ", "))
	}
	if !slices.Contains(validPositions, c.UI.Overlay.Position) {
		add("ui.overlay.position", "esperado um de "+strings.Join(validPositions, ", "))
	}
	if c.UI.Overlay.Opacity < 0.2 || c.UI.Overlay.Opacity > 1 {
		add("ui.overlay.opacity", "esperado 0.2..1")
	}
	if c.UI.Overlay.FPS < 10 || c.UI.Overlay.FPS > 120 {
		add("ui.overlay.fps", "esperado 10..120")
	}

	// Log
	if !slices.Contains(validLevels, c.Log.Level) {
		add("log.level", "esperado um de "+strings.Join(validLevels, ", "))
	}
	if c.Log.MaxSizeMB < 1 || c.Log.MaxSizeMB > 1024 {
		add("log.maxSizeMb", "esperado 1..1024")
	}

	if len(ps) > 0 {
		return &ValidationError{Problems: ps}
	}
	return nil
}

func isLoopback(host string) bool {
	switch strings.ToLower(host) {
	case "127.0.0.1", "localhost", "::1", "[::1]":
		return true
	}
	return false
}

// ValidateCombo checa a sintaxe de um atalho ("ctrl+alt+space").
//
// Regras: pelo menos um modificador (o Windows exige, e um atalho global sem
// modificador roubaria a tecla de todos os apps) e exatamente uma tecla final.
// O mapeamento combo -> virtual-key code fica no adaptador Win32; aqui so a
// forma e validada, para que a validacao rode em qualquer plataforma.
func ValidateCombo(combo string) error {
	if combo == "" {
		return fmt.Errorf("vazio")
	}
	parts := strings.Split(strings.ToLower(strings.TrimSpace(combo)), "+")
	if len(parts) < 2 {
		return fmt.Errorf("precisa de ao menos um modificador e uma tecla, ex.: ctrl+alt+space")
	}
	seen := map[string]bool{}
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			return fmt.Errorf("parte vazia em %q", combo)
		}
		if seen[p] {
			return fmt.Errorf("parte repetida: %q", p)
		}
		seen[p] = true
		isMod := slices.Contains(validModifiers, p)
		last := i == len(parts)-1
		if last && isMod {
			return fmt.Errorf("a ultima parte deve ser uma tecla, nao o modificador %q", p)
		}
		if !last && !isMod {
			return fmt.Errorf("%q nao e modificador; modificadores validos: %s", p, strings.Join(validModifiers, ", "))
		}
	}
	return nil
}
