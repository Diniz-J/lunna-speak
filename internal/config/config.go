// Package config define o esquema de configuracao, seus padroes e sua
// validacao. O formato em disco e JSON (biblioteca padrao, zero dependencia) e
// toda chave pode ser sobrescrita por variavel de ambiente LUNNA_*.
//
// Precedencia (maior vence): variaveis de ambiente > arquivo > padroes.
package config

import "time"

// Version e a versao do esquema. Mudanca incompativel sobe este numero e exige
// uma migracao em migrate.go.
const Version = 1

// Config e a arvore completa de configuracao.
type Config struct {
	Version int `json:"version"`

	Hotkeys Hotkeys `json:"hotkeys"`
	Audio   Audio   `json:"audio"`
	Model   Model   `json:"model"`
	Whisper Whisper `json:"whisper"`
	Output  Output  `json:"output"`
	Post    Post    `json:"postprocess"`
	History History `json:"history"`
	UI      UI      `json:"ui"`
	Log     Log     `json:"log"`
	Paths   Paths   `json:"paths"`
}

// Modos do atalho de ditado (hotkeys.mode).
const (
	// HotkeyHold grava enquanto a tecla esta segurada (push-to-talk).
	HotkeyHold = "hold"
	// HotkeyToggle grava de um toque ate o outro.
	HotkeyToggle = "toggle"
)

// Hotkeys configura os atalhos globais.
type Hotkeys struct {
	// Mode e HotkeyHold ou HotkeyToggle. Ver ADR-020.
	Mode string `json:"mode"`
	// Dictate e o push-to-talk. Sintaxe: modificadores + tecla, separados por
	// "+", em minusculas. Modificadores validos: ctrl, alt, shift, win.
	Dictate string `json:"dictate"`
	// Cancel aborta o ciclo. Vazio desabilita.
	Cancel string `json:"cancel"`
	// TogglePromptMode alterna prose/prompt. Vazio desabilita.
	TogglePromptMode string `json:"togglePromptMode"`
	// ReleasePollMillis e o intervalo de GetAsyncKeyState para detectar o
	// "soltar" do push-to-talk (RegisterHotKey nao avisa). Menor = menos
	// latencia, mais CPU. 15 ms custa ~0,1% de um core.
	ReleasePollMillis int `json:"releasePollMs"`
	// MinHoldMillis descarta toques acidentais no atalho.
	MinHoldMillis int `json:"minHoldMs"`
}

// Audio configura a captura.
type Audio struct {
	// DeviceID vazio = dispositivo padrao do Windows.
	DeviceID string `json:"deviceId"`
	// SampleRate e Channels sao fixos no formato canonico do whisper; ficam
	// aqui apenas para diagnostico e nao devem ser alterados.
	SampleRate int `json:"sampleRate"`
	Channels   int `json:"channels"`
	// FrameMillis e o bloco de captura entregue ao pipeline.
	FrameMillis int `json:"frameMs"`
	// MaxSegmentSeconds limita a memoria do ring buffer. Ao estourar, o inicio
	// da fala e descartado e o segmento vem com Truncated = true.
	MaxSegmentSeconds int `json:"maxSegmentSeconds"`
	// MinSegmentMillis abaixo disso o ciclo e cancelado sem chamar o motor.
	MinSegmentMillis int `json:"minSegmentMs"`
	// Gain multiplica as amostras antes da transcricao. 1.0 = sem ganho.
	Gain float32 `json:"gain"`
	VAD  VAD     `json:"vad"`
}

// VAD configura o filtro de silencio (previsto, nao implementado).
type VAD struct {
	Enabled bool `json:"enabled"`
	// ThresholdDB e o nivel abaixo do qual o frame conta como silencio.
	ThresholdDB float64 `json:"thresholdDb"`
	// TrimSilence recorta silencio das pontas do segmento antes de transcrever.
	TrimSilence bool `json:"trimSilence"`
	// HangoverMillis mantem a deteccao de fala viva por este tempo apos a
	// energia cair, para nao cortar o fim das palavras.
	HangoverMillis int `json:"hangoverMs"`
}

// Model configura qual modelo usar e como obte-lo.
type Model struct {
	// Active e um domain.ModelID: "ggml-small" (padrao) ou
	// "ggml-large-v3-turbo".
	Active string `json:"active"`
	// Dir e onde os .bin ficam. Vazio = <DataDir>/models.
	Dir string `json:"dir"`
	// AllowDownload false faz Ensure falhar com ErrDownloadForbidden em vez de
	// tocar a rede (util em maquina corporativa).
	AllowDownload bool `json:"allowDownload"`
	// Language em ISO-639-1. "pt" fixa portugues e evita o custo e o erro da
	// deteccao automatica em audio curto.
	Language string `json:"language"`
}

// Whisper configura o processo filho e o cliente HTTP.
type Whisper struct {
	// BinaryPath e o caminho do whisper-server.exe. Vazio = o motor que veio
	// com a instalacao, resolvido por EnginePath; o comentario dela explica
	// por que o padrao e relativo ao executavel.
	BinaryPath string `json:"binaryPath"`
	// Host sempre 127.0.0.1: o servidor nao deve escutar em interface externa.
	Host string `json:"host"`
	// Port 0 = escolher porta livre no boot e passar ao processo filho.
	Port int `json:"port"`
	// Threads 0 DEIXA O MOTOR DECIDIR, que hoje significa min(4, NumCPU) --
	// o padrao do proprio whisper-server. Nao e NumCPU/2: este comentario
	// prometia isso e nada no codigo calculava, entao uma maquina de 12
	// threads rodava com 4. Ver ADR-014.
	//
	// Um valor > 0 vira --threads na linha de comando do processo filho.
	// Mexer aqui exige reiniciar o motor; nao e por requisicao.
	Threads int `json:"threads"`
	// AudioContext limita o tamanho do encoder, em posicoes de 20 ms.
	//
	// 0 = CALCULADO PELA DURACAO do audio, que e o padrao e a maior alavanca
	// de latencia do projeto: o encoder do whisper processa uma janela de 30 s
	// (1500 posicoes) independente do audio ter 3 s, e o custo e praticamente
	// linear nesse numero. Ver ADR-014.
	//
	// 1500 restaura o comportamento antigo (contexto cheio), e e a saida se a
	// qualidade com contexto curto decepcionar: o campo e `exp_n_audio_ctx` no
	// whisper.cpp, "exp" de experimental.
	AudioContext int `json:"audioContext"`
	// GPU: "auto" tenta a aceleracao disponivel no binario e cai para CPU;
	// "off" forca CPU (--no-gpu); "cuda" exige o pacote cublas.
	//
	// "auto" e "cuda" produzem HOJE a mesma linha de comando, porque quem
	// decide a aceleracao e o pacote baixado. O valor existe para a UI saber
	// qual pacote buscar, e nao para mudar as flags.
	GPU string `json:"gpu"`
	// Temperature 0 = deterministico.
	Temperature float32 `json:"temperature"`
	// BeamSize 0 usa greedy (mais rapido). 5 melhora um pouco o WER e custa ~2x.
	BeamSize int `json:"beamSize"`
	// StartupTimeoutMillis e quanto esperar o /health do processo filho.
	StartupTimeoutMillis int `json:"startupTimeoutMs"`
	// RequestTimeoutMillis e o teto de uma transcricao.
	RequestTimeoutMillis int `json:"requestTimeoutMs"`
	// MaxRestarts e o limite do watchdog antes de desistir e avisar o usuario.
	MaxRestarts int `json:"maxRestarts"`
	// InitialPromptBudget limita os caracteres do dicionario no initial_prompt
	// (o whisper.cpp corta em 224 tokens; ~700 caracteres e um teto seguro).
	InitialPromptBudget int `json:"initialPromptBudget"`
	// ExtraArgs sao argumentos extras passados ao whisper-server, depois dos
	// que o supervisor monta. Existe porque o conjunto de flags do binario
	// varia entre releases do whisper.cpp: e a saida para uma flag nova ou
	// renomeada sem precisar de um build novo do Lunna. Vazio por padrao.
	// Ver docs/RISCOS.md, R-11.
	ExtraArgs []string `json:"extraArgs"`
}

// Output configura a entrega do texto.
type Output struct {
	// Method: "paste" (clipboard + Ctrl+V, padrao) ou "type" (tecla por tecla).
	Method string `json:"method"`
	// RestoreClipboard devolve o conteudo anterior do clipboard.
	RestoreClipboard bool `json:"restoreClipboard"`
	// RestoreDelayMillis e a espera antes de restaurar; abaixo de ~100 ms apps
	// lentos colam o conteudo antigo.
	RestoreDelayMillis int `json:"restoreDelayMs"`
	// TypeIntervalMillis e a pausa entre teclas no metodo "type".
	TypeIntervalMillis int `json:"typeIntervalMs"`
	// Mode padrao: "prose" ou "prompt".
	Mode string `json:"mode"`
	// PromptModeApps liga o modo prompt automaticamente quando o executavel em
	// foco esta nesta lista (comparacao case-insensitive).
	PromptModeApps []string `json:"promptModeApps"`
	// TrailingSpace adiciona um espaco ao final, util para ditar em sequencia.
	TrailingSpace bool `json:"trailingSpace"`
}

// Post configura o pos-processamento do texto.
type Post struct {
	// DictionaryEnabled aplica as substituicoes do dicionario.
	DictionaryEnabled bool `json:"dictionaryEnabled"`
	// DictionaryInPrompt injeta os termos no initial_prompt do whisper.
	DictionaryInPrompt bool `json:"dictionaryInPrompt"`
	// DropHallucinations descarta frases com no_speech_prob alta (legendas
	// fantasma do whisper em silencio).
	DropHallucinations bool `json:"dropHallucinations"`
	// NoSpeechThreshold e o limiar usado por DropHallucinations.
	NoSpeechThreshold float32 `json:"noSpeechThreshold"`
	LLM               LLM     `json:"llm"`
}

// LLM configura a limpeza opcional por LLM local (previsto, nao implementado).
type LLM struct {
	Enabled bool `json:"enabled"`
	// Endpoint compativel com a API de chat da OpenAI, servido localmente
	// (llama.cpp --server, Ollama, LM Studio). Deve apontar para 127.0.0.1.
	Endpoint string `json:"endpoint"`
	Model    string `json:"model"`
	// TimeoutMillis curto: se o LLM nao responder, o texto original e usado.
	TimeoutMillis int `json:"timeoutMs"`
	// MaxChars evita mandar textos longos (custo e risco de alucinacao).
	MaxChars int `json:"maxChars"`
}

// History configura a persistencia.
type History struct {
	Enabled bool `json:"enabled"`
	// RetentionDays 0 = guardar para sempre.
	RetentionDays int `json:"retentionDays"`
	// StoreRawText guarda tambem a saida crua do whisper, para medir o ganho
	// do pos-processamento sem regravar audio.
	StoreRawText bool `json:"storeRawText"`
	// StoreAudio nunca deve ser ligado por padrao: audio e dado sensivel.
	StoreAudio bool `json:"storeAudio"`
}

// UI configura as duas janelas.
type UI struct {
	// StartMinimized sobe o app apenas na bandeja.
	StartMinimized bool `json:"startMinimized"`
	// Theme: "system", "light" ou "dark".
	Theme   string  `json:"theme"`
	Overlay Overlay `json:"overlay"`
}

// Overlay configura o pop-up flutuante do atalho.
type Overlay struct {
	// Position: "bottom-center" (padrao), "top-center", "near-cursor".
	Position string `json:"position"`
	// Opacity 0..1.
	Opacity float64 `json:"opacity"`
	// ShowWaveform liga a onda de frequencia.
	ShowWaveform bool `json:"showWaveform"`
	// ShowText mostra o texto transcrito no pop-up.
	ShowText bool `json:"showText"`
	// HideDelayMillis e quanto o pop-up continua visivel apos a colagem.
	HideDelayMillis int `json:"hideDelayMs"`
	// FPS alvo da animacao; tambem define a taxa de EventAudioLevels.
	FPS int `json:"fps"`
}

// Log configura a observabilidade.
type Log struct {
	// Level: "debug", "info", "warn", "error".
	Level string `json:"level"`
	// File vazio = <DataDir>/logs/lunna-speak.log.
	File string `json:"file"`
	// MaxSizeMB e o corte da rotacao simples.
	MaxSizeMB int `json:"maxSizeMb"`
	// JSON liga saida estruturada (slog.JSONHandler).
	JSON bool `json:"json"`
}

// Paths resolve diretorios. Vazio = padrao do Windows
// (%LOCALAPPDATA%\lunna-speak).
type Paths struct {
	DataDir     string `json:"dataDir"`
	DatabaseURL string `json:"databaseUrl"`
}

// Derived agrupa valores calculados a partir da Config, para que os servicos
// nao refacam conversoes a cada ciclo.
type Derived struct {
	FrameDuration  time.Duration
	MaxSegment     time.Duration
	MinSegment     time.Duration
	MinHold        time.Duration
	ReleasePoll    time.Duration
	RestoreDelay   time.Duration
	TypeInterval   time.Duration
	LevelInterval  time.Duration
	StartupTimeout time.Duration
	RequestTimeout time.Duration
	LLMTimeout     time.Duration
}

// Derive calcula os valores dependentes. Pressupoe Config ja validada.
func (c Config) Derive() Derived {
	fps := c.UI.Overlay.FPS
	if fps <= 0 {
		fps = 30
	}
	return Derived{
		FrameDuration:  time.Duration(c.Audio.FrameMillis) * time.Millisecond,
		MaxSegment:     time.Duration(c.Audio.MaxSegmentSeconds) * time.Second,
		MinSegment:     time.Duration(c.Audio.MinSegmentMillis) * time.Millisecond,
		MinHold:        time.Duration(c.Hotkeys.MinHoldMillis) * time.Millisecond,
		ReleasePoll:    time.Duration(c.Hotkeys.ReleasePollMillis) * time.Millisecond,
		RestoreDelay:   time.Duration(c.Output.RestoreDelayMillis) * time.Millisecond,
		TypeInterval:   time.Duration(c.Output.TypeIntervalMillis) * time.Millisecond,
		LevelInterval:  time.Second / time.Duration(fps),
		StartupTimeout: time.Duration(c.Whisper.StartupTimeoutMillis) * time.Millisecond,
		RequestTimeout: time.Duration(c.Whisper.RequestTimeoutMillis) * time.Millisecond,
		LLMTimeout:     time.Duration(c.Post.LLM.TimeoutMillis) * time.Millisecond,
	}
}
