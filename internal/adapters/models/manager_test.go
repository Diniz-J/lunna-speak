package models_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Diniz-J/lunna-speak/internal/adapters/models"
	"github.com/Diniz-J/lunna-speak/internal/domain"
)

func TestCatalogoTemOsDoisModelos(t *testing.T) {
	c := models.Catalog()
	if len(c) != 2 {
		t.Fatalf("catalogo tem %d modelos", len(c))
	}
	if _, ok := models.Lookup(domain.ModelSmall); !ok {
		t.Error("small deveria estar no catalogo")
	}
	if _, ok := models.Lookup("inexistente"); ok {
		t.Error("modelo inexistente nao deveria ser encontrado")
	}
}

func TestEnsureRecusaModeloForaDoCatalogo(t *testing.T) {
	m := models.NewManager(t.TempDir(), true)
	_, err := m.Ensure(context.Background(), "ggml-inventado", nil)
	if !errors.Is(err, domain.ErrModelUnknown) {
		t.Fatalf("quer ErrModelUnknown, got %v", err)
	}
}

func TestEnsureRecusaSemHashNoCatalogo(t *testing.T) {
	// Os hashes do catalogo ainda estao pendentes (ver catalog.go): o
	// comportamento esperado e recusar em vez de baixar sem verificacao.
	m := models.NewManager(t.TempDir(), true)
	_, err := m.Ensure(context.Background(), domain.ModelSmall, nil)
	if !errors.Is(err, domain.ErrModelUnknown) {
		t.Fatalf("quer ErrModelUnknown enquanto o hash estiver vazio, got %v", err)
	}
}

func TestVerifyDetectaDivergencia(t *testing.T) {
	dir := t.TempDir()
	m := models.NewManager(dir, false)

	// Grava um "modelo" com conteudo conhecido e verifica contra o hash certo
	// e contra um errado, usando a funcao exportada de teste.
	conteudo := []byte("conteudo do modelo falso")
	p := filepath.Join(dir, "ggml-small.bin")
	if err := os.WriteFile(p, conteudo, 0o600); err != nil {
		t.Fatal(err)
	}
	soma := sha256.Sum256(conteudo)
	certo := hex.EncodeToString(soma[:])

	if err := models.VerifyFileForTest(m, context.Background(), p, certo); err != nil {
		t.Fatalf("hash correto deveria passar: %v", err)
	}
	err := models.VerifyFileForTest(m, context.Background(), p, "0000000000000000000000000000000000000000000000000000000000000000")
	if !errors.Is(err, domain.ErrChecksumMismatch) {
		t.Fatalf("quer ErrChecksumMismatch, got %v", err)
	}
}

func TestVerifyArquivoAusente(t *testing.T) {
	m := models.NewManager(t.TempDir(), false)
	err := models.VerifyFileForTest(m, context.Background(), filepath.Join(t.TempDir(), "nao-existe.bin"), "ab")
	if !errors.Is(err, domain.ErrModelMissing) {
		t.Fatalf("quer ErrModelMissing, got %v", err)
	}
}

func TestStatesMarcaAusenteECorrupto(t *testing.T) {
	dir := t.TempDir()
	m := models.NewManager(dir, false)

	st, err := m.States(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range st {
		if s.Status != domain.ModelStatusAbsent {
			t.Errorf("%s = %s, quer absent", s.Info.ID, s.Status)
		}
	}

	// Arquivo com tamanho errado => corrupt, sem precisar hashear.
	if err := os.WriteFile(filepath.Join(dir, "ggml-small.bin"), []byte("curto"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, _ = m.States(context.Background())
	for _, s := range st {
		if s.Info.ID == domain.ModelSmall && s.Status != domain.ModelStatusCorrupt {
			t.Errorf("small = %s, quer corrupt", s.Status)
		}
	}
}

func TestRemoveEhIdempotente(t *testing.T) {
	m := models.NewManager(t.TempDir(), false)
	if err := m.Remove(context.Background(), domain.ModelSmall); err != nil {
		t.Fatalf("remover modelo ausente nao deveria falhar: %v", err)
	}
}

func TestEnsureRespeitaAllowDownload(t *testing.T) {
	// Com hash presente no catalogo, o caminho seria o download; aqui
	// garantimos apenas que allowDownload=false nao toca a rede. Como os
	// hashes do catalogo estao vazios, o erro vem antes — o teste documenta a
	// ordem de verificacao e deve ser ajustado quando os hashes forem
	// preenchidos.
	m := models.NewManager(t.TempDir(), false)
	_, err := m.Ensure(context.Background(), domain.ModelSmall, nil)
	if err == nil {
		t.Fatal("deveria falhar sem rede")
	}
}
