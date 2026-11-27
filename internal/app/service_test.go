package app_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	hotkeyfake "github.com/Diniz-J/lunna-speak/internal/adapters/hotkey/fake"
	"github.com/Diniz-J/lunna-speak/internal/adapters/storage/memory"
	"github.com/Diniz-J/lunna-speak/internal/app"
	"github.com/Diniz-J/lunna-speak/internal/config"
	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
	"github.com/Diniz-J/lunna-speak/internal/uibridge"
)

// --- dubles escritos a mao ---

// motorFalso implementa ports.EngineSupervisor registrando as trocas de modelo.
type motorFalso struct {
	mu      sync.Mutex
	trocas  []string
	erro    error
	status  ports.EngineStatus
	trocado chan string
}

func novoMotorFalso() *motorFalso {
	return &motorFalso{trocado: make(chan string, 4), status: ports.EngineStatus{Running: true}}
}

func (m *motorFalso) Start(context.Context) error { return nil }
func (m *motorFalso) Stop(context.Context) error  { return nil }

func (m *motorFalso) SwitchModel(_ context.Context, id domain.ModelID) error {
	m.mu.Lock()
	m.trocas = append(m.trocas, string(id))
	m.status.ModelID = string(id)
	err := m.erro
	m.mu.Unlock()
	select {
	case m.trocado <- string(id):
	default:
	}
	return err
}

func (m *motorFalso) Status() ports.EngineStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}

func (m *motorFalso) esperarTroca(t *testing.T) string {
	t.Helper()
	select {
	case id := <-m.trocado:
		return id
	case <-time.After(3 * time.Second):
		t.Fatal("o motor nao foi reiniciado")
		return ""
	}
}

func (m *motorFalso) quantidadeDeTrocas() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.trocas)
}

// modelosFalsos implementa ports.ModelManager sem tocar em disco nem rede.
type modelosFalsos struct {
	mu         sync.Mutex
	catalogo   []domain.ModelInfo
	garantiu   []string
	erroEnsure error
	garantido  chan string
}

func novosModelosFalsos(ids ...string) *modelosFalsos {
	m := &modelosFalsos{garantido: make(chan string, 4)}
	for _, id := range ids {
		m.catalogo = append(m.catalogo, domain.ModelInfo{
			ID: domain.ModelID(id), DisplayName: id, SizeBytes: 1000,
		})
	}
	return m
}

func (m *modelosFalsos) Catalog() []domain.ModelInfo { return m.catalogo }

func (m *modelosFalsos) States(context.Context) ([]domain.ModelState, error) {
	out := make([]domain.ModelState, 0, len(m.catalogo))
	for _, info := range m.catalogo {
		out = append(out, domain.ModelState{Info: info, Status: domain.ModelStatusReady})
	}
	return out, nil
}

func (m *modelosFalsos) Ensure(_ context.Context, id domain.ModelID, progress func(domain.DownloadProgress)) (string, error) {
	m.mu.Lock()
	m.garantiu = append(m.garantiu, string(id))
	err := m.erroEnsure
	m.mu.Unlock()
	if progress != nil {
		progress(domain.DownloadProgress{ID: id, BytesDone: 500, BytesTotal: 1000})
	}
	select {
	case m.garantido <- string(id):
	default:
	}
	if err != nil {
		return "", err
	}
	return "/modelos/" + string(id) + ".bin", nil
}

func (m *modelosFalsos) Verify(context.Context, domain.ModelID) error { return nil }
func (m *modelosFalsos) Remove(context.Context, domain.ModelID) error { return nil }
func (m *modelosFalsos) Path(id domain.ModelID) string                { return "/modelos/" + string(id) + ".bin" }

// barramentoFalso guarda os eventos publicados para asserção.
type barramentoFalso struct {
	mu      sync.Mutex
	eventos []eventoPublicado
}

type eventoPublicado struct {
	tipo    string
	payload any
}

func (b *barramentoFalso) Publish(tipo string, payload any) {
	b.mu.Lock()
	b.eventos = append(b.eventos, eventoPublicado{tipo, payload})
	b.mu.Unlock()
}

// Dropped completa ports.EventSink. Zero sempre: este duble guarda tudo, o
// que e justamente o que um teste quer -- a politica de descarte do barramento
// de verdade tem testes proprios em internal/events.
func (b *barramentoFalso) Dropped() uint64 { return 0 }

func (b *barramentoFalso) doTipo(tipo string) []any {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []any
	for _, e := range b.eventos {
		if e.tipo == tipo {
			out = append(out, e.payload)
		}
	}
	return out
}

func (b *barramentoFalso) esperarTipo(t *testing.T, tipo string) any {
	t.Helper()
	prazo := time.After(3 * time.Second)
	for {
		if evs := b.doTipo(tipo); len(evs) > 0 {
			return evs[len(evs)-1]
		}
		select {
		case <-prazo:
			t.Fatalf("evento %q nao chegou", tipo)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// --- montagem ---

type cenario struct {
	svc     *app.Service
	store   *config.Store
	motor   *motorFalso
	modelos *modelosFalsos
	bus     *barramentoFalso
	atalhos *hotkeyfake.Listener
	cache   *cacheFalso
}

// cacheFalso conta quantas vezes o servico avisou que o dicionario mudou.
type cacheFalso struct{ invalidacoes int }

func (c *cacheFalso) Invalidate() { c.invalidacoes++ }

func montarServico(t *testing.T) *cenario {
	t.Helper()
	return montarServicoComPausa(t, 0)
}

func montarServicoComPausa(t *testing.T, pausa time.Duration) *cenario {
	t.Helper()
	dir := t.TempDir()
	store := config.NewStore(dir)
	if _, err := store.Load(); err != nil {
		t.Fatalf("carregar config: %v", err)
	}

	c := &cenario{
		store:   store,
		motor:   novoMotorFalso(),
		modelos: novosModelosFalsos("ggml-small", "ggml-large-v3-turbo"),
		bus:     &barramentoFalso{},
		atalhos: hotkeyfake.New(),
		cache:   &cacheFalso{},
	}
	c.svc = app.NewService(app.ServiceDeps{
		Store:              store,
		Models:             c.modelos,
		Engine:             c.motor,
		History:            memory.NewHistory(),
		Dictionary:         memory.NewDictionary(),
		Events:             c.bus,
		Hotkeys:            c.atalhos,
		HotkeyPauseLimit:   pausa,
		Version:            "1.2.3",
		Commit:             "abc1234",
		DataDir:            dir,
		DatabasePath:       filepath.Join(dir, "lunna.db"),
		CachesDeDicionario: []app.CacheDeDicionario{c.cache},
	})
	return c
}

// O processador de dicionario cacheia os termos por um TTL para nao consultar
// o banco a cada ditado. Sem invalidacao, um termo recem-cadastrado so
// passaria a valer depois do TTL -- o usuario veria a propria correcao ser
// ignorada no ditado seguinte, que e o jeito mais rapido de concluir que a
// funcao nao funciona.
func TestSalvarTermoInvalidaOCacheDoDicionario(t *testing.T) {
	c := montarServico(t)
	if _, err := c.svc.UpsertTerm(uibridge.TermDTO{
		Term: "kubectl", Variants: []string{"cube cuttle"}, Weight: 1, Enabled: true,
	}); err != nil {
		t.Fatalf("UpsertTerm: %v", err)
	}
	if c.cache.invalidacoes != 1 {
		t.Errorf("salvar deveria invalidar o cache uma vez, invalidou %d", c.cache.invalidacoes)
	}
}

func TestExcluirTermoInvalidaOCacheDoDicionario(t *testing.T) {
	c := montarServico(t)
	salvo, err := c.svc.UpsertTerm(uibridge.TermDTO{
		Term: "kubectl", Variants: []string{"cube cuttle"}, Weight: 1, Enabled: true,
	})
	if err != nil {
		t.Fatalf("UpsertTerm: %v", err)
	}
	antes := c.cache.invalidacoes
	if err := c.svc.DeleteTerm(salvo.ID); err != nil {
		t.Fatalf("DeleteTerm: %v", err)
	}
	if c.cache.invalidacoes != antes+1 {
		t.Errorf("excluir deveria invalidar o cache, invalidacoes = %d", c.cache.invalidacoes)
	}
}

// --- GetConfig ---

func TestGetConfigDevolveOEsquemaCompleto(t *testing.T) {
	c := montarServico(t)

	m, err := c.svc.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	// As seções documentadas em docs/CONFIG.md precisam estar todas lá: a UI
	// monta a tela a partir desse mapa.
	for _, chave := range []string{"hotkeys", "audio", "whisper", "model", "output", "history", "ui"} {
		if _, ok := m[chave]; !ok {
			t.Errorf("falta a secao %q no mapa de configuracao", chave)
		}
	}
	hk, ok := m["hotkeys"].(map[string]any)
	if !ok {
		t.Fatalf("hotkeys deveria ser objeto, veio %T", m["hotkeys"])
	}
	if hk["dictate"] != c.store.Current().Hotkeys.Dictate {
		t.Errorf("dictate = %v, quer %q", hk["dictate"], c.store.Current().Hotkeys.Dictate)
	}
}

// --- SetConfig ---

// O comportamento central do patch parcial: mandar uma seção não pode apagar
// os campos irmãos que o patch não menciona. Com json.Unmarshal direto no
// struct, salvar a aba de áudio zeraria a de atalhos.
func TestSetConfigPreservaCamposNaoMencionados(t *testing.T) {
	c := montarServico(t)
	antes := c.store.Current()

	err := c.svc.SetConfig(map[string]any{
		"hotkeys": map[string]any{"dictate": "ctrl+shift+d"},
	})
	if err != nil {
		t.Fatalf("SetConfig: %v", err)
	}

	depois := c.store.Current()
	if depois.Hotkeys.Dictate != "ctrl+shift+d" {
		t.Errorf("dictate = %q, quer ctrl+shift+d", depois.Hotkeys.Dictate)
	}
	if depois.Hotkeys.ReleasePollMillis != antes.Hotkeys.ReleasePollMillis {
		t.Errorf("releasePollMillis foi zerado: %d (era %d)",
			depois.Hotkeys.ReleasePollMillis, antes.Hotkeys.ReleasePollMillis)
	}
	if depois.Audio.FrameMillis != antes.Audio.FrameMillis {
		t.Errorf("a secao audio foi alterada por um patch de hotkeys: %d (era %d)",
			depois.Audio.FrameMillis, antes.Audio.FrameMillis)
	}
	if depois.Whisper.Host != antes.Whisper.Host {
		t.Error("a secao whisper foi alterada por um patch de hotkeys")
	}
}

func TestSetConfigPublicaConfigChanged(t *testing.T) {
	c := montarServico(t)
	if err := c.svc.SetConfig(map[string]any{"ui": map[string]any{"startMinimized": true}}); err != nil {
		t.Fatal(err)
	}
	if evs := c.bus.doTipo(uibridge.EventConfigChanged); len(evs) == 0 {
		t.Error("SetConfig deveria publicar config.changed: as duas janelas recarregam por esse evento")
	}
}

// Configuração inválida NUNCA chega ao disco. Se chegasse, o próximo boot
// subiria quebrado e o usuário não teria como voltar atrás pela UI.
func TestSetConfigInvalidaNaoPersiste(t *testing.T) {
	c := montarServico(t)
	antes := c.store.Current().Hotkeys.Dictate

	err := c.svc.SetConfig(map[string]any{"hotkeys": map[string]any{"dictate": "tecla-que-nao-existe"}})
	if !errors.Is(err, domain.ErrInvalidConfig) {
		t.Fatalf("quer ErrInvalidConfig, got %v", err)
	}
	if c.store.Current().Hotkeys.Dictate != antes {
		t.Error("a configuracao invalida foi persistida")
	}
	if evs := c.bus.doTipo(uibridge.EventConfigChanged); len(evs) != 0 {
		t.Error("nao deveria publicar config.changed apos falha")
	}
}

// Campo com nome errado é erro de programação da UI, e falhar é melhor que
// aceitar uma configuração que silenciosamente não faz nada.
func TestSetConfigRecusaCampoDesconhecido(t *testing.T) {
	c := montarServico(t)
	err := c.svc.SetConfig(map[string]any{"hotkeys": map[string]any{"ditado": "ctrl+alt+x"}})
	if !errors.Is(err, domain.ErrInvalidConfig) {
		t.Fatalf("quer ErrInvalidConfig, got %v", err)
	}
}

func TestSetConfigVazioEhNoOp(t *testing.T) {
	c := montarServico(t)
	if err := c.svc.SetConfig(nil); err != nil {
		t.Errorf("patch vazio deveria ser no-op, got %v", err)
	}
	if evs := c.bus.doTipo(uibridge.EventConfigChanged); len(evs) != 0 {
		t.Error("patch vazio nao deveria publicar evento")
	}
}

// Mudar o que o whisper-server lê na linha de comando exige reiniciar o motor;
// sem isso a UI diria uma coisa e o processo serviria outra.
func TestSetConfigReiniciaOMotorQuandoPreciso(t *testing.T) {
	c := montarServico(t)
	if err := c.svc.SetConfig(map[string]any{"whisper": map[string]any{"threads": 6}}); err != nil {
		t.Fatal(err)
	}
	c.motor.esperarTroca(t)
	c.bus.esperarTipo(t, uibridge.EventEngineStatus)
}

// E mudar o que ele não lê não deve custar um reinício de processo que carrega
// centenas de megabytes.
func TestSetConfigNaoReiniciaOMotorSemNecessidade(t *testing.T) {
	c := montarServico(t)
	if err := c.svc.SetConfig(map[string]any{"ui": map[string]any{"startMinimized": true}}); err != nil {
		t.Fatal(err)
	}
	// Margem para um reinício indevido aparecer.
	time.Sleep(200 * time.Millisecond)
	if n := c.motor.quantidadeDeTrocas(); n != 0 {
		t.Errorf("o motor foi reiniciado %d vez(es) por uma mudanca que ele nao le", n)
	}
}

// --- TestHotkey ---

func TestTestHotkeyAceitaComboLivre(t *testing.T) {
	c := montarServico(t)
	ativo, err := c.svc.TestHotkey("ctrl+alt+shift+f9")
	if err != nil {
		t.Fatalf("TestHotkey: %v", err)
	}
	if ativo {
		t.Error("um combo livre nao esta ativo no app")
	}
}

// O ponto do método: o conflito tem de chegar à UI antes de salvar.
func TestTestHotkeyRelataConflito(t *testing.T) {
	c := montarServico(t)
	c.atalhos.ConflictOn = "__teste_de_atalho"

	_, err := c.svc.TestHotkey("ctrl+alt+space")
	if !errors.Is(err, domain.ErrHotkeyConflict) {
		t.Fatalf("quer ErrHotkeyConflict, got %v", err)
	}
}

// Combo impossível falha na validação, sem chegar ao adaptador.
func TestTestHotkeyRecusaComboInvalido(t *testing.T) {
	c := montarServico(t)
	if _, err := c.svc.TestHotkey("space"); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Fatalf("quer ErrInvalidConfig, got %v", err)
	}
}

// O teste não pode deixar o combo preso na ação de teste: se deixasse, testar
// duas vezes o mesmo atalho daria conflito consigo mesmo.
func TestTestHotkeyLiberaOComboDepois(t *testing.T) {
	c := montarServico(t)
	for i := 1; i <= 3; i++ {
		if _, err := c.svc.TestHotkey("ctrl+alt+shift+f8"); err != nil {
			t.Fatalf("tentativa %d: %v", i, err)
		}
	}
}

// O atalho que o app ja segura nao e conflito: o Windows o recusaria, e a
// tela diria que "outro programa" o tem.
func TestTestHotkeyReconheceOAtalhoDoProprioApp(t *testing.T) {
	c := montarServico(t)
	ativos := comAtalhosAtivos(t, c)

	ativo, err := c.svc.TestHotkey(ativos.Dictate)
	if err != nil {
		t.Fatalf("TestHotkey: %v", err)
	}
	if !ativo {
		t.Error("quer ativo=true para o atalho do proprio app")
	}
	if got := c.atalhos.Combo(ports.ActionDictate); got != ativos.Dictate {
		t.Errorf("o teste mexeu no atalho de ditado: %q", got)
	}
}

// --- SetConfig e os atalhos ---

// comAtalhosAtivos registra os atalhos da config, como o app faz ao subir.
func comAtalhosAtivos(t *testing.T, c *cenario) config.Hotkeys {
	t.Helper()
	hk := c.store.Current().Hotkeys
	for _, b := range app.HotkeyBindings(hk) {
		if err := c.atalhos.Register(context.Background(), b); err != nil {
			t.Fatal(err)
		}
	}
	return hk
}

func patchDeAtalhos(valores map[string]any) map[string]any {
	return map[string]any{"hotkeys": valores}
}

func TestSetConfigAplicaOAtalhoNaHora(t *testing.T) {
	c := montarServico(t)
	antes := comAtalhosAtivos(t, c)

	if err := c.svc.SetConfig(patchDeAtalhos(map[string]any{"dictate": "ctrl+shift+d"})); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	if got := c.atalhos.Combo(ports.ActionDictate); got != "ctrl+shift+d" {
		t.Errorf("atalho ativo = %q", got)
	}
	if got := c.atalhos.Combo(ports.ActionCancel); got != antes.Cancel {
		t.Errorf("o cancelar mudou: %q", got)
	}
}

func TestSetConfigAtalhoOcupadoMantemOAntigo(t *testing.T) {
	c := montarServico(t)
	antes := comAtalhosAtivos(t, c)
	c.atalhos.Taken = map[string]bool{"ctrl+shift+x": true}

	// O ditado e aceito e o cancelar falha: os dois tem de voltar.
	err := c.svc.SetConfig(patchDeAtalhos(map[string]any{
		"dictate": "ctrl+shift+d", "cancel": "ctrl+shift+x",
	}))
	if !errors.Is(err, domain.ErrHotkeyConflict) {
		t.Fatalf("quer ErrHotkeyConflict, got %v", err)
	}
	if got := c.atalhos.Combo(ports.ActionDictate); got != antes.Dictate {
		t.Errorf("ditado ativo = %q, quer %q", got, antes.Dictate)
	}
	if got := c.atalhos.Combo(ports.ActionCancel); got != antes.Cancel {
		t.Errorf("cancelar ativo = %q, quer %q", got, antes.Cancel)
	}
	if got := c.store.Current().Hotkeys; got != antes {
		t.Errorf("a config foi salva com o atalho recusado: %+v", got)
	}
}

func TestSetConfigTrocaOsDoisAtalhosEntreSi(t *testing.T) {
	c := montarServico(t)
	antes := comAtalhosAtivos(t, c)

	err := c.svc.SetConfig(patchDeAtalhos(map[string]any{
		"dictate": antes.Cancel, "cancel": antes.Dictate,
	}))
	if err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	if c.atalhos.Combo(ports.ActionDictate) != antes.Cancel ||
		c.atalhos.Combo(ports.ActionCancel) != antes.Dictate {
		t.Errorf("troca nao aplicada: %q / %q",
			c.atalhos.Combo(ports.ActionDictate), c.atalhos.Combo(ports.ActionCancel))
	}
}

func TestSetConfigAtalhoVazioDesativa(t *testing.T) {
	c := montarServico(t)
	comAtalhosAtivos(t, c)

	if err := c.svc.SetConfig(patchDeAtalhos(map[string]any{"cancel": ""})); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	if got := c.atalhos.Combo(ports.ActionCancel); got != "" {
		t.Errorf("cancelar continua ativo: %q", got)
	}
}

// Quem nao mexeu no atalho nao pode ser barrado por ele.
func TestSetConfigSemMudarAtalhoNaoORegistraDeNovo(t *testing.T) {
	c := montarServico(t)
	antes := comAtalhosAtivos(t, c)
	c.atalhos.Taken = map[string]bool{antes.Dictate: true, antes.Cancel: true}

	if err := c.svc.SetConfig(map[string]any{"ui": map[string]any{"theme": "light"}}); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	if got := c.atalhos.Combo(ports.ActionDictate); got != antes.Dictate {
		t.Errorf("ditado ativo = %q", got)
	}
}

func TestSetConfigFalhaAoGravarDevolveOAtalhoAntigo(t *testing.T) {
	c := montarServico(t)
	antes := comAtalhosAtivos(t, c)
	// Um arquivo no lugar do diretorio de dados faz o Save falhar.
	dir := filepath.Dir(c.store.Path())
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := c.svc.SetConfig(patchDeAtalhos(map[string]any{"dictate": "ctrl+shift+d"})); err == nil {
		t.Fatal("o Save deveria falhar")
	}
	if got := c.atalhos.Combo(ports.ActionDictate); got != antes.Dictate {
		t.Errorf("ditado ativo = %q, quer %q", got, antes.Dictate)
	}
}

// --- SelectModel ---

func TestSelectModelBaixaSalvaEReinicia(t *testing.T) {
	c := montarServico(t)
	const novo = "ggml-large-v3-turbo"

	if err := c.svc.SelectModel(novo); err != nil {
		t.Fatalf("SelectModel: %v", err)
	}

	if id := c.motor.esperarTroca(t); id != novo {
		t.Errorf("o motor reiniciou com %q, quer %q", id, novo)
	}
	if ativo := c.store.Current().Model.Active; ativo != novo {
		t.Errorf("modelo ativo na config = %q, quer %q", ativo, novo)
	}
	// O progresso tem de chegar: é a barra que o usuário vê durante o download.
	if evs := c.bus.doTipo(uibridge.EventModelProgress); len(evs) == 0 {
		t.Error("nenhum model.progress publicado")
	}
}

func TestSelectModelForaDoCatalogo(t *testing.T) {
	c := montarServico(t)
	if err := c.svc.SelectModel("ggml-inventado"); !errors.Is(err, domain.ErrModelUnknown) {
		t.Fatalf("quer ErrModelUnknown, got %v", err)
	}
}

// Selecionar o que já está ativo não deve custar um reinício do motor.
func TestSelectModelDoMesmoModeloEhNoOp(t *testing.T) {
	c := montarServico(t)
	ativo := c.store.Current().Model.Active

	if err := c.svc.SelectModel(ativo); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if n := c.motor.quantidadeDeTrocas(); n != 0 {
		t.Errorf("reiniciou o motor %d vez(es) para o modelo que ja estava ativo", n)
	}
}

// A ordem importa: se o download falha, a configuração NÃO pode passar a
// apontar para um modelo que não existe — o app subiria quebrado no próximo boot.
func TestSelectModelComDownloadFalhoNaoTrocaAConfig(t *testing.T) {
	c := montarServico(t)
	c.modelos.erroEnsure = domain.Wrap("fake", "sem rede", domain.ErrChecksumMismatch)
	antes := c.store.Current().Model.Active

	if err := c.svc.SelectModel("ggml-large-v3-turbo"); err != nil {
		t.Fatalf("SelectModel deveria retornar na hora: %v", err)
	}

	// O erro chega por evento, porque o trabalho é em background.
	prazo := time.After(3 * time.Second)
	for {
		var comErro bool
		for _, p := range c.bus.doTipo(uibridge.EventModelProgress) {
			if mp, ok := p.(uibridge.ModelProgress); ok && mp.Error != "" {
				comErro = true
			}
		}
		if comErro {
			break
		}
		select {
		case <-prazo:
			t.Fatal("o erro de download nao foi publicado")
		case <-time.After(10 * time.Millisecond):
		}
	}

	if ativo := c.store.Current().Model.Active; ativo != antes {
		t.Errorf("a config aponta para %q apos download falho; deveria seguir em %q", ativo, antes)
	}
	if n := c.motor.quantidadeDeTrocas(); n != 0 {
		t.Error("o motor foi reiniciado apesar do download ter falhado")
	}
}

// --- Handshake ---

func TestHandshakeTrazVersaoEProtocolo(t *testing.T) {
	c := montarServico(t)
	hs := c.svc.Handshake()
	if hs.ProtocolVersion != uibridge.ProtocolVersion {
		t.Errorf("protocolVersion = %d, quer %d", hs.ProtocolVersion, uibridge.ProtocolVersion)
	}
	if hs.AppVersion != "1.2.3" || hs.Commit != "abc1234" {
		t.Errorf("handshake = %+v", hs)
	}
}
