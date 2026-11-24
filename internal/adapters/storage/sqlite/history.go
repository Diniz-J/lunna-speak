package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// HistoryRepo implementa ports.HistoryRepository.
type HistoryRepo struct{ db *sql.DB }

var _ ports.HistoryRepository = (*HistoryRepo)(nil)

// NewHistoryRepo cria o repositorio sobre uma conexao ja migrada.
func NewHistoryRepo(db *sql.DB) *HistoryRepo { return &HistoryRepo{db: db} }

const timeLayout = time.RFC3339Nano

// Append implementa ports.HistoryRepository.
func (r *HistoryRepo) Append(ctx context.Context, e domain.HistoryEntry) (domain.HistoryEntry, error) {
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now()
	}
	if e.Mode == "" {
		e.Mode = domain.ModeProse
	}
	if e.Language == "" {
		e.Language = "pt"
	}

	const q = `
		INSERT INTO dictation_history
			(created_at, text, text_raw, language, mode, model_id, audio_ms, latency_ms, app_name, injected)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	res, err := r.db.ExecContext(ctx, q,
		e.CreatedAt.UTC().Format(timeLayout), e.Text, e.TextRaw, e.Language, string(e.Mode),
		e.ModelID, e.AudioMillis, e.LatencyMillis, e.AppName, boolToInt(e.Injected))
	if err != nil {
		return domain.HistoryEntry{}, domain.Wrap("sqlite.Append", "nao foi possivel gravar o historico", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.HistoryEntry{}, domain.Wrap("sqlite.Append", "id da insercao indisponivel", err)
	}
	e.ID = id
	return e, nil
}

// List implementa ports.HistoryRepository.
//
// A query e montada com placeholders; o filtro de busca usa LIKE com escape
// manual dos curingas para que um "%" digitado pelo usuario seja literal.
func (r *HistoryRepo) List(ctx context.Context, q ports.HistoryQuery) ([]domain.HistoryEntry, error) {
	var (
		where []string
		args  []any
	)
	if s := strings.TrimSpace(q.Search); s != "" {
		where = append(where, `text LIKE ? ESCAPE '\'`)
		args = append(args, "%"+escapeLike(s)+"%")
	}
	if !q.Since.IsZero() {
		where = append(where, `created_at >= ?`)
		args = append(args, q.Since.UTC().Format(timeLayout))
	}

	sb := strings.Builder{}
	sb.WriteString(`SELECT id, created_at, text, text_raw, language, mode, model_id,
	                       audio_ms, latency_ms, app_name, injected
	                FROM dictation_history`)
	if len(where) > 0 {
		sb.WriteString(" WHERE " + strings.Join(where, " AND "))
	}
	sb.WriteString(" ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?")

	limit := q.Limit
	if limit <= 0 {
		limit = 50
	}
	args = append(args, limit, max(q.Offset, 0))

	rows, err := r.db.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return nil, domain.Wrap("sqlite.List", "nao foi possivel listar o historico", err)
	}
	defer rows.Close()

	var out []domain.HistoryEntry
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, domain.Wrap("sqlite.List", "erro ao percorrer o historico", err)
	}
	return out, nil
}

// Get implementa ports.HistoryRepository.
func (r *HistoryRepo) Get(ctx context.Context, id int64) (domain.HistoryEntry, error) {
	const q = `SELECT id, created_at, text, text_raw, language, mode, model_id,
	                  audio_ms, latency_ms, app_name, injected
	           FROM dictation_history WHERE id = ?`
	e, err := scanEntry(r.db.QueryRowContext(ctx, q, id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.HistoryEntry{}, domain.Wrap("sqlite.Get", "entrada inexistente", domain.ErrNotFound)
	}
	return e, err
}

// Delete implementa ports.HistoryRepository.
func (r *HistoryRepo) Delete(ctx context.Context, id int64) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM dictation_history WHERE id = ?`, id)
	if err != nil {
		return domain.Wrap("sqlite.Delete", "nao foi possivel apagar a entrada", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return domain.Wrap("sqlite.Delete", "resultado da exclusao indisponivel", err)
	}
	if n == 0 {
		return domain.Wrap("sqlite.Delete", "entrada inexistente", domain.ErrNotFound)
	}
	return nil
}

// PurgeOlderThan implementa ports.HistoryRepository.
func (r *HistoryRepo) PurgeOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx,
		`DELETE FROM dictation_history WHERE created_at < ?`, cutoff.UTC().Format(timeLayout))
	if err != nil {
		return 0, domain.Wrap("sqlite.Purge", "nao foi possivel aplicar a retencao", err)
	}
	return res.RowsAffected()
}

// scanner abstrai *sql.Row e *sql.Rows para reaproveitar o scan.
type scanner interface{ Scan(dest ...any) error }

func scanEntry(s scanner) (domain.HistoryEntry, error) {
	var (
		e        domain.HistoryEntry
		created  string
		mode     string
		injected int
	)
	if err := s.Scan(&e.ID, &created, &e.Text, &e.TextRaw, &e.Language, &mode,
		&e.ModelID, &e.AudioMillis, &e.LatencyMillis, &e.AppName, &injected); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return e, err
		}
		return e, domain.Wrap("sqlite.scanEntry", "linha do historico ilegivel", err)
	}
	t, err := time.Parse(timeLayout, created)
	if err != nil {
		// Timestamp invalido no banco nao deve derrubar a listagem: perde-se a
		// data daquela linha, nao a tela de historico.
		t = time.Time{}
	}
	e.CreatedAt = t
	e.Mode = domain.Mode(mode)
	e.Injected = injected != 0
	return e, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// escapeLike neutraliza os curingas do LIKE usando '\' como escape.
func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "%", `\%`)
	s = strings.ReplaceAll(s, "_", `\_`)
	return s
}
