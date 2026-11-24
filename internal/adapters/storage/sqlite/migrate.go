// Package sqlite implementa os repositorios sobre SQLite com SQL puro
// (database/sql), sem ORM e com migrations versionadas embutidas no binario.
//
// O driver NAO e importado aqui: o adaptador recebe um *sql.DB ja aberto. Isso
// mantem o pacote testavel com qualquer driver e deixa a escolha
// (modernc.org/sqlite, sem cgo) em um unico lugar:
// internal/platform/sqlitedriver.
package sqlite

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"

	"github.com/Diniz-J/lunna-speak/internal/domain"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Migration e um arquivo de migracao.
type Migration struct {
	Version int
	Name    string
	SQL     string
}

// LoadMigrations le as migrations embutidas, ordenadas por versao.
//
// Convencao de nome: "NNNN_descricao.sql", com NNNN crescente e sem lacunas.
// Lacuna ou duplicata e erro de build do desenvolvedor, nao do usuario, e
// falha no boot em vez de aplicar metade do esquema.
func LoadMigrations() ([]Migration, error) {
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return nil, domain.Wrap("sqlite.LoadMigrations", "migrations nao embutidas", err)
	}
	out := make([]Migration, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		parts := strings.SplitN(strings.TrimSuffix(e.Name(), ".sql"), "_", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("sqlite: migration com nome invalido: %s", e.Name())
		}
		v, err := strconv.Atoi(parts[0])
		if err != nil {
			return nil, fmt.Errorf("sqlite: versao invalida em %s: %w", e.Name(), err)
		}
		body, err := migrationFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, Migration{Version: v, Name: parts[1], SQL: string(body)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })

	for i, m := range out {
		if m.Version != i+1 {
			return nil, fmt.Errorf("sqlite: migrations fora de sequencia: esperado %d, encontrado %d (%s)",
				i+1, m.Version, m.Name)
		}
	}
	return out, nil
}

// SchemaVersion devolve a maior versao conhecida pelo binario.
func SchemaVersion() (int, error) {
	ms, err := LoadMigrations()
	if err != nil {
		return 0, err
	}
	if len(ms) == 0 {
		return 0, nil
	}
	return ms[len(ms)-1].Version, nil
}

// Migrate aplica as migrations pendentes.
//
// Garantias:
//   - cada migration roda dentro de UMA transacao, junto com a insercao na
//     tabela de controle: ou a migration inteira vale, ou nada vale;
//   - migrations ja aplicadas sao ignoradas (idempotente);
//   - um banco mais novo que o binario (usuario instalou versao antiga por
//     cima) e recusado com erro claro, em vez de corromper dados.
func Migrate(ctx context.Context, db *sql.DB) (applied int, err error) {
	if _, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version    INTEGER PRIMARY KEY,
			name       TEXT NOT NULL,
			applied_at TEXT NOT NULL
		)`); err != nil {
		return 0, domain.Wrap("sqlite.Migrate", "nao foi possivel criar a tabela de controle", err)
	}

	rows, err := db.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return 0, domain.Wrap("sqlite.Migrate", "nao foi possivel ler as migrations aplicadas", err)
	}
	done := map[int]bool{}
	maxDone := 0
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return 0, domain.Wrap("sqlite.Migrate", "leitura invalida da tabela de controle", err)
		}
		done[v] = true
		if v > maxDone {
			maxDone = v
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, domain.Wrap("sqlite.Migrate", "erro ao percorrer as migrations aplicadas", err)
	}
	rows.Close()

	ms, err := LoadMigrations()
	if err != nil {
		return 0, err
	}
	latest := 0
	if len(ms) > 0 {
		latest = ms[len(ms)-1].Version
	}
	if maxDone > latest {
		return 0, fmt.Errorf("sqlite: o banco esta na versao %d e este binario conhece ate %d; "+
			"atualize o lunna-speak em vez de usar uma versao mais antiga", maxDone, latest)
	}

	for _, m := range ms {
		if done[m.Version] {
			continue
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return applied, domain.Wrap("sqlite.Migrate", "nao foi possivel abrir transacao", err)
		}
		if _, err := tx.ExecContext(ctx, m.SQL); err != nil {
			_ = tx.Rollback()
			return applied, domain.Wrap("sqlite.Migrate",
				fmt.Sprintf("migration %04d_%s falhou", m.Version, m.Name), err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, datetime('now'))`,
			m.Version, m.Name); err != nil {
			_ = tx.Rollback()
			return applied, domain.Wrap("sqlite.Migrate", "nao foi possivel registrar a migration", err)
		}
		if err := tx.Commit(); err != nil {
			return applied, domain.Wrap("sqlite.Migrate", "commit da migration falhou", err)
		}
		applied++
	}
	return applied, nil
}

// Pragmas e a lista de PRAGMAs aplicados na abertura da conexao.
//
// Justificativa de cada um:
//   - journal_mode=WAL: leitura (UI listando historico) nao bloqueia escrita
//     (ciclo gravando o ditado);
//   - synchronous=NORMAL: com WAL, perde no maximo as ultimas transacoes em
//     queda de energia. Para historico de ditado isso e aceitavel e evita um
//     fsync por insercao no caminho quente;
//   - foreign_keys=ON: SQLite desliga por padrao;
//   - busy_timeout=5000: espera em vez de devolver SQLITE_BUSY na UI.
func Pragmas() []string {
	return []string{
		"PRAGMA journal_mode = WAL",
		"PRAGMA synchronous = NORMAL",
		"PRAGMA foreign_keys = ON",
		"PRAGMA busy_timeout = 5000",
	}
}

// ApplyPragmas executa os PRAGMAs na conexao.
func ApplyPragmas(ctx context.Context, db *sql.DB) error {
	for _, p := range Pragmas() {
		if _, err := db.ExecContext(ctx, p); err != nil {
			return domain.Wrap("sqlite.ApplyPragmas", "falha em "+p, err)
		}
	}
	return nil
}
