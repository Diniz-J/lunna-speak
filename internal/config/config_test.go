package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Diniz-J/lunna-speak/internal/config"
	"github.com/Diniz-J/lunna-speak/internal/domain"
)

func TestPadraoEhValido(t *testing.T) {
	if err := config.Default().Validate(); err != nil {
		t.Fatalf("a configuracao de fabrica deveria ser valida: %v", err)
	}
}

func TestValidateAgregaProblemas(t *testing.T) {
	c := config.Default()
	c.Audio.SampleRate = 44100
	c.Output.Method = "telepatia"
	c.UI.Overlay.FPS = 500

	err := c.Validate()
	if err == nil {
		t.Fatal("deveria falhar")
	}
	if !errors.Is(err, domain.ErrInvalidConfig) {
		t.Fatalf("deveria embrulhar ErrInvalidConfig, got %v", err)
	}
	var ve *config.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("deveria ser *ValidationError, got %T", err)
	}
	if len(ve.Problems) != 3 {
		t.Fatalf("quer 3 problemas, got %d: %v", len(ve.Problems), ve.Problems)
	}
}

func TestValidateCombo(t *testing.T) {
	ok := []string{"ctrl+alt+space", "ctrl+shift+d", "win+alt+v"}
	for _, c := range ok {
		if err := config.ValidateCombo(c); err != nil {
			t.Errorf("%q deveria ser valido: %v", c, err)
		}
	}
	ruim := []string{"", "space", "ctrl", "ctrl+alt", "ctrl+ctrl+a", "a+b+c", "ctrl++a"}
	for _, c := range ruim {
		if err := config.ValidateCombo(c); err == nil {
			t.Errorf("%q deveria ser invalido", c)
		}
	}
}

func TestLLMSoAceitaLoopback(t *testing.T) {
	c := config.Default()
	c.Post.LLM.Enabled = true
	c.Post.LLM.Endpoint = "https://api.openai.com/v1/chat/completions"
	if err := c.Validate(); err == nil {
		t.Fatal("endpoint remoto deveria ser rejeitado: o app e 100% local")
	}

	c.Post.LLM.Endpoint = "http://127.0.0.1:11434/v1/chat/completions"
	if err := c.Validate(); err != nil {
		t.Fatalf("loopback deveria passar: %v", err)
	}
}

func TestApplyEnvSobrescreve(t *testing.T) {
	c := config.Default()
	config.ApplyEnv(&c, []string{
		"LUNNA_MODEL_ACTIVE=ggml-large-v3-turbo",
		"LUNNA_WHISPER_THREADS=8",
		"LUNNA_HISTORY_ENABLED=false",
		"LUNNA_WHISPER_PORT=nao-numero", // ignorado
		"OUTRA_COISA=1",                 // ignorado
	})
	if c.Model.Active != "ggml-large-v3-turbo" {
		t.Errorf("model.active = %q", c.Model.Active)
	}
	if c.Whisper.Threads != 8 {
		t.Errorf("whisper.threads = %d", c.Whisper.Threads)
	}
	if c.History.Enabled {
		t.Error("history.enabled deveria ser false")
	}
	if c.Whisper.Port != 0 {
		t.Errorf("porta invalida deveria ser ignorada, got %d", c.Whisper.Port)
	}
}

func TestLoadSemArquivoUsaPadroes(t *testing.T) {
	dir := t.TempDir()
	s := config.NewStore(dir)
	res, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !res.UsedDefaults {
		t.Error("UsedDefaults deveria ser true")
	}
	if res.Config.Hotkeys.Dictate != "ctrl+alt+space" {
		t.Errorf("dictate = %q", res.Config.Hotkeys.Dictate)
	}
}

func TestSaveELoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s := config.NewStore(dir)
	c := config.Default()
	c.Hotkeys.Dictate = "ctrl+shift+f12"
	c.UI.Overlay.FPS = 60
	if err := s.Save(c); err != nil {
		t.Fatal(err)
	}

	s2 := config.NewStore(dir)
	res, err := s2.Load()
	if err != nil {
		t.Fatal(err)
	}
	if res.Config.Hotkeys.Dictate != "ctrl+shift+f12" || res.Config.UI.Overlay.FPS != 60 {
		t.Fatalf("round-trip perdeu dados: %+v", res.Config.Hotkeys)
	}
	if _, err := os.Stat(filepath.Join(dir, config.FileName+".tmp")); !os.IsNotExist(err) {
		t.Error("o arquivo temporario deveria ter sido renomeado")
	}
}

func TestSaveRejeitaInvalido(t *testing.T) {
	s := config.NewStore(t.TempDir())
	c := config.Default()
	c.Output.Method = "invalido"
	if err := s.Save(c); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Fatalf("quer ErrInvalidConfig, got %v", err)
	}
	if _, err := os.Stat(s.Path()); !os.IsNotExist(err) {
		t.Error("nao deveria ter gravado nada")
	}
}

func TestLoadCorrompidoNaoApagaArquivo(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, config.FileName)
	if err := os.WriteFile(p, []byte("{isso nao e json"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := config.NewStore(dir)
	if _, err := s.Load(); err == nil {
		t.Fatal("deveria reportar erro")
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal("o arquivo do usuario nao pode ser apagado automaticamente")
	}
}

func TestDeriveCalculaDuracoes(t *testing.T) {
	d := config.Default().Derive()
	if d.FrameDuration.Milliseconds() != 20 {
		t.Errorf("FrameDuration = %v", d.FrameDuration)
	}
	if d.LevelInterval.Milliseconds() != 33 {
		t.Errorf("LevelInterval = %v (30 fps ~ 33 ms)", d.LevelInterval)
	}
}

// O caminho do motor era uma PROMESSA DO COMENTARIO: "Vazio =
// <InstallDir>/engine" estava escrito em config.go, e ninguem derivava nada --
// o bootstrap passava o campo cru ao supervisor, que recusava com "caminho do
// whisper-server nao configurado". Quem instalasse o app e nao editasse o JSON
// a mao nao conseguia ditar.

func TestEnginePathRespeitaOCaminhoConfigurado(t *testing.T) {
	c := config.Default()
	c.Whisper.BinaryPath = filepath.Join("D:", "ferramentas", "whisper-server.exe")

	got, err := config.EnginePath(c)
	if err != nil {
		t.Fatalf("EnginePath: %v", err)
	}
	if got != c.Whisper.BinaryPath {
		t.Errorf("o caminho configurado deveria voltar intacto: %q, quer %q", got, c.Whisper.BinaryPath)
	}
}

func TestEnginePathPadraoFicaEmEngine(t *testing.T) {
	got, err := config.EnginePath(config.Default())
	if err != nil {
		t.Fatalf("EnginePath: %v", err)
	}
	if !filepath.IsAbs(got) {
		t.Errorf("o padrao tem de ser absoluto, para nao depender de onde o app foi aberto: %q", got)
	}
	quer := filepath.Join("engine", config.EngineBinaryName())
	if filepath.Join(filepath.Base(filepath.Dir(got)), filepath.Base(got)) != quer {
		t.Errorf("o padrao deveria terminar em %q: %q", quer, got)
	}
}

// A PROPRIEDADE que o comentario de EnginePath promete, e a razao de ela nao
// ser derivada do diretorio corrente: o mesmo executavel aberto do atalho do
// menu iniciar, do autostart no login ou de um duplo clique tem cwd
// diferentes, e o motor nao se move por isso.
// Sem motor em lugar nenhum, o caminho devolvido nao se move com o diretorio.
//
// Essa e a propriedade que vale no erro: quem instalou e esta sem o motor
// recebe o caminho ONDE ELE DEVERIA ESTAR, nao o diretorio de onde por acaso
// abriu o app. As regras de prioridade entre os dois diretorios estao em
// TestEnginePathEm*, que controla os dois lados -- aqui nenhum dos dois tem o
// binario, porque `go test` compila para um diretorio temporario e roda com o
// diretorio do pacote como corrente.
func TestEnginePathSemMotorNaoDependeDoDiretorioCorrente(t *testing.T) {
	antes, err := config.EnginePath(config.Default())
	if err != nil {
		t.Fatalf("EnginePath: %v", err)
	}

	t.Chdir(t.TempDir())

	depois, err := config.EnginePath(config.Default())
	if err != nil {
		t.Fatalf("EnginePath apos trocar de diretorio: %v", err)
	}
	if depois != antes {
		t.Errorf("trocar de diretorio moveu o motor: era %q, virou %q", antes, depois)
	}
}

// O motor fica junto do programa, nao em %LOCALAPPDATA%: a versao dele e
// casada com a do codigo e e substituida junto. Banco e modelos sao do
// usuario, crescem e ficam no diretorio de dados -- por isso EnginePath nao
// recebe dataDir como DatabasePath e ModelsDir recebem.
func TestEnginePathNaoFicaNoDiretorioDeDados(t *testing.T) {
	dados, err := config.DataDir("")
	if err != nil {
		t.Skipf("sem diretorio de dados neste ambiente: %v", err)
	}
	got, err := config.EnginePath(config.Default())
	if err != nil {
		t.Fatalf("EnginePath: %v", err)
	}
	if rel, err := filepath.Rel(dados, got); err == nil && !strings.HasPrefix(rel, "..") {
		t.Errorf("o motor nao deveria morar no diretorio de dados (%q): %q", dados, got)
	}
}

// A tela de configuracoes oferecia "vulkan" num select, a validacao aceitava e
// o script de download montava a URL de um pacote que o whisper.cpp nao
// publica em release nenhuma. Era uma escolha impossivel de cumprir, do mesmo
// tipo dos ajustes mortos da varredura anterior -- mas pior, porque o usuario
// a selecionava e nada dizia que nao daria.
func TestGPUNaoOfereceVulkan(t *testing.T) {
	c := config.Default()
	c.Whisper.GPU = "vulkan"

	err := c.Validate()
	if err == nil {
		t.Fatal("gpu=vulkan deveria ser recusado: nao existe pacote Vulkan para baixar")
	}
	if !strings.Contains(err.Error(), "whisper.gpu") {
		t.Errorf("o erro deveria apontar o campo: %v", err)
	}
}

// E as que sobraram continuam valendo: "cuda" tem pacote (cublas) e "off" vira
// --no-gpu. Sem este par, recusar tudo passaria no teste de cima.
func TestGPUAceitaOQueTemPacote(t *testing.T) {
	for _, v := range []string{"auto", "off", "cuda"} {
		c := config.Default()
		c.Whisper.GPU = v
		if err := c.Validate(); err != nil {
			t.Errorf("gpu=%q deveria ser aceito: %v", v, err)
		}
	}
}

// Load NAO CRIA o arquivo, e isso nunca estava fixado por teste -- foi assim
// que o campo pode passar a vida chamado `Created` e ser reportado como
// "config criada" em dois lugares, sobre um arquivo que nunca existiu. O
// diagnostico dizia "ausente", o log dizia "criada", e nada apontava qual dos
// dois estava certo.
//
// O arquivo nasce quando alguem SALVA. Abrir o app nao e salvar.
func TestLoadNaoCriaOArquivo(t *testing.T) {
	dir := t.TempDir()
	s := config.NewStore(dir)

	if _, err := s.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}

	if _, err := os.Stat(s.Path()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Load nao deveria criar %s (os.Stat deu %v)", s.Path(), err)
	}
}

// E o par: depois de salvar, o arquivo existe e um Load novo nao reporta
// padroes. Sem este, fazer UsedDefaults sempre true passaria no teste de cima.
func TestDepoisDeSalvarOArquivoExisteEOsPadroesNaoSaoUsados(t *testing.T) {
	dir := t.TempDir()
	s := config.NewStore(dir)

	if err := s.Save(config.Default()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if _, err := os.Stat(s.Path()); err != nil {
		t.Fatalf("Save deveria ter criado %s: %v", s.Path(), err)
	}

	res, err := config.NewStore(dir).Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if res.UsedDefaults {
		t.Error("com o arquivo em disco, UsedDefaults deveria ser false")
	}
}

// O teto do audioContext e o n_audio_ctx do modelo: acima dele o whisper.cpp
// recusa e registra ERROR. Zero significa "calculado pela duracao", que e o
// padrao, e 1500 restaura o contexto cheio.
func TestAudioContextAceitaAFaixaEhRecusaFora(t *testing.T) {
	for _, v := range []int{0, 1, 256, 512, 1500} {
		c := config.Default()
		c.Whisper.AudioContext = v
		if err := c.Validate(); err != nil {
			t.Errorf("audioContext=%d deveria ser aceito: %v", v, err)
		}
	}
	for _, v := range []int{-1, 1501, 9999} {
		c := config.Default()
		c.Whisper.AudioContext = v
		err := c.Validate()
		if err == nil {
			t.Errorf("audioContext=%d deveria ser recusado", v)
			continue
		}
		if !strings.Contains(err.Error(), "whisper.audioContext") {
			t.Errorf("o erro deveria apontar o campo: %v", err)
		}
	}
}
