package app

import (
	"context"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/config"
	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
	"github.com/Diniz-J/lunna-speak/internal/uibridge"
)

// Service implementa uibridge.API: e o unico objeto exposto aos bindings do
// Wails. Mantem a UI a um passo de distancia do orquestrador e dos
// repositorios, para que a camada Wails nao conheca domain nem ports.
//
// Contrato: todo metodo retorna em milissegundos. Operacoes longas (download e
// troca de modelo) sobem goroutine e reportam por evento.
type Service struct {
	orq     *Orchestrator
	store   *config.Store
	models  ports.ModelManager
	engine  ports.EngineSupervisor
	devices ports.DeviceEnumerator
	history ports.HistoryRepository
	dict    ports.DictionaryRepository
	inject  ports.TextInjector
	events  ports.EventSink

	version string
	commit  string
	// dataDir e dbPath entram no diagnostico.
	dataDir string
	dbPath  string
}

var _ uibridge.API = (*Service)(nil)

// ServiceDeps sao as dependencias do Service.
type ServiceDeps struct {
	Orchestrator *Orchestrator
	Store        *config.Store
	Models       ports.ModelManager
	Engine       ports.EngineSupervisor
	Devices      ports.DeviceEnumerator
	History      ports.HistoryRepository
	Dictionary   ports.DictionaryRepository
	Injector     ports.TextInjector
	Events       ports.EventSink
	Version      string
	Commit       string
	DataDir      string
	DatabasePath string
}

// NewService monta o servico.
func NewService(d ServiceDeps) *Service {
	return &Service{
		orq: d.Orchestrator, store: d.Store, models: d.Models, engine: d.Engine,
		devices: d.Devices, history: d.History, dict: d.Dictionary, inject: d.Injector,
		events: d.Events, version: d.Version, commit: d.Commit,
		dataDir: d.DataDir, dbPath: d.DatabasePath,
	}
}

// Handshake implementa uibridge.API.
func (s *Service) Handshake() uibridge.Handshake {
	return uibridge.Handshake{
		ProtocolVersion: uibridge.ProtocolVersion,
		AppVersion:      s.version,
		Commit:          s.commit,
	}
}

// StartDictation implementa uibridge.API.
func (s *Service) StartDictation() error { s.orq.Press(); return nil }

// StopDictation implementa uibridge.API.
func (s *Service) StopDictation() error { s.orq.Release(); return nil }

// CancelDictation implementa uibridge.API.
func (s *Service) CancelDictation() error { s.orq.Cancel(); return nil }

// SetMode implementa uibridge.API.
func (s *Service) SetMode(mode string) error {
	switch domain.Mode(mode) {
	case domain.ModeProse, domain.ModePrompt:
		s.orq.SetMode(domain.Mode(mode))
		return nil
	default:
		return domain.Wrap("Service.SetMode", "modo invalido: "+mode, domain.ErrInvalidConfig)
	}
}

// GetConfig implementa uibridge.API.
//
// TODO(impl): serializar config.Config em map[string]any (json.Marshal +
// Unmarshal) para que o frontend receba exatamente o esquema documentado.
func (s *Service) GetConfig() (map[string]any, error) {
	return nil, domain.Wrap("Service.GetConfig", "nao implementado", domain.ErrNotImplemented)
}

// SetConfig implementa uibridge.API.
//
// TODO(impl): aplicar o patch sobre a config atual, validar, salvar e decidir
// o que exige reinicio: troca de modelo, GPU, threads e binario do whisper
// reiniciam o motor em background; atalhos sao re-registrados; o resto vale no
// proximo ciclo. Emitir uibridge.EventConfigChanged ao final.
func (s *Service) SetConfig(patch map[string]any) error {
	return domain.Wrap("Service.SetConfig", "nao implementado", domain.ErrNotImplemented)
}

// ListDevices implementa uibridge.API.
func (s *Service) ListDevices() ([]uibridge.DeviceDTO, error) {
	if s.devices == nil {
		return nil, domain.Wrap("Service.ListDevices", "enumeracao de dispositivos indisponivel",
			domain.ErrNotImplemented)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ds, err := s.devices.Devices(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]uibridge.DeviceDTO, 0, len(ds))
	for _, d := range ds {
		out = append(out, uibridge.DeviceDTO{ID: d.ID, Name: d.Name, IsDefault: d.IsDefault})
	}
	return out, nil
}

// TestHotkey implementa uibridge.API.
//
// TODO(impl): registrar o combo temporariamente no listener e desfazer, para
// que a UI mostre "ja em uso por outro programa" antes de salvar.
func (s *Service) TestHotkey(combo string) error {
	if err := config.ValidateCombo(combo); err != nil {
		return domain.Wrap("Service.TestHotkey", err.Error(), domain.ErrInvalidConfig)
	}
	return domain.Wrap("Service.TestHotkey", "teste de conflito nao implementado", domain.ErrNotImplemented)
}

// ListModels implementa uibridge.API.
func (s *Service) ListModels() ([]uibridge.ModelDTO, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	states, err := s.models.States(ctx)
	if err != nil {
		return nil, err
	}
	active := s.store.Current().Model.Active
	out := make([]uibridge.ModelDTO, 0, len(states))
	for _, st := range states {
		out = append(out, uibridge.ModelDTO{
			ID: string(st.Info.ID), DisplayName: st.Info.DisplayName,
			Status: string(st.Status), SizeBytes: st.Info.SizeBytes,
			Active: string(st.Info.ID) == active,
		})
	}
	return out, nil
}

// DownloadModel implementa uibridge.API: retorna imediatamente e reporta por
// uibridge.EventModelProgress.
func (s *Service) DownloadModel(id string) error {
	go func() {
		ctx := context.Background()
		_, err := s.models.Ensure(ctx, domain.ModelID(id), func(p domain.DownloadProgress) {
			s.events.Publish(uibridge.EventModelProgress, uibridge.ModelProgress{
				ModelID: string(p.ID), BytesDone: p.BytesDone,
				BytesTotal: p.BytesTotal, Verifying: p.Verifying,
			})
		})
		ev := uibridge.ModelProgress{ModelID: id, Done: err == nil}
		if err != nil {
			ev.Error = domain.Hint(err)
			if ev.Error == "" {
				ev.Error = err.Error()
			}
		}
		s.events.Publish(uibridge.EventModelProgress, ev)
	}()
	return nil
}

// SelectModel implementa uibridge.API.
//
// TODO(impl): garantir o modelo (Ensure), salvar na config e pedir
// engine.SwitchModel em background, publicando EventEngineStatus.
func (s *Service) SelectModel(id string) error {
	return domain.Wrap("Service.SelectModel", "nao implementado", domain.ErrNotImplemented)
}

// RemoveModel implementa uibridge.API.
func (s *Service) RemoveModel(id string) error {
	if s.store.Current().Model.Active == id {
		return domain.Wrap("Service.RemoveModel",
			"nao e possivel remover o modelo em uso", domain.ErrInvalidConfig)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return s.models.Remove(ctx, domain.ModelID(id))
}

// ListHistory implementa uibridge.API.
func (s *Service) ListHistory(search string, limit, offset int) ([]uibridge.HistoryDTO, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	entries, err := s.history.List(ctx, ports.HistoryQuery{Search: search, Limit: limit, Offset: offset})
	if err != nil {
		return nil, err
	}
	out := make([]uibridge.HistoryDTO, 0, len(entries))
	for _, e := range entries {
		out = append(out, uibridge.HistoryDTO{
			ID: e.ID, CreatedAt: e.CreatedAt.Format(time.RFC3339), Text: e.Text,
			ModelID: e.ModelID, Mode: string(e.Mode), AudioMs: e.AudioMillis,
			LatencyMs: e.LatencyMillis, AppName: e.AppName, Injected: e.Injected,
		})
	}
	return out, nil
}

// DeleteHistory implementa uibridge.API.
func (s *Service) DeleteHistory(id int64) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.history.Delete(ctx, id)
}

// PasteAgain implementa uibridge.API.
//
// Nota de UX: ao clicar em "colar de novo" a janela do lunna-speak esta em
// foco, nao a de destino. A implementacao precisa minimizar/ocultar a janela
// principal e dar um atraso curto antes do SendInput, senao o texto vai para a
// propria UI. Isso esta registrado em docs/RISCOS.md.
func (s *Service) PasteAgain(id int64) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	e, err := s.history.Get(ctx, id)
	if err != nil {
		return err
	}
	cfg := s.store.Current()
	der := cfg.Derive()
	return s.inject.Inject(ctx, e.Text, ports.InjectOptions{
		Method:           ports.InjectMethod(cfg.Output.Method),
		RestoreClipboard: cfg.Output.RestoreClipboard,
		RestoreDelay:     der.RestoreDelay,
		TypeInterval:     der.TypeInterval,
	})
}

// ListTerms implementa uibridge.API.
func (s *Service) ListTerms() ([]uibridge.TermDTO, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	terms, err := s.dict.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]uibridge.TermDTO, 0, len(terms))
	for _, t := range terms {
		out = append(out, uibridge.TermDTO{
			ID: t.ID, Term: t.Term, Variants: t.Variants, Weight: t.Weight, Enabled: t.Enabled,
		})
	}
	return out, nil
}

// UpsertTerm implementa uibridge.API.
func (s *Service) UpsertTerm(t uibridge.TermDTO) (uibridge.TermDTO, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	saved, err := s.dict.Upsert(ctx, domain.Term{
		ID: t.ID, Term: t.Term, Variants: t.Variants, Weight: t.Weight, Enabled: t.Enabled,
	})
	if err != nil {
		return uibridge.TermDTO{}, err
	}
	return uibridge.TermDTO{
		ID: saved.ID, Term: saved.Term, Variants: saved.Variants,
		Weight: saved.Weight, Enabled: saved.Enabled,
	}, nil
}

// DeleteTerm implementa uibridge.API.
func (s *Service) DeleteTerm(id int64) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.dict.Delete(ctx, id)
}

// Diagnostics implementa uibridge.API: alimenta a aba de suporte.
func (s *Service) Diagnostics() (map[string]any, error) {
	cfg := s.store.Current()
	out := map[string]any{
		"appVersion":      s.version,
		"commit":          s.commit,
		"state":           string(s.orq.State()),
		"dataDir":         s.dataDir,
		"databasePath":    s.dbPath,
		"configPath":      s.store.Path(),
		"modelActive":     cfg.Model.Active,
		"hotkey":          cfg.Hotkeys.Dictate,
		"outputMethod":    cfg.Output.Method,
		"droppedUIEvents": s.events.Dropped(),
	}
	if s.engine != nil {
		st := s.engine.Status()
		out["engine"] = map[string]any{
			"running": st.Running, "pid": st.PID, "endpoint": st.Endpoint,
			"modelId": st.ModelID, "restarts": st.Restarts, "lastError": st.LastError,
		}
	}
	return out, nil
}
