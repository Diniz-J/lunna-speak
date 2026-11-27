package config

// Default devolve a configuracao de fabrica. Os valores foram escolhidos para
// que o app funcione sem o usuario abrir as configuracoes uma unica vez.
func Default() Config {
	return Config{
		Version: Version,
		Hotkeys: Hotkeys{
			Mode: HotkeyHold,
			// Ctrl+Alt+Space nao colide com atalhos comuns de IDE/terminal e
			// nao e capturado pelo shell do Windows (ao contrario de Win+H).
			Dictate:           "ctrl+alt+space",
			Cancel:            "ctrl+alt+escape",
			TogglePromptMode:  "",
			ReleasePollMillis: 15,
			MinHoldMillis:     250,
		},
		Audio: Audio{
			SampleRate:        16000,
			Channels:          1,
			FrameMillis:       20,
			MaxSegmentSeconds: 120,
			MinSegmentMillis:  300,
			Gain:              1.0,
			VAD: VAD{
				Enabled:        false, // um recorte mal calibrado custa a primeira silaba
				ThresholdDB:    -45,
				TrimSilence:    true,
				HangoverMillis: 300,
			},
		},
		Model: Model{
			Active:        "ggml-small",
			AllowDownload: true,
			Language:      "pt",
		},
		Whisper: Whisper{
			Host:                 "127.0.0.1",
			Port:                 0, // porta efemera escolhida no boot
			Threads:              0, // deixa o motor decidir: min(4, NumCPU)
			AudioContext:         0, // calculado pela duracao do audio
			GPU:                  "auto",
			Temperature:          0,
			BeamSize:             0, // greedy: menor latencia
			StartupTimeoutMillis: 20000,
			RequestTimeoutMillis: 120000,
			MaxRestarts:          3,
			InitialPromptBudget:  700,
		},
		Output: Output{
			Method:             "paste",
			RestoreClipboard:   true,
			RestoreDelayMillis: 150,
			TypeIntervalMillis: 2,
			Mode:               "prose",
			PromptModeApps: []string{
				"WindowsTerminal.exe", "wt.exe", "powershell.exe", "pwsh.exe",
				"cmd.exe", "code.exe", "alacritty.exe", "ubuntu.exe",
			},
			TrailingSpace: true,
		},
		Post: Post{
			DictionaryEnabled:  true,
			DictionaryInPrompt: true,
			DropHallucinations: true,
			NoSpeechThreshold:  0.6,
			LLM: LLM{
				Enabled:       false, // previsto, nao implementado
				Endpoint:      "http://127.0.0.1:11434/v1/chat/completions",
				Model:         "qwen2.5:3b-instruct",
				TimeoutMillis: 1500,
				MaxChars:      2000,
			},
		},
		History: History{
			Enabled:       true,
			RetentionDays: 90,
			StoreRawText:  true,
			StoreAudio:    false,
		},
		UI: UI{
			StartMinimized: false,
			Theme:          "system",
			Overlay: Overlay{
				Position:        "bottom-center",
				Opacity:         0.95,
				ShowWaveform:    true,
				ShowText:        true,
				HideDelayMillis: 900,
				FPS:             30,
			},
		},
		Log: Log{
			Level:     "info",
			MaxSizeMB: 10,
			JSON:      false,
		},
	}
}
