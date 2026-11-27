// Package uibridge e o contrato de dados entre o backend Go e o frontend
// (HTML/JS dentro do Wails). Nada aqui conhece Wails: sao apenas os nomes dos
// eventos e os payloads serializaveis em JSON.
//
// Direcao backend -> UI: eventos (nomes em EventXxx, payloads abaixo).
// Direcao UI -> backend: chamadas de metodo nos bindings do Wails, descritas
// pela interface API no fim deste arquivo.
//
// Versionamento: ProtocolVersion sobe quando um payload muda de forma
// incompativel. O frontend checa no boot e exibe erro claro em vez de quebrar
// silenciosamente.
package uibridge

// ProtocolVersion e checada pelo frontend no handshake.
const ProtocolVersion = 1

// Nomes dos eventos. Convencao: "<dominio>.<fato no passado>".
const (
	// EventStateChanged e emitido a cada transicao da maquina de estados.
	// Classe: confiavel (nunca descartado).
	EventStateChanged = "state.changed"

	// EventAudioLevels e o quadro de visualizacao, ~30 fps.
	// Classe: descartavel (o mais antigo e jogado fora sob pressao).
	EventAudioLevels = "audio.levels"

	// EventTranscriptPartial e um resultado provisorio. Hoje nao e emitido
	// (whisper-server nao faz streaming no modo usado); o contrato existe para
	// que a UI ja saiba desenhar texto provisorio quando a transcricao em
	// janelas deslizantes entrar.
	EventTranscriptPartial = "transcript.partial"

	// EventTranscriptFinal carrega o texto definitivo do ciclo.
	EventTranscriptFinal = "transcript.final"

	// EventSessionError informa falha do ciclo, com texto pronto para exibir.
	EventSessionError = "session.error"

	// EventEngineStatus informa saude do processo whisper-server.
	EventEngineStatus = "engine.status"

	// EventModelProgress acompanha download/verificacao de modelo.
	EventModelProgress = "model.progress"

	// EventConfigChanged avisa que a configuracao foi salva (por qualquer
	// janela) e a UI deve recarregar.
	EventConfigChanged = "config.changed"

	// EventMetrics entrega a instrumentacao do ultimo ciclo.
	EventMetrics = "metrics.cycle"
)

// StateChanged acompanha EventStateChanged.
type StateChanged struct {
	// From e To usam os valores de domain.State ("idle", "recording", ...).
	From string `json:"from"`
	To   string `json:"to"`
	// CycleID identifica o ciclo de ditado; a UI usa para descartar eventos
	// atrasados de um ciclo anterior.
	CycleID string `json:"cycleId"`
	// Mode e "prose" ou "prompt".
	Mode string `json:"mode"`
	// Prompt e o texto a exibir no lugar da frase do estado: a pergunta em
	// "awaiting" e, no modo alternado, como parar em "recording".
	Prompt string `json:"prompt,omitempty"`
}

// AudioLevels acompanha EventAudioLevels.
//
// Orcamento: 24 bandas + 3 escalares ~ 120 bytes por quadro, 30 fps ~ 3,6 KB/s
// atravessando a ponte JS. Medido e aceitavel; se virar gargalo, o plano B
// documentado e empacotar as bandas como string base64 de uint8.
type AudioLevels struct {
	RMS      float32   `json:"rms"`   // 0..1
	Peak     float32   `json:"peak"`  // 0..1
	Bands    []float32 `json:"bands"` // len == domain.BandCount, 0..1
	Clipping bool      `json:"clipping"`
	// Elapsed e o tempo de gravacao em milissegundos, para o cronometro do pop-up.
	Elapsed int64 `json:"elapsedMs"`
}

// Transcript acompanha EventTranscriptPartial e EventTranscriptFinal.
type Transcript struct {
	Text     string `json:"text"`
	Partial  bool   `json:"partial"`
	Language string `json:"language"`
	CycleID  string `json:"cycleId"`
	// HistoryID e 0 quando a persistencia falhou ou esta desligada.
	HistoryID int64 `json:"historyId"`
}

// SessionError acompanha EventSessionError.
type SessionError struct {
	// Code e estavel e serve para a UI escolher icone/acao
	// ("engine_unavailable", "device_unavailable", "clipboard_locked",
	// "no_focus_target", "elevated_target", "model_missing", "audio_too_short").
	Code string `json:"code"`
	// Message e texto curto em pt-BR, pronto para exibir.
	Message string `json:"message"`
	// Detail e opcional e vai para o painel de diagnostico, nao para o pop-up.
	Detail  string `json:"detail,omitempty"`
	CycleID string `json:"cycleId"`
	// Recoverable indica se "tentar de novo" faz sentido.
	Recoverable bool `json:"recoverable"`
}

// EngineStatus acompanha EventEngineStatus.
type EngineStatus struct {
	Running   bool   `json:"running"`
	ModelID   string `json:"modelId"`
	Endpoint  string `json:"endpoint"`
	Restarts  int    `json:"restarts"`
	LastError string `json:"lastError,omitempty"`
}

// ModelProgress acompanha EventModelProgress.
type ModelProgress struct {
	ModelID    string `json:"modelId"`
	BytesDone  int64  `json:"bytesDone"`
	BytesTotal int64  `json:"bytesTotal"`
	Verifying  bool   `json:"verifying"`
	Done       bool   `json:"done"`
	Error      string `json:"error,omitempty"`
}

// CycleMetrics acompanha EventMetrics.
type CycleMetrics struct {
	CycleID          string  `json:"cycleId"`
	AudioMillis      int64   `json:"audioMs"`
	TranscribeMillis int64   `json:"transcribeMs"`
	InjectMillis     int64   `json:"injectMs"`
	EndToEndMillis   int64   `json:"endToEndMs"`
	RealTimeFactor   float64 `json:"rtf"`
	ModelID          string  `json:"modelId"`
	DroppedFrames    uint64  `json:"droppedFrames"`
}

// API e o conjunto de metodos que o backend expoe ao frontend via bindings do
// Wails. Declarar como interface aqui mantem o contrato visivel e testavel sem
// o Wails carregado; o struct que a implementa vive em internal/app.
//
// Contrato: todo metodo e nao bloqueante do ponto de vista da UI (retorna em
// milissegundos). Operacoes longas (download de modelo, troca de modelo)
// retornam imediatamente e reportam progresso por evento.
type API interface {
	// Handshake devolve ProtocolVersion e a versao do app.
	Handshake() Handshake

	// --- sessao ---
	// StartDictation inicia um ciclo sem o atalho (botao da UI, acessibilidade).
	StartDictation() error
	// StopDictation encerra a gravacao e dispara a transcricao.
	StopDictation() error
	// CancelDictation aborta o ciclo corrente.
	CancelDictation() error
	// SetMode alterna "prose"/"prompt".
	SetMode(mode string) error

	// --- configuracao ---
	GetConfig() (map[string]any, error)
	// SetConfig aplica um patch parcial, valida tudo e persiste atomicamente.
	// Campos que exigem reinicio do motor sao aplicados em background.
	SetConfig(patch map[string]any) error
	ListDevices() ([]DeviceDTO, error)
	// TestHotkey tenta registrar um combo temporariamente e devolve conflito.
	// `ativo` indica que o combo ja e um atalho do proprio app.
	TestHotkey(combo string) (ativo bool, err error)
	// PauseHotkeys solta os atalhos globais para a janela capturar uma
	// combinacao. Voltam com ResumeHotkeys ou sozinhos apos um limite.
	PauseHotkeys() error
	ResumeHotkeys() error

	// --- modelos ---
	ListModels() ([]ModelDTO, error)
	DownloadModel(id string) error
	SelectModel(id string) error
	RemoveModel(id string) error

	// --- historico e dicionario ---
	ListHistory(search string, limit, offset int) ([]HistoryDTO, error)
	DeleteHistory(id int64) error
	// PasteAgain recola uma entrada do historico na janela em foco.
	PasteAgain(id int64) error
	ListTerms() ([]TermDTO, error)
	UpsertTerm(t TermDTO) (TermDTO, error)
	DeleteTerm(id int64) error

	// --- diagnostico ---
	// Diagnostics alimenta a aba de suporte: versoes, caminhos, saude do motor,
	// permissao de microfone, ultimos erros.
	Diagnostics() (map[string]any, error)
}

// Handshake e a resposta de Handshake.
type Handshake struct {
	ProtocolVersion int    `json:"protocolVersion"`
	AppVersion      string `json:"appVersion"`
	Commit          string `json:"commit"`
}

// DeviceDTO espelha domain.Device.
type DeviceDTO struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	IsDefault bool   `json:"isDefault"`
}

// ModelDTO espelha domain.ModelState.
type ModelDTO struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Status      string `json:"status"`
	SizeBytes   int64  `json:"sizeBytes"`
	Active      bool   `json:"active"`
}

// HistoryDTO espelha domain.HistoryEntry.
type HistoryDTO struct {
	ID        int64  `json:"id"`
	CreatedAt string `json:"createdAt"` // RFC3339
	Text      string `json:"text"`
	ModelID   string `json:"modelId"`
	Mode      string `json:"mode"`
	AudioMs   int64  `json:"audioMs"`
	LatencyMs int64  `json:"latencyMs"`
	AppName   string `json:"appName"`
	Injected  bool   `json:"injected"`
}

// TermDTO espelha domain.Term.
type TermDTO struct {
	ID       int64    `json:"id"`
	Term     string   `json:"term"`
	Variants []string `json:"variants"`
	Weight   int      `json:"weight"`
	Enabled  bool     `json:"enabled"`
}
