package sqlitedriver_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Diniz-J/lunna-speak/internal/platform/sqlitedriver"
)

// TestOpenAceitaCaminhoComEspacoEAcento cobre a regressao que motivou trocar o
// DSN de URI "file:" por caminho simples: o diretorio de dados do Windows fica
// sob "C:\Users\<nome>\AppData\Local", e nome de usuario com espaco ou acento e
// comum. Com URI, o caminho precisaria ser escapado, e escapar converte as
// barras — estragando justamente o caminho do Windows.
func TestOpenAceitaCaminhoComEspacoEAcento(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "Rodrigo Diniz", "dados de sessão")

	db, err := sqlitedriver.Open(ctx, filepath.Join(dir, "lunna.db"))
	if err != nil {
		t.Fatalf("Open falhou: %v", err)
	}
	defer db.Close()

	// Open cria o diretorio, aplica PRAGMAs e roda as migrations; a consulta
	// abaixo falha se qualquer uma dessas etapas nao tiver acontecido.
	var n int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM schema_migrations`).Scan(&n); err != nil {
		t.Fatalf("migrations nao aplicadas: %v", err)
	}
	if n == 0 {
		t.Fatal("nenhuma migration registrada")
	}
}

func TestOpenEmMemoria(t *testing.T) {
	ctx := context.Background()
	db, err := sqlitedriver.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestOpenRecusaDiretorioInvalido(t *testing.T) {
	// Um arquivo no lugar de um diretorio: MkdirAll falha e o erro tem de ser
	// explicito, nao um panic nem um banco silenciosamente vazio.
	dir := t.TempDir()
	arquivo := filepath.Join(dir, "nao-sou-pasta")
	if err := writeFile(arquivo); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlitedriver.Open(context.Background(),
		filepath.Join(arquivo, "sub", "lunna.db")); err == nil {
		t.Fatal("deveria falhar")
	}
}

func writeFile(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	return f.Close()
}
