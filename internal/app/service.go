package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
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
	// hotkeys serve ao TestHotkey e a troca de atalho no SetConfig. Nulo, o
	// teste responde ErrNotImplemented em vez de mentir que nao ha conflito, e
	// o atalho novo so vale na proxima abertura.
	hotkeys ports.HotkeyListener
	// muPausa protege pausa, o prazo da suspensao dos atalhos (nulo: ativos).
	muPausa       sync.Mutex
	pausa         *time.Timer
	numeroDaPausa uint64
	limiteDaPausa time.Duration

	// caches sao os pos-processadores que mantem copia do dicionario em
	// memoria. Ver invalidarCaches.
	caches []CacheDeDicionario

	version string
	commit  string
	// dataDir e dbPath entram no diagnostico.
	dataDir string
	dbPath  string
}

var _ uibridge.API = (*Service)(nil)

// CacheDeDicionario e um pos-processador que guarda o dicionario em memoria.
//
// POR QUE ISTO EXISTE. O processador de dicionario cacheia os termos por um
// TTL para nao consultar o banco a cada ditado -- o caminho quente. Sem
// invalidacao, um termo recem-cadastrado so passaria a valer depois do TTL, e
// o usuario veria a propria correcao ser ignorada no ditado seguinte: o jeito
// mais rapido de concluir que a funcao nao funciona.
//
// E uma interface de UM metodo, declarada aqui por quem CONSOME: o app nao
// precisa conhecer o pacote do pos-processador, e qualquer outro cache futuro
// entra na lista sem mexer nesta camada.
type CacheDeDicionario interface {
	Invalidate()
}

// invalidarCaches avisa os pos-processadores que o dicionario mudou.
//
// Chamada em TODA escrita no dicionario, inclusive na que falha parcialmente:
// invalidar a toa custa uma consulta, e nao invalidar custa correcoes
// silenciosamente ignoradas.
func (s *Service) invalidarCaches() {
	for _, c := range s.caches {
		if c != nil {
			c.Invalidate()
		}
	}
}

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
	Hotkeys      ports.HotkeyListener
	// HotkeyPauseLimit e quanto dura, no maximo, a suspensao dos atalhos.
	// Zero usa o padrao.
	HotkeyPauseLimit time.Duration
	// CachesDeDicionario recebem aviso a cada escrita no dicionario. Vazio e
	// valido: o pos-processamento por dicionario pode estar desligado.
	CachesDeDicionario []CacheDeDicionario
	Version            string
	Commit             string
	DataDir            string
	DatabasePath       string
}

// NewService monta o servico.
func NewService(d ServiceDeps) *Service {
	limite := d.HotkeyPauseLimit
	if limite <= 0 {
		limite = limitePadraoDaPausa
	}
	return &Service{
		orq: d.Orchestrator, store: d.Store, models: d.Models, engine: d.Engine,
		devices: d.Devices, history: d.History, dict: d.Dictionary, inject: d.Injector,
		events: d.Events, hotkeys: d.Hotkeys, version: d.Version, commit: d.Commit,
		dataDir: d.DataDir, dbPath: d.DatabasePath, caches: d.CachesDeDicionario,
		limiteDaPausa: limite,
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
// Serializa via JSON de proposito, em vez de montar o mapa campo por campo: as
// tags `json` de config.Config ja SAO o esquema que docs/CONFIG.md documenta.
// Montar a mao criaria uma segunda definicao do esquema, que sairia de sincronia
// no primeiro campo novo.
func (s *Service) GetConfig() (map[string]any, error) {
	b, err := json.Marshal(s.store.Current())
	if err != nil {
		return nil, domain.Wrap("Service.GetConfig", "nao foi possivel serializar a configuracao", err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, domain.Wrap("Service.GetConfig", "configuracao ilegivel", err)
	}
	return out, nil
}

// SetConfig implementa uibridge.API.
//
// Patch PARCIAL: a UI manda so o que mudou. A aplicacao e por mesclagem
// profunda sobre o JSON da config atual, e nao por json.Unmarshal direto no
// struct -- com Unmarshal, um objeto presente no patch zeraria os campos
// irmaos que ele nao menciona, e salvar a aba de audio apagaria a de atalhos.
//
// Valida ANTES de salvar: configuracao invalida nunca chega ao disco, e a UI
// recebe a lista de problemas em uma unica resposta.
func (s *Service) SetConfig(patch map[string]any) error {
	if len(patch) == 0 {
		return nil
	}

	atual := s.store.Current()
	base, err := json.Marshal(atual)
	if err != nil {
		return domain.Wrap("Service.SetConfig", "nao foi possivel ler a configuracao atual", err)
	}
	var mapa map[string]any
	if err := json.Unmarshal(base, &mapa); err != nil {
		return domain.Wrap("Service.SetConfig", "configuracao atual ilegivel", err)
	}
	mesclarProfundo(mapa, patch)

	fundido, err := json.Marshal(mapa)
	if err != nil {
		return domain.Wrap("Service.SetConfig", "patch invalido", err)
	}
	// DisallowUnknownFields: um campo com nome errado vindo da UI e erro de
	// programacao, e falhar aqui e melhor que aceitar silenciosamente uma
	// configuracao que nao faz nada.
	dec := json.NewDecoder(bytes.NewReader(fundido))
	dec.DisallowUnknownFields()
	var nova config.Config
	if err := dec.Decode(&nova); err != nil {
		return domain.Wrap("Service.SetConfig", "campo desconhecido ou de tipo errado: "+err.Error(),
			domain.ErrInvalidConfig)
	}
	if err := nova.Validate(); err != nil {
		return err
	}
	// Os atalhos sao aplicados ANTES de gravar: um combo ocupado nao pode ficar
	// salvo, senao a proxima abertura subiria sem atalho nenhum.
	trocar := s.hotkeys != nil && atual.Hotkeys != nova.Hotkeys
	if trocar {
		if err := s.trocarAtalhos(atual.Hotkeys, nova.Hotkeys); err != nil {
			if voltar := s.trocarAtalhos(nova.Hotkeys, atual.Hotkeys); voltar != nil {
				return domain.Wrap("Service.SetConfig",
					"o atalho novo falhou e o anterior nao pode ser reativado",
					errors.Join(err, voltar))
			}
			return err
		}
	}
	if err := s.store.Save(nova); err != nil {
		if trocar {
			if voltar := s.trocarAtalhos(nova.Hotkeys, atual.Hotkeys); voltar != nil {
				return errors.Join(err, voltar)
			}
		}
		return err
	}

	// O que exige reinicio do motor. Mudar a lista de modelos ou o binario sem
	// reiniciar deixaria a UI dizendo uma coisa e o processo servindo outra.
	if precisaReiniciarMotor(atual, nova) && s.engine != nil {
		go s.reiniciarMotor(nova)
	}

	s.events.Publish(uibridge.EventConfigChanged, map[string]any{"savedAt": time.Now().Format(time.RFC3339)})
	return nil
}

// HotkeyBindings traduz a config nos atalhos a registrar. Combo vazio fica de
// fora: significa acao desativada.
func HotkeyBindings(h config.Hotkeys) []ports.Binding {
	var out []ports.Binding
	for _, b := range []ports.Binding{
		{Action: ports.ActionDictate, Combo: h.Dictate},
		{Action: ports.ActionCancel, Combo: h.Cancel},
		{Action: ports.ActionTogglePromptMode, Combo: h.TogglePromptMode},
	} {
		if b.Combo != "" {
			out = append(out, b)
		}
	}
	return out
}

// trocarAtalhos leva o registro de `de` para `para`, mexendo so nas acoes cujo
// combo mudou.
func (s *Service) trocarAtalhos(de, para config.Hotkeys) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	antigos := map[ports.HotkeyAction]string{}
	for _, b := range HotkeyBindings(de) {
		antigos[b.Action] = b.Combo
	}
	novos := map[ports.HotkeyAction]string{}
	for _, b := range HotkeyBindings(para) {
		novos[b.Action] = b.Combo
	}
	acoes := []ports.HotkeyAction{
		ports.ActionDictate, ports.ActionCancel, ports.ActionTogglePromptMode,
	}

	// Primeiro solta todas as que mudam: sem isso, trocar dois atalhos entre si
	// esbarraria no proprio app.
	for _, a := range acoes {
		if antigos[a] == novos[a] {
			continue
		}
		if err := s.hotkeys.Unregister(ctx, a); err != nil {
			return err
		}
	}
	// Tenta todas mesmo apos uma falha: na volta ao estado anterior, um atalho
	// que ja estava ocupado nao pode impedir os outros.
	var falhas []error
	for _, a := range acoes {
		if antigos[a] == novos[a] || novos[a] == "" {
			continue
		}
		if err := s.hotkeys.Register(ctx, ports.Binding{Action: a, Combo: novos[a]}); err != nil {
			falhas = append(falhas, err)
		}
	}
	return errors.Join(falhas...)
}

// mesclarProfundo aplica patch sobre base, descendo em objetos.
//
// Uma lista no patch SUBSTITUI a lista correspondente, nao se soma a ela: para
// "extraArgs" ou a lista de variantes de um termo, somar seria impossivel de
// desfazer pela UI -- nao haveria como remover um item.
func mesclarProfundo(base, patch map[string]any) {
	for k, v := range patch {
		novoObj, vEhObj := v.(map[string]any)
		baseObj, bEhObj := base[k].(map[string]any)
		if vEhObj && bEhObj {
			mesclarProfundo(baseObj, novoObj)
			continue
		}
		base[k] = v
	}
}

// precisaReiniciarMotor compara o que o whisper-server le na linha de comando.
// Fora destes campos, a mudanca vale no proximo ciclo sem reiniciar nada.
func precisaReiniciarMotor(antes, depois config.Config) bool {
	return antes.Model.Active != depois.Model.Active ||
		antes.Model.Language != depois.Model.Language ||
		antes.Whisper.BinaryPath != depois.Whisper.BinaryPath ||
		antes.Whisper.GPU != depois.Whisper.GPU ||
		antes.Whisper.Threads != depois.Whisper.Threads ||
		antes.Whisper.BeamSize != depois.Whisper.BeamSize ||
		!slices.Equal(antes.Whisper.ExtraArgs, depois.Whisper.ExtraArgs)
}

// reiniciarMotor troca o modelo em background e publica o resultado.
//
// Em background porque SwitchModel reinicia um processo que carrega um modelo
// de centenas de megabytes: bloquear o SetConfig deixaria a UI congelada por
// segundos depois de clicar em Salvar.
func (s *Service) reiniciarMotor(cfg config.Config) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	err := s.engine.SwitchModel(ctx, domain.ModelID(cfg.Model.Active))
	st := s.engine.Status()
	ev := uibridge.EngineStatus{
		Running: st.Running, ModelID: st.ModelID, Endpoint: st.Endpoint,
		Restarts: st.Restarts, LastError: st.LastError,
	}
	if err != nil && ev.LastError == "" {
		ev.LastError = domain.Hint(err)
	}
	s.events.Publish(uibridge.EventEngineStatus, ev)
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
// Registra o combo DE VERDADE numa acao de teste e desfaz em seguida: e o
// unico jeito de saber se outro programa o tomou, porque o Windows so informa
// isso no proprio RegisterHotKey. Sem este teste o usuario salvaria o atalho,
// nada funcionaria, e nenhuma mensagem explicaria por que.
//
// `ativo` verdadeiro quer dizer que o combo ja e um atalho do proprio app.
func (s *Service) TestHotkey(combo string) (ativo bool, err error) {
	if err := config.ValidateCombo(combo); err != nil {
		return false, domain.Wrap("Service.TestHotkey", err.Error(), domain.ErrInvalidConfig)
	}
	if s.hotkeys == nil {
		return false, domain.Wrap("Service.TestHotkey",
			"o teste de atalho exige o adaptador de atalhos", domain.ErrNotImplemented)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// Acao propria para o teste, nao ActionDictate: registrar sobre a acao real
	// derrubaria o atalho em uso durante o teste, e um teste que falhasse no
	// meio deixaria o usuario sem ditado.
	b := ports.Binding{Action: hotkeyTesteAction, Combo: combo}
	if err := s.hotkeys.Register(ctx, b); err != nil {
		if errors.Is(err, domain.ErrHotkeyOwn) {
			return true, nil
		}
		return false, err
	}
	// O ctx do unregister e proprio: se o de cima expirou, desregistrar
	// continua sendo obrigatorio -- senao o combo fica preso nesta acao de
	// teste e o proximo Register dele falharia por conflito consigo mesmo.
	ctxLimpeza, cancelLimpeza := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancelLimpeza()
	if err := s.hotkeys.Unregister(ctxLimpeza, hotkeyTesteAction); err != nil {
		return false, domain.Wrap("Service.TestHotkey",
			"o atalho de teste nao pode ser liberado; reinicie o aplicativo", err)
	}
	return false, nil
}

// hotkeyTesteAction e a acao usada apenas por TestHotkey.
const hotkeyTesteAction ports.HotkeyAction = "__teste_de_atalho"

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
// Retorna em milissegundos (contrato da API) e faz o trabalho pesado em
// background: Ensure pode baixar 1,5 GB, e SwitchModel reinicia o motor.
//
// A ORDEM e o ponto: garante o arquivo ANTES de salvar na config. Salvar
// primeiro deixaria a configuracao apontando para um modelo que talvez nao
// baixe, e o app subiria quebrado no proximo boot.
func (s *Service) SelectModel(id string) error {
	if _, ok := s.modeloNoCatalogo(id); !ok {
		return domain.Wrap("Service.SelectModel",
			"modelo fora do catalogo: "+id, domain.ErrModelUnknown)
	}
	if s.store.Current().Model.Active == id {
		return nil // ja e o ativo: nada a fazer, e reiniciar o motor seria gratuito
	}

	go func() {
		ctx := context.Background()
		if _, err := s.models.Ensure(ctx, domain.ModelID(id), func(p domain.DownloadProgress) {
			s.events.Publish(uibridge.EventModelProgress, uibridge.ModelProgress{
				ModelID: string(p.ID), BytesDone: p.BytesDone,
				BytesTotal: p.BytesTotal, Verifying: p.Verifying,
			})
		}); err != nil {
			s.events.Publish(uibridge.EventModelProgress, uibridge.ModelProgress{
				ModelID: id, Error: primeiroTexto(domain.Hint(err), err.Error()),
			})
			return
		}
		s.events.Publish(uibridge.EventModelProgress, uibridge.ModelProgress{ModelID: id, Done: true})

		cfg := s.store.Current()
		cfg.Model.Active = id
		if err := s.store.Save(cfg); err != nil {
			s.events.Publish(uibridge.EventSessionError, uibridge.SessionError{
				Code: "config_invalid", Message: "o modelo baixou, mas a configuracao nao pode ser salva",
				Detail: primeiroTexto(domain.Hint(err), err.Error()),
			})
			return
		}
		if s.engine != nil {
			s.reiniciarMotor(cfg)
		}
		s.events.Publish(uibridge.EventConfigChanged, map[string]any{"savedAt": time.Now().Format(time.RFC3339)})
	}()
	return nil
}

func (s *Service) modeloNoCatalogo(id string) (domain.ModelInfo, bool) {
	for _, info := range s.models.Catalog() {
		if string(info.ID) == id {
			return info, true
		}
	}
	return domain.ModelInfo{}, false
}

// primeiroTexto devolve o primeiro valor nao vazio. Serve para preferir o Hint
// em pt-BR ao texto tecnico do erro, sem perder a mensagem quando nao ha Hint.
func primeiroTexto(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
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
	s.invalidarCaches()
	return uibridge.TermDTO{
		ID: saved.ID, Term: saved.Term, Variants: saved.Variants,
		Weight: saved.Weight, Enabled: saved.Enabled,
	}, nil
}

// DeleteTerm implementa uibridge.API.
func (s *Service) DeleteTerm(id int64) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.dict.Delete(ctx, id); err != nil {
		return err
	}
	s.invalidarCaches()
	return nil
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
