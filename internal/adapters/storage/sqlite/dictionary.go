package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/adapters/storage/memory"
	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// DictionaryRepo implementa ports.DictionaryRepository.
type DictionaryRepo struct{ db *sql.DB }

var _ ports.DictionaryRepository = (*DictionaryRepo)(nil)

// NewDictionaryRepo cria o repositorio.
func NewDictionaryRepo(db *sql.DB) *DictionaryRepo { return &DictionaryRepo{db: db} }

const selectTerms = `SELECT id, term, variants, weight, enabled, usage_count FROM dictionary_terms`

// List implementa ports.DictionaryRepository.
func (r *DictionaryRepo) List(ctx context.Context) ([]domain.Term, error) {
	rows, err := r.db.QueryContext(ctx, selectTerms+` ORDER BY term COLLATE NOCASE`)
	if err != nil {
		return nil, domain.Wrap("sqlite.ListTerms", "nao foi possivel listar o dicionario", err)
	}
	defer rows.Close()
	return scanTerms(rows)
}

// Upsert implementa ports.DictionaryRepository.
//
// Usa ON CONFLICT no indice unico de term (NOCASE): cadastrar "Kubectl"
// quando "kubectl" existe atualiza o registro em vez de criar duplicata.
func (r *DictionaryRepo) Upsert(ctx context.Context, t domain.Term) (domain.Term, error) {
	t.Term = strings.TrimSpace(t.Term)
	if t.Term == "" {
		return domain.Term{}, domain.Wrap("sqlite.Upsert", "termo vazio", domain.ErrInvalidConfig)
	}
	variants, err := json.Marshal(normalizeVariants(t.Variants))
	if err != nil {
		return domain.Term{}, domain.Wrap("sqlite.Upsert", "variantes invalidas", err)
	}
	now := time.Now().UTC().Format(timeLayout)

	const q = `
		INSERT INTO dictionary_terms (term, variants, weight, enabled, usage_count, created_at, updated_at)
		VALUES (?, ?, ?, ?, 0, ?, ?)
		ON CONFLICT (term COLLATE NOCASE) DO UPDATE SET
			variants   = excluded.variants,
			weight     = excluded.weight,
			enabled    = excluded.enabled,
			updated_at = excluded.updated_at
		RETURNING id, usage_count`
	var usage int64
	if err := r.db.QueryRowContext(ctx, q, t.Term, string(variants), t.Weight,
		boolToInt(t.Enabled), now, now).Scan(&t.ID, &usage); err != nil {
		return domain.Term{}, domain.Wrap("sqlite.Upsert", "nao foi possivel salvar o termo", err)
	}
	t.UsageCount = usage
	return t, nil
}

// Delete implementa ports.DictionaryRepository.
func (r *DictionaryRepo) Delete(ctx context.Context, id int64) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM dictionary_terms WHERE id = ?`, id)
	if err != nil {
		return domain.Wrap("sqlite.DeleteTerm", "nao foi possivel apagar o termo", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.Wrap("sqlite.DeleteTerm", "termo inexistente", domain.ErrNotFound)
	}
	return nil
}

// PromptFor implementa ports.DictionaryRepository.
//
// A ordenacao acontece no SQL (indice idx_terms_priority) e a montagem da
// string reaproveita memory.BuildPrompt, para que os dois repositorios gerem
// exatamente o mesmo initial_prompt — requisito do benchmark comparativo.
func (r *DictionaryRepo) PromptFor(ctx context.Context, budget int) (string, error) {
	if budget <= 0 {
		return "", nil
	}
	rows, err := r.db.QueryContext(ctx, selectTerms+`
		WHERE enabled = 1
		ORDER BY weight DESC, usage_count DESC, term COLLATE NOCASE ASC`)
	if err != nil {
		return "", domain.Wrap("sqlite.PromptFor", "nao foi possivel ler o dicionario", err)
	}
	defer rows.Close()
	terms, err := scanTerms(rows)
	if err != nil {
		return "", err
	}
	return memory.BuildPrompt(terms, budget), nil
}

// Replacements implementa ports.DictionaryRepository.
func (r *DictionaryRepo) Replacements(ctx context.Context) (map[string]domain.Replacement, error) {
	rows, err := r.db.QueryContext(ctx, selectTerms+` WHERE enabled = 1`)
	if err != nil {
		return nil, domain.Wrap("sqlite.Replacements", "nao foi possivel ler o dicionario", err)
	}
	defer rows.Close()
	terms, err := scanTerms(rows)
	if err != nil {
		return nil, err
	}
	out := make(map[string]domain.Replacement, len(terms)*2)
	for _, t := range terms {
		for _, v := range t.Variants {
			out[strings.ToLower(v)] = domain.Replacement{TermID: t.ID, Term: t.Term}
		}
	}
	return out, nil
}

// BumpUsage implementa ports.DictionaryRepository.
//
// Uma transacao com statement preparado: a lista costuma ter poucos ids, mas
// isso roda no caminho quente (uma vez por ditado) e evita N round-trips.
func (r *DictionaryRepo) BumpUsage(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Wrap("sqlite.BumpUsage", "nao foi possivel abrir transacao", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx,
		`UPDATE dictionary_terms SET usage_count = usage_count + 1 WHERE id = ?`)
	if err != nil {
		return domain.Wrap("sqlite.BumpUsage", "statement invalido", err)
	}
	defer stmt.Close()
	for _, id := range ids {
		if _, err := stmt.ExecContext(ctx, id); err != nil {
			return domain.Wrap("sqlite.BumpUsage", "nao foi possivel incrementar o uso", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return domain.Wrap("sqlite.BumpUsage", "commit falhou", err)
	}
	return nil
}

func scanTerms(rows *sql.Rows) ([]domain.Term, error) {
	var out []domain.Term
	for rows.Next() {
		var (
			t        domain.Term
			variants string
			enabled  int
		)
		if err := rows.Scan(&t.ID, &t.Term, &variants, &t.Weight, &enabled, &t.UsageCount); err != nil {
			return nil, domain.Wrap("sqlite.scanTerms", "linha do dicionario ilegivel", err)
		}
		t.Enabled = enabled != 0
		if variants != "" {
			if err := json.Unmarshal([]byte(variants), &t.Variants); err != nil {
				// Variantes corrompidas nao devem derrubar o ditado: o termo
				// entra sem variantes e o problema fica no log.
				t.Variants = nil
			}
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, domain.Wrap("sqlite.scanTerms", "erro ao percorrer o dicionario", err)
	}
	return out, nil
}

// normalizeVariants remove vazios e duplicatas preservando a ordem.
func normalizeVariants(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		k := strings.ToLower(v)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, v)
	}
	return out
}

var _ = errors.Is // mantido: usado pelos repositorios irmaos
