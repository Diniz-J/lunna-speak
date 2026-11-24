// Package sqlitedriver registra o driver SQLite usado pelo app.
//
// Este e o UNICO lugar do projeto que conhece o driver concreto. Os
// repositorios recebem um *sql.DB e nada mais, o que permite trocar de driver
// (ou usar outro banco) sem tocar em regra de negocio.
//
// Escolha: modernc.org/sqlite (SQLite transpilado para Go puro), porque o
// projeto evita cgo no modulo principal — ver docs/DECISOES.md, ADR-005.
package sqlitedriver

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"

	"github.com/Diniz-J/lunna-speak/internal/adapters/storage/sqlite"
	"github.com/Diniz-J/lunna-speak/internal/domain"
)

// Name e o nome registrado do driver.
const Name = "sqlite"

// Open abre (ou cria) o banco no caminho dado, aplica os PRAGMAs e roda as
// migrations pendentes.
//
// path "" ou ":memory:" abre um banco em memoria — usado pelos testes.
func Open(ctx context.Context, path string) (*sql.DB, error) {
	dsn := path
	switch path {
	case "", ":memory:":
		// O "cache=shared" mantem o mesmo banco entre as conexoes do pool;
		// sem isso cada conexao veria um banco vazio diferente.
		dsn = "file::memory:?cache=shared"
	default:
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, domain.Wrap("sqlitedriver.Open", "nao foi possivel criar o diretorio do banco", err)
		}
		// Caminho simples, nao URI "file:". Montar um URI exigiria escapar o
		// caminho, e url.PathEscape converte as barras em %2F — o que o SQLite
		// percent-decodifica por acaso no Linux, mas estraga um caminho do
		// Windows como C:\Users\... porque o "C:" passa a ser lido como
		// autoridade do URI. Os PRAGMAs que um URI carregaria ja sao aplicados
		// por sqlite.ApplyPragmas, logo abaixo.
		dsn = filepath.Clean(path)
	}

	db, err := sql.Open(Name, dsn)
	if err != nil {
		return nil, domain.Wrap("sqlitedriver.Open", "nao foi possivel abrir o banco", err)
	}
	// SQLite escreve melhor com um unico escritor; o pool grande so geraria
	// SQLITE_BUSY. Leituras concorrentes seguem funcionando via WAL.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, domain.Wrap("sqlitedriver.Open", "o banco nao respondeu", err)
	}
	if err := sqlite.ApplyPragmas(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	if _, err := sqlite.Migrate(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// MustOpenMemory abre um banco em memoria e entra em panico em caso de erro.
// Uso restrito a testes; o codigo de producao usa Open.
func MustOpenMemory(ctx context.Context) *sql.DB {
	db, err := Open(ctx, ":memory:")
	if err != nil {
		panic(fmt.Sprintf("sqlitedriver.MustOpenMemory: %v", err))
	}
	return db
}
