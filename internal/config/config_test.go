package config_test

import (
	"errors"
	"os"
	"path/filepath"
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
	if !res.Created {
		t.Error("Created deveria ser true")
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
