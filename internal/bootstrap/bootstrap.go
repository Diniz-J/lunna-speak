// Package bootstrap monta o grafo de dependencias do app.
//
// E o unico lugar que conhece TODOS os adaptadores concretos ao mesmo tempo.
// Nenhuma camada de dominio, servico ou adaptador importa este pacote: as
// dependencias continuam apontando para dentro, e a montagem fica na borda.
package bootstrap

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"time"

	audiofake "github.com/Diniz-J/lunna-speak/internal/adapters/audio/fake"
	"github.com/Diniz-J/lunna-speak/internal/adapters/audio/wasapi"
	hotkeywin "github.com/Diniz-J/lunna-speak/internal/adapters/hotkey/win32"
	injectwin "github.com/Diniz-J/lunna-speak/internal/adapters/inject/win32"
	"github.com/Diniz-J/lunna-speak/internal/adapters/models"
	dictproc "github.com/Diniz-J/lunna-speak/internal/adapters/postproc/dictionary"
	"github.com/Diniz-J/lunna-speak/internal/adapters/postproc/hallucination"
	llmproc "github.com/Diniz-J/lunna-speak/internal/adapters/postproc/llm"
	sqliterepo "github.com/Diniz-J/lunna-speak/internal/adapters/storage/sqlite"
	"github.com/Diniz-J/lunna-speak/internal/adapters/vad/energy"
	"github.com/Diniz-J/lunna-speak/internal/adapters/whisper"
	"github.com/Diniz-J/lunna-speak/internal/app"
	"github.com/Diniz-J/lunna-speak/internal/config"
	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/events"
	"github.com/Diniz-J/lunna-speak/internal/observability"
	"github.com/Diniz-J/lunna-speak/internal/platform/sqlitedriver"
	"github.com/Diniz-J/lunna-speak/internal/ports"
	"github.com/Diniz-J/lunna-speak/internal/uibridge"
)

// Options parametriza a montagem.
type Options struct {
	Version string
	Commit  string
	// DataDirOverride ignora a resolucao padrao (usado em testes manuais).
	DataDirOverride string
	// UseFakeAudio troca a captura real pelo fake. O subcomando de benchmark
	// usa isso para alimentar WAVs em vez do microfone.
	UseFakeAudio bool
	// StartEngine false sobe o app sem o whisper-server (diagnostico).
	StartEngine bool
}

// App e o conjunto montado, com o que precisa ser fechado no fim.
type App struct {
	Config       config.Config
	Store        *config.Store
	Logger       *slog.Logger
	Bus          *events.Bus
	Orchestrator *app.Orchestrator
	Service      *app.Service
	Hotkeys      ports.HotkeyListener
	Engine       ports.EngineSupervisor
	Latency      *observability.LatencyRecorder
	// Retention aplica history.retentionDays. Roda como goroutine de longa
	// duracao, como o orquestrador e o listener de atalhos.
	Retention *app.Retention

	// DataDir e a raiz dos dados do app (config, banco, modelos, logs).
	// Exposto porque a camada de UI precisa dele para colocar o cache do
	// WebView2 junto do resto, em vez de deixa-lo solto em %LOCALAPPDATA%.
	DataDir string

	db      *sql.DB
	closers []io.Closer
}

// Build monta tudo e devolve o App pronto para rodar.
//
// Ordem deliberada: configuracao -> log -> banco -> modelos -> motor ->
// adaptadores de SO -> servicos. Cada etapa falha com erro explicito e o que
// ja foi aberto e fechado por Close.
func Build(ctx context.Context, o Options) (*App, error) {
	dataDir, err := config.DataDir(o.DataDirOverride)
	if err != nil {
		return nil, err
	}
	store := config.NewStore(dataDir)
	loaded, err := store.Load()
	if err != nil {
		// Configuracao invalida nao impede o app de subir: os padroes valem e
		// a UI mostra o problema. Travar o boot deixaria o usuario sem UI para
		// consertar a configuracao.
		loaded.Config = config.Default()
	}
	cfg := loaded.Config

	logFile := cfg.Log.File
	if logFile == "" {
		logFile = dataDir + "/logs/lunna-speak.log"
	}
	logger, logCloser, err := observability.NewLogger(observability.LogOptions{
		Level: cfg.Log.Level, File: logFile, JSON: cfg.Log.JSON, MaxSizeMB: cfg.Log.MaxSizeMB,
	})
	if err != nil {
		return nil, domain.Wrap("bootstrap.Build", "nao foi possivel iniciar o log", err)
	}

	a := &App{Config: cfg, Store: store, Logger: logger, Bus: events.New(events.DefaultCapacity),
		Latency: observability.NewLatencyRecorder(200)}
	if logCloser != nil {
		a.closers = append(a.closers, logCloser)
	}

	dbPath := config.DatabasePath(cfg, dataDir)
	db, err := sqlitedriver.Open(ctx, dbPath)
	if err != nil {
		_ = a.Close()
		return nil, err
	}
	a.db = db

	history := sqliterepo.NewHistoryRepo(db)
	dict := sqliterepo.NewDictionaryRepo(db)
	modelMgr := models.NewManager(config.ModelsDir(cfg, dataDir), cfg.Model.AllowDownload)

	// NAO DERRUBA A MONTAGEM. Nao localizar o motor e o app subindo com o
	// ditado indisponivel -- o usuario ainda abre as configuracoes, ve o
	// historico e baixa modelos --, e o supervisor ja traduz caminho vazio em
	// ErrEngineUnavailable. Mas o motivo tem de ficar registrado, senao o
	// sintoma vira "o ditado nao funciona" sem rastro.
	enginePath, err := config.EnginePath(cfg)
	if err != nil {
		logger.Error("nao foi possivel resolver o caminho do whisper-server", "erro", err)
	}

	// O cliente HTTP e criado antes do supervisor porque o supervisor usa o
	// Health dele para esperar o processo ficar pronto.
	client := whisper.NewClient(whisper.Options{
		ModelID: cfg.Model.Active,
		Timeout: cfg.Derive().RequestTimeout,
	})
	engine := whisper.NewSupervisor(whisper.SupervisorOptions{
		BinaryPath:       enginePath,
		ModelPath:        modelMgr.Path(domain.ModelID(cfg.Model.Active)),
		ModelID:          domain.ModelID(cfg.Model.Active),
		ResolveModelPath: modelMgr.Path,
		Host:             cfg.Whisper.Host,
		Port:             cfg.Whisper.Port,
		Threads:          cfg.Whisper.Threads,
		BeamSize:         cfg.Whisper.BeamSize,
		ExtraArgs:        cfg.Whisper.ExtraArgs,
		GPU:              cfg.Whisper.GPU,
		Language:         cfg.Model.Language,
		StartupTimeout:   cfg.Derive().StartupTimeout,
		MaxRestarts:      cfg.Whisper.MaxRestarts,
		Health: func(ctx context.Context, endpoint string) error {
			c := whisper.NewClient(whisper.Options{Endpoint: endpoint, Timeout: 2 * time.Second})
			return c.Health(ctx)
		},
		// Liga o motor ao cliente. Sem isto o cliente ficaria sem endpoint (e
		// nunca transcreveria) e, depois de um reinicio ou troca de modelo,
		// falaria com a porta do processo morto: cada (re)inicio com port 0
		// escolhe uma porta nova.
		OnReady: func(st ports.EngineStatus) {
			client.SetEndpoint(st.Endpoint)
			client.SetModelID(st.ModelID)
			a.Bus.Publish(uibridge.EventEngineStatus, uibridge.EngineStatus{
				Running: st.Running, ModelID: st.ModelID,
				Endpoint: st.Endpoint, Restarts: st.Restarts, LastError: st.LastError,
			})
		},
	})
	a.Engine = engine

	var capture ports.AudioCapture
	var devices ports.DeviceEnumerator
	if o.UseFakeAudio {
		fc := audiofake.NewWithTone(220, 2*time.Second, 0.3)
		capture, devices = fc, fc
	} else {
		wc := wasapi.New()
		capture, devices = wc, wc
	}

	injector := injectwin.New()
	hotkeys := hotkeywin.New(cfg.Hotkeys.ReleasePollMillis)
	a.Hotkeys = hotkeys

	post := []ports.TextPostProcessor{}
	// O filtro de alucinacao vem PRIMEIRO na cadeia: nao faz sentido aplicar
	// o dicionario, ou gastar uma ida ao LLM local, sobre uma frase que vai
	// ser descartada por ser invencao do motor.
	if cfg.Post.DropHallucinations {
		post = append(post, hallucination.New(cfg.Post.NoSpeechThreshold))
	}
	// caches: quem guarda o dicionario em memoria precisa saber quando a UI
	// salva um termo, senao a correcao so passa a valer depois do TTL.
	var caches []app.CacheDeDicionario
	if cfg.Post.DictionaryEnabled {
		dp := dictproc.New(dict, 30*time.Second)
		post = append(post, dp)
		caches = append(caches, dp)
	}
	if cfg.Post.LLM.Enabled {
		post = append(post, llmproc.New(llmproc.Options{
			Endpoint: cfg.Post.LLM.Endpoint, Model: cfg.Post.LLM.Model,
			Timeout: cfg.Derive().LLMTimeout, MaxChars: cfg.Post.LLM.MaxChars,
		}))
	}

	var vad ports.VoiceActivityDetector
	if cfg.Audio.VAD.Enabled {
		frames := max(cfg.Audio.VAD.HangoverMillis/max(cfg.Audio.FrameMillis, 1), 1)
		vad = energy.New(cfg.Audio.VAD.ThresholdDB, frames)
	}

	orq, err := app.New(app.Deps{
		Config:      store.Current,
		Capture:     capture,
		Transcriber: client,
		Hotkeys:     hotkeys,
		Injector:    injector,
		History:     history,
		Dictionary:  dict,
		Post:        post,
		VAD:         vad,
		Events:      a.Bus,
		Clock:       ports.SystemClock{},
		Log:         logger,
	})
	if err != nil {
		_ = a.Close()
		return nil, err
	}
	a.Orchestrator = orq

	a.Service = app.NewService(app.ServiceDeps{
		Orchestrator: orq, Store: store, Models: modelMgr, Engine: engine,
		Devices: devices, History: history, Dictionary: dict, Injector: injector,
		Events: a.Bus, Hotkeys: hotkeys, Version: o.Version, Commit: o.Commit,
		DataDir: dataDir, DatabasePath: dbPath, CachesDeDicionario: caches,
	})
	a.DataDir = dataDir

	// Retencao do historico. O prazo aparece na tela de configuracoes e a
	// tela inicial o anuncia; sem alguem aplicando, as duas estariam mentindo.
	a.Retention = app.NewRetention(app.RetentionDeps{
		History: history,
		Config:  func() config.Config { return store.Current() },
		Log:     logger,
	})

	if o.StartEngine {
		if err := engine.Start(ctx); err != nil {
			// Deliberadamente nao fatal: o app sobe, a UI mostra engine.status
			// e o usuario conserta o caminho do binario ou baixa o modelo. Um
			// boot abortado aqui deixaria ele sem nenhuma forma de corrigir.
			logger.Error("motor de transcricao nao subiu",
				slog.String("motivo", domain.Hint(err)), slog.Any("erro", err))
			a.Bus.Publish(uibridge.EventEngineStatus, uibridge.EngineStatus{
				Running: false, ModelID: cfg.Model.Active, LastError: domain.Hint(err),
			})
		}
	}

	logger.Info("lunna-speak montado",
		slog.String("versao", o.Version),
		slog.String("dados", dataDir),
		// O caminho do motor fica no log porque ele e RESOLVIDO, nao
		// configurado: e a unica forma de quem le o log saber de onde o
		// binario veio -- do diretorio da instalacao, do diretorio corrente ou
		// da configuracao. Ver config.EnginePath.
		slog.String("motor", enginePath),
		slog.String("modelo", cfg.Model.Active),
		// "ausente", nao "criada": nada e gravado ao abrir o app.
		slog.Bool("config_ausente", loaded.UsedDefaults))
	return a, nil
}

// Close libera banco, log e demais recursos. Idempotente.
func (a *App) Close() error {
	if a.Hotkeys != nil {
		_ = a.Hotkeys.Close()
	}
	if a.Bus != nil {
		a.Bus.Close()
	}
	if a.db != nil {
		_ = a.db.Close()
		a.db = nil
	}
	for _, c := range a.closers {
		_ = c.Close()
	}
	a.closers = nil
	return nil
}

// RegisterHotkeys registra os atalhos configurados. Conflito nao e fatal: o
// app sobe e a UI avisa, para que o usuario escolha outra combinacao.
func (a *App) RegisterHotkeys(ctx context.Context) error {
	cfg := a.Store.Current()
	bindings := []ports.Binding{{Action: ports.ActionDictate, Combo: cfg.Hotkeys.Dictate}}
	if cfg.Hotkeys.Cancel != "" {
		bindings = append(bindings, ports.Binding{Action: ports.ActionCancel, Combo: cfg.Hotkeys.Cancel})
	}
	if cfg.Hotkeys.TogglePromptMode != "" {
		bindings = append(bindings, ports.Binding{
			Action: ports.ActionTogglePromptMode, Combo: cfg.Hotkeys.TogglePromptMode})
	}
	var firstErr error
	for _, b := range bindings {
		if err := a.Hotkeys.Register(ctx, b); err != nil {
			a.Logger.Error("atalho nao registrado",
				slog.String("acao", string(b.Action)), slog.String("combo", b.Combo), slog.Any("erro", err))
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}
