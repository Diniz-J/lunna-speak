package sqlite_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/adapters/storage/sqlite"
	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/platform/sqlitedriver"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

func openDB(t *testing.T) (ctx context.Context, hist *sqlite.HistoryRepo, dict *sqlite.DictionaryRepo) {
	t.Helper()
	ctx = context.Background()
	// Arquivo em t.TempDir() em vez de ":memory:": o cache compartilhado do
	// modernc seria o mesmo banco entre testes do pacote.
	db, err := sqlitedriver.Open(ctx, t.TempDir()+"/teste.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return ctx, sqlite.NewHistoryRepo(db), sqlite.NewDictionaryRepo(db)
}

func TestMigrationsSaoSequenciais(t *testing.T) {
	ms, err := sqlite.LoadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) == 0 {
		t.Fatal("nenhuma migration embutida")
	}
	for i, m := range ms {
		if m.Version != i+1 {
			t.Fatalf("migration %d com versao %d", i, m.Version)
		}
		if strings.TrimSpace(m.SQL) == "" {
			t.Fatalf("migration %04d_%s esta vazia", m.Version, m.Name)
		}
	}
}

func TestMigrateEhIdempotente(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir() + "/idem.db"

	db, err := sqlitedriver.Open(ctx, path) // Open ja migra
	if err != nil {
		t.Fatal(err)
	}
	n, err := sqlite.Migrate(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("segunda execucao aplicou %d migrations; deveria ser 0", n)
	}
	_ = db.Close()
}

func TestHistoricoRoundTrip(t *testing.T) {
	ctx, hist, _ := openDB(t)

	e, err := hist.Append(ctx, domain.HistoryEntry{
		Text: "rodar kubectl apply", TextRaw: "rodar cube cuttle apply",
		Mode: domain.ModePrompt, ModelID: "ggml-small",
		AudioMillis: 1500, LatencyMillis: 900, AppName: "WindowsTerminal.exe", Injected: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if e.ID == 0 {
		t.Fatal("ID nao foi atribuido")
	}

	got, err := hist.Get(ctx, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != e.Text || got.TextRaw != e.TextRaw || got.Mode != domain.ModePrompt {
		t.Fatalf("round-trip divergente: %+v", got)
	}
	if !got.Injected || got.AppName != "WindowsTerminal.exe" {
		t.Fatalf("campos perdidos: %+v", got)
	}
	if got.CreatedAt.IsZero() {
		t.Error("created_at nao foi preservado")
	}
}

func TestHistoricoGetInexistente(t *testing.T) {
	ctx, hist, _ := openDB(t)
	if _, err := hist.Get(ctx, 999); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("quer ErrNotFound, got %v", err)
	}
	if err := hist.Delete(ctx, 999); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("quer ErrNotFound, got %v", err)
	}
}

func TestHistoricoBuscaEscapaCuringas(t *testing.T) {
	ctx, hist, _ := openDB(t)
	for _, txt := range []string{"100% de cobertura", "deploy normal", "snake_case"} {
		if _, err := hist.Append(ctx, domain.HistoryEntry{Text: txt}); err != nil {
			t.Fatal(err)
		}
	}

	// "%" deve ser literal: se nao fosse escapado, casaria com tudo.
	got, err := hist.List(ctx, ports.HistoryQuery{Search: "100%"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("busca por '100%%' retornou %d linhas", len(got))
	}
	// "_" tambem deve ser literal.
	got, _ = hist.List(ctx, ports.HistoryQuery{Search: "snake_"})
	if len(got) != 1 {
		t.Fatalf("busca por 'snake_' retornou %d linhas", len(got))
	}
}

func TestHistoricoOrdemEPaginacao(t *testing.T) {
	ctx, hist, _ := openDB(t)
	base := time.Now().Add(-time.Hour)
	for i := 0; i < 5; i++ {
		if _, err := hist.Append(ctx, domain.HistoryEntry{
			Text: string(rune('a' + i)), CreatedAt: base.Add(time.Duration(i) * time.Minute),
		}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := hist.List(ctx, ports.HistoryQuery{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Text != "e" || got[1].Text != "d" {
		t.Fatalf("ordem/limite errados: %+v", got)
	}
	got, _ = hist.List(ctx, ports.HistoryQuery{Limit: 2, Offset: 2})
	if len(got) != 2 || got[0].Text != "c" {
		t.Fatalf("offset errado: %+v", got)
	}
}

func TestHistoricoRetencao(t *testing.T) {
	ctx, hist, _ := openDB(t)
	antigo := time.Now().Add(-100 * 24 * time.Hour)
	_, _ = hist.Append(ctx, domain.HistoryEntry{Text: "velho", CreatedAt: antigo})
	_, _ = hist.Append(ctx, domain.HistoryEntry{Text: "novo"})

	n, err := hist.PurgeOlderThan(ctx, time.Now().Add(-90*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("expurgou %d linhas, quer 1", n)
	}
	got, _ := hist.List(ctx, ports.HistoryQuery{})
	if len(got) != 1 || got[0].Text != "novo" {
		t.Fatalf("sobrou %+v", got)
	}
}

func TestDicionarioUpsertNaoDuplicaIgnorandoCaixa(t *testing.T) {
	ctx, _, dict := openDB(t)

	a, err := dict.Upsert(ctx, domain.Term{Term: "kubectl", Variants: []string{"cube cuttle"}, Weight: 5, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	b, err := dict.Upsert(ctx, domain.Term{Term: "Kubectl", Variants: []string{"cube city elle"}, Weight: 9, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != b.ID {
		t.Fatalf("deveria atualizar o mesmo registro: %d != %d", a.ID, b.ID)
	}
	all, _ := dict.List(ctx)
	if len(all) != 1 {
		t.Fatalf("dicionario tem %d termos", len(all))
	}
	if all[0].Weight != 9 || all[0].Variants[0] != "cube city elle" {
		t.Fatalf("atualizacao nao aplicada: %+v", all[0])
	}
}

func TestDicionarioPromptForOrdenaEOrcamenta(t *testing.T) {
	ctx, _, dict := openDB(t)
	for _, tm := range []domain.Term{
		{Term: "kubectl", Weight: 10, Enabled: true},
		{Term: "PostgreSQL", Weight: 10, Enabled: true},
		{Term: "goroutine", Weight: 1, Enabled: true},
		{Term: "desligado", Weight: 99, Enabled: false},
	} {
		if _, err := dict.Upsert(ctx, tm); err != nil {
			t.Fatal(err)
		}
	}
	p, err := dict.PromptFor(ctx, 700)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(p, "desligado") {
		t.Errorf("termo desligado entrou: %q", p)
	}
	if !strings.Contains(p, "kubectl, PostgreSQL, goroutine") {
		t.Errorf("ordem inesperada: %q", p)
	}
	if curto, _ := dict.PromptFor(ctx, 60); len(curto) > 61 {
		t.Errorf("orcamento estourado: %d", len(curto))
	}
}

func TestDicionarioBumpUsageEReplacements(t *testing.T) {
	ctx, _, dict := openDB(t)
	tm, err := dict.Upsert(ctx, domain.Term{
		Term: "Terraform", Variants: []string{"Terra Form", "terra form"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	// normalizeVariants remove a duplicata case-insensitive.
	r, err := dict.Replacements(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if r["terra form"].Term != "Terraform" {
		t.Fatalf("replacements = %v", r)
	}
	if r["terra form"].TermID != tm.ID {
		t.Fatalf("o id do termo deveria vir junto: %v", r)
	}

	if err := dict.BumpUsage(ctx, []int64{tm.ID, tm.ID}); err != nil {
		t.Fatal(err)
	}
	all, _ := dict.List(ctx)
	if all[0].UsageCount != 2 {
		t.Errorf("usage_count = %d, quer 2", all[0].UsageCount)
	}
}

func TestDicionarioRejeitaTermoVazio(t *testing.T) {
	ctx, _, dict := openDB(t)
	if _, err := dict.Upsert(ctx, domain.Term{Term: "   "}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Fatalf("quer ErrInvalidConfig, got %v", err)
	}
}
