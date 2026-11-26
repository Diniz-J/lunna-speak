package observability_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Diniz-J/lunna-speak/internal/observability"
)

// No build de janela (-H windowsgui) aberto sem console, o stderr e um handle
// invalido. A falha dele nao pode impedir a escrita no arquivo, que e o unico
// destino que sobra para diagnosticar.
func TestLogChegaAoArquivoComStderrInvalido(t *testing.T) {
	// Um arquivo ja fechado recusa escrita, como o handle invalido.
	quebrado, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	if err := quebrado.Close(); err != nil {
		t.Fatal(err)
	}
	original := os.Stderr
	os.Stderr = quebrado
	t.Cleanup(func() { os.Stderr = original })

	caminho := filepath.Join(t.TempDir(), "app.log")
	logger, closer, err := observability.NewLogger(observability.LogOptions{File: caminho})
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("primeira linha")
	logger.Info("segunda linha")

	// Lido antes do Close: a linha tem de estar no disco com o app rodando.
	conteudo, err := os.ReadFile(caminho)
	if err != nil {
		t.Fatal(err)
	}
	if err := closer.Close(); err != nil {
		t.Fatal(err)
	}
	for _, quer := range []string{"primeira linha", "segunda linha"} {
		if !strings.Contains(string(conteudo), quer) {
			t.Errorf("arquivo sem %q; conteudo: %q", quer, conteudo)
		}
	}
}
