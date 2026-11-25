// Package memory implementa os repositorios em memoria.
//
// Serve a dois propositos: testes sem SQLite e modo "efemero" do app
// (history.enabled = false continua precisando de um repositorio valido em vez
// de nil espalhado pelo codigo).
package memory

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// History implementa ports.HistoryRepository em memoria.
type History struct {
	mu      sync.Mutex
	entries []domain.HistoryEntry
	nextID  int64
	// FailWith, quando nao nil, e devolvido por Append (testa o contrato de
	// "falha de persistencia nao invalida o ditado").
	FailWith error
}

var _ ports.HistoryRepository = (*History)(nil)

// NewHistory cria o repositorio.
func NewHistory() *History { return &History{nextID: 1} }

// Append implementa ports.HistoryRepository.
func (h *History) Append(_ context.Context, e domain.HistoryEntry) (domain.HistoryEntry, error) {
	if h.FailWith != nil {
		return domain.HistoryEntry{}, h.FailWith
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	e.ID = h.nextID
	h.nextID++
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now()
	}
	h.entries = append(h.entries, e)
	return e, nil
}

// List implementa ports.HistoryRepository.
func (h *History) List(_ context.Context, q ports.HistoryQuery) ([]domain.HistoryEntry, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	out := make([]domain.HistoryEntry, 0, len(h.entries))
	for _, e := range h.entries {
		if q.Search != "" && !strings.Contains(strings.ToLower(e.Text), strings.ToLower(q.Search)) {
			continue
		}
		if !q.Since.IsZero() && e.CreatedAt.Before(q.Since) {
			continue
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })

	if q.Offset > 0 {
		if q.Offset >= len(out) {
			return nil, nil
		}
		out = out[q.Offset:]
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 50
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// Get implementa ports.HistoryRepository.
func (h *History) Get(_ context.Context, id int64) (domain.HistoryEntry, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, e := range h.entries {
		if e.ID == id {
			return e, nil
		}
	}
	return domain.HistoryEntry{}, domain.ErrNotFound
}

// Delete implementa ports.HistoryRepository.
func (h *History) Delete(_ context.Context, id int64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, e := range h.entries {
		if e.ID == id {
			h.entries = append(h.entries[:i], h.entries[i+1:]...)
			return nil
		}
	}
	return domain.ErrNotFound
}

// PurgeOlderThan implementa ports.HistoryRepository.
func (h *History) PurgeOlderThan(_ context.Context, cutoff time.Time) (int64, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	kept := h.entries[:0]
	var removed int64
	for _, e := range h.entries {
		if e.CreatedAt.Before(cutoff) {
			removed++
			continue
		}
		kept = append(kept, e)
	}
	h.entries = kept
	return removed, nil
}

// Dictionary implementa ports.DictionaryRepository em memoria.
type Dictionary struct {
	mu     sync.Mutex
	terms  []domain.Term
	nextID int64
}

var _ ports.DictionaryRepository = (*Dictionary)(nil)

// NewDictionary cria o repositorio, opcionalmente pre-populado.
func NewDictionary(terms ...domain.Term) *Dictionary {
	d := &Dictionary{nextID: 1}
	for _, t := range terms {
		t.ID = d.nextID
		d.nextID++
		d.terms = append(d.terms, t)
	}
	return d
}

// List implementa ports.DictionaryRepository.
func (d *Dictionary) List(context.Context) ([]domain.Term, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]domain.Term, len(d.terms))
	copy(out, d.terms)
	return out, nil
}

// Upsert implementa ports.DictionaryRepository.
func (d *Dictionary) Upsert(_ context.Context, t domain.Term) (domain.Term, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if t.ID == 0 {
		t.ID = d.nextID
		d.nextID++
		d.terms = append(d.terms, t)
		return t, nil
	}
	for i := range d.terms {
		if d.terms[i].ID == t.ID {
			d.terms[i] = t
			return t, nil
		}
	}
	return domain.Term{}, domain.ErrNotFound
}

// Delete implementa ports.DictionaryRepository.
func (d *Dictionary) Delete(_ context.Context, id int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range d.terms {
		if d.terms[i].ID == id {
			d.terms = append(d.terms[:i], d.terms[i+1:]...)
			return nil
		}
	}
	return domain.ErrNotFound
}

// PromptFor implementa ports.DictionaryRepository. Deterministico: ordena por
// Weight desc, UsageCount desc e Term asc (o desempate alfabetico e o que
// garante reprodutibilidade no benchmark).
func (d *Dictionary) PromptFor(_ context.Context, budget int) (string, error) {
	d.mu.Lock()
	terms := make([]domain.Term, 0, len(d.terms))
	for _, t := range d.terms {
		if t.Enabled {
			terms = append(terms, t)
		}
	}
	d.mu.Unlock()

	sort.Slice(terms, func(i, j int) bool {
		if terms[i].Weight != terms[j].Weight {
			return terms[i].Weight > terms[j].Weight
		}
		if terms[i].UsageCount != terms[j].UsageCount {
			return terms[i].UsageCount > terms[j].UsageCount
		}
		// Desempate alfabetico ignorando caixa, igual ao COLLATE NOCASE do
		// SQLite: os dois repositorios tem de produzir o MESMO
		// initial_prompt, senao o benchmark compararia coisas diferentes.
		return noCaseKey(terms[i].Term) < noCaseKey(terms[j].Term)
	})
	return BuildPrompt(terms, budget), nil
}

// noCaseKey reproduz a ordenacao do COLLATE NOCASE do SQLite: dobra APENAS
// A-Z ASCII e compara byte a byte. strings.ToLower dobraria tambem letras
// acentuadas e divergiria do SQLite em termos como "São" vs "SAO", quebrando a
// igualdade de initial_prompt entre os dois repositorios exigida pelo benchmark.
func noCaseKey(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}

// Replacements implementa ports.DictionaryRepository.
func (d *Dictionary) Replacements(context.Context) (map[string]domain.Replacement, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := map[string]domain.Replacement{}
	for _, t := range d.terms {
		if !t.Enabled {
			continue
		}
		for _, v := range t.Variants {
			out[strings.ToLower(v)] = domain.Replacement{TermID: t.ID, Term: t.Term}
		}
	}
	return out, nil
}

// BumpUsage implementa ports.DictionaryRepository.
func (d *Dictionary) BumpUsage(_ context.Context, ids []int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, id := range ids {
		for i := range d.terms {
			if d.terms[i].ID == id {
				d.terms[i].UsageCount++
			}
		}
	}
	return nil
}

// BuildPrompt monta o initial_prompt a partir de termos ja ordenados,
// respeitando o orcamento de caracteres.
//
// Formato escolhido: uma frase declarativa em pt-BR seguida da lista de
// termos. O whisper trata o initial_prompt como contexto anterior, nao como
// instrucao; uma frase em portugues tambem reforca o idioma de saida.
func BuildPrompt(terms []domain.Term, budget int) string {
	if len(terms) == 0 || budget <= 0 {
		return ""
	}
	const prefix = "Transcricao tecnica em portugues do Brasil. Termos: "
	if len(prefix) >= budget {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(prefix)
	for i, t := range terms {
		add := t.Term
		if i > 0 {
			add = ", " + add
		}
		if sb.Len()+len(add)+1 > budget {
			break
		}
		sb.WriteString(add)
	}
	sb.WriteString(".")
	return sb.String()
}
