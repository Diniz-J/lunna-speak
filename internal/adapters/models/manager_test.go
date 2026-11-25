package models_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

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
	// INJETA um catalogo sem hash, em vez de depender do catalogo real estar
	// incompleto.
	//
	// A primeira versao deste teste nao injetava nada: ela afirmava o ESTADO
	// temporario do catalogo de producao ("os hashes ainda estao pendentes").
	// No dia em que os hashes foram preenchidos, o teste passou a tentar um
	// download de verdade -- seis segundos de rede num teste unitario -- e
	// reprovou. Um teste que afirma uma pendencia morre junto com ela.
	m := models.NewManager(t.TempDir(), true)
	models.SetCatalogForTest(m, []domain.ModelInfo{{
		ID:        domain.ModelSmall,
		URL:       "http://127.0.0.1:1/nunca-alcancado",
		SHA256:    "", // o ponto do teste
		SizeBytes: 10,
	}})

	_, err := m.Ensure(context.Background(), domain.ModelSmall, nil)
	if !errors.Is(err, domain.ErrModelUnknown) {
		t.Fatalf("quer ErrModelUnknown enquanto o hash estiver vazio, got %v", err)
	}
}

// E o contrario: com hash preenchido ele NAO recusa de saida -- vai tentar
// baixar. Sem este par, trocar a condicao para "sempre recusa" passaria.
func TestEnsureComHashTentaBaixar(t *testing.T) {
	m := models.NewManager(t.TempDir(), true)
	models.SetCatalogForTest(m, []domain.ModelInfo{{
		ID:        domain.ModelSmall,
		URL:       "http://127.0.0.1:1/recusa-conexao",
		SHA256:    "0000000000000000000000000000000000000000000000000000000000000000",
		SizeBytes: 10,
	}})
	defer models.ShortenBackoffForTest(time.Millisecond)()

	_, err := m.Ensure(context.Background(), domain.ModelSmall, nil)
	if err == nil {
		t.Fatal("esperava falha de rede, nao sucesso")
	}
	if errors.Is(err, domain.ErrModelUnknown) {
		t.Fatalf("com hash preenchido nao deveria recusar por falta de hash: %v", err)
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
