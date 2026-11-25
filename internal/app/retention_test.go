package app_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/adapters/storage/memory"
	"github.com/Diniz-J/lunna-speak/internal/app"
	"github.com/Diniz-J/lunna-speak/internal/config"
	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// A retencao e uma PROMESSA DA INTERFACE: "Retencao (dias, 0 = para sempre)"
// aparece na tela de configuracoes e a tela inicial anuncia "guardado por N
// dias". Antes disto, os repositorios implementavam PurgeOlderThan, a porta
// documentava que ele "implementa a retencao configurada" -- e ninguem
// chamava. O usuario pedia 30 dias e o banco guardava para sempre.

func histDe(t *testing.T, idades ...time.Duration) *memory.History {
	t.Helper()
	h := memory.NewHistory()
	agora := time.Now()
	for i, d := range idades {
		if _, err := h.Append(context.Background(), domain.HistoryEntry{
			CreatedAt: agora.Add(-d),
			Text:      "ditado " + time.Duration(i).String(),
		}); err != nil {
			t.Fatalf("Append: %v", err)
		}
	}
	return h
}

func quantos(t *testing.T, h *memory.History) int {
	t.Helper()
	all, err := h.List(context.Background(), ports.HistoryQuery{Limit: 1000})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	return len(all)
}

func cfgComRetencao(dias int, ligado bool) func() config.Config {
	c := config.Default()
	c.History.RetentionDays = dias
	c.History.Enabled = ligado
	return func() config.Config { return c }
}

func semLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestRetencaoApagaSoOQuePassouDoPrazo(t *testing.T) {
	h := histDe(t, 40*24*time.Hour, 10*24*time.Hour, time.Hour)
	r := app.NewRetention(app.RetentionDeps{
		History: h, Config: cfgComRetencao(30, true), Log: semLog(),
	})

	r.Once(context.Background())

	if got := quantos(t, h); got != 2 {
		t.Errorf("deveria sobrar 2 (o de 10 dias e o de 1 hora), sobrou %d", got)
	}
}

// Zero = para sempre. E o padrao, e e o que o rotulo da tela promete.
func TestRetencaoZeroNaoApagaNada(t *testing.T) {
	h := histDe(t, 400*24*time.Hour, 10*24*time.Hour)
	r := app.NewRetention(app.RetentionDeps{
		History: h, Config: cfgComRetencao(0, true), Log: semLog(),
	})

	r.Once(context.Background())

	if got := quantos(t, h); got != 2 {
		t.Errorf("com prazo zero nada deveria ser apagado, sobrou %d de 2", got)
	}
}

// Desligar a gravacao de NOVOS ditados nao e pedir para apagar os antigos.
// Decidir isso por conta seria apagar o que o usuario nao mandou apagar.
func TestHistoricoDesligadoNaoApagaOQueJaExiste(t *testing.T) {
	h := histDe(t, 400*24*time.Hour)
	r := app.NewRetention(app.RetentionDeps{
		History: h, Config: cfgComRetencao(30, false), Log: semLog(),
	})

	r.Once(context.Background())

	if got := quantos(t, h); got != 1 {
		t.Errorf("com o historico desligado nada deveria ser apagado, sobrou %d de 1", got)
	}
}

// Varre JA na entrada, antes de esperar o primeiro tique: quem abriu o app
// depois de um mes fechado tem um mes de historico vencido, e faze-lo esperar
// seis horas para o prazo valer seria absurdo.
func TestRunVarreAntesDoPrimeiroTique(t *testing.T) {
	h := histDe(t, 400*24*time.Hour)
	r := app.NewRetention(app.RetentionDeps{
		History: h, Config: cfgComRetencao(30, true), Log: semLog(),
		Every: time.Hour, // longe o bastante para nao disparar durante o teste
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	feito := make(chan error, 1)
	go func() { feito <- r.Run(ctx) }()

	esperarAte(t, time.Second, func() bool { return quantos(t, h) == 0 })

	cancel()
	select {
	case err := <-feito:
		if err != nil {
			t.Errorf("Run deveria sair limpo, deu %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run nao terminou apos o cancelamento")
	}
}

// O app sobe no login e fica semanas aberto: varrer so no boot deixaria a
// retencao sem efeito em quem nunca reinicia.
func TestRunVarreDeNovoACadaIntervalo(t *testing.T) {
	h := histDe(t, 400*24*time.Hour)
	r := app.NewRetention(app.RetentionDeps{
		History: h, Config: cfgComRetencao(30, true), Log: semLog(),
		Every: 20 * time.Millisecond,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = r.Run(ctx) }()

	esperarAte(t, time.Second, func() bool { return quantos(t, h) == 0 })

	// Chega um ditado novo, ja vencido: o proximo tique tem de pega-lo.
	if _, err := h.Append(ctx, domain.HistoryEntry{
		CreatedAt: time.Now().Add(-400 * 24 * time.Hour), Text: "vencido",
	}); err != nil {
		t.Fatal(err)
	}
	esperarAte(t, time.Second, func() bool { return quantos(t, h) == 0 })
}

// Uma falha de limpeza nao justifica derrubar o app, e nao pode parar o laco:
// o banco pode estar travado agora e livre no proximo tique.
func TestFalhaDeBancoNaoDerrubaNemParaOLaco(t *testing.T) {
	h := &histRuim{erro: errors.New("banco travado")}
	r := app.NewRetention(app.RetentionDeps{
		History: h, Config: cfgComRetencao(30, true), Log: semLog(),
		Every: 10 * time.Millisecond,
	})

	ctx, cancel := context.WithCancel(context.Background())
	feito := make(chan error, 1)
	go func() { feito <- r.Run(ctx) }()

	// Mais de uma tentativa: o laco continuou depois do erro.
	esperarAte(t, time.Second, func() bool { return h.tentativas() >= 3 })

	cancel()
	select {
	case err := <-feito:
		if err != nil {
			t.Errorf("falha de banco nao deveria virar erro de Run: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run nao terminou apos o cancelamento")
	}
}

// histRuim falha em toda purga e conta as tentativas.
type histRuim struct {
	mu   sync.Mutex
	n    int
	erro error
}

func (h *histRuim) tentativas() int { h.mu.Lock(); defer h.mu.Unlock(); return h.n }

func (h *histRuim) PurgeOlderThan(context.Context, time.Time) (int64, error) {
	h.mu.Lock()
	h.n++
	h.mu.Unlock()
	return 0, h.erro
}
func (h *histRuim) Append(_ context.Context, e domain.HistoryEntry) (domain.HistoryEntry, error) {
	return e, nil
}
func (h *histRuim) List(context.Context, ports.HistoryQuery) ([]domain.HistoryEntry, error) {
	return nil, nil
}
func (h *histRuim) Get(context.Context, int64) (domain.HistoryEntry, error) {
	return domain.HistoryEntry{}, domain.ErrNotFound
}
func (h *histRuim) Delete(context.Context, int64) error { return nil }

// esperarAte espera a condicao virar verdadeira, ou falha o teste.
func esperarAte(t *testing.T, limite time.Duration, cond func() bool) {
	t.Helper()
	fim := time.Now().Add(limite)
	for time.Now().Before(fim) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("condicao nao foi satisfeita em %v", limite)
}
