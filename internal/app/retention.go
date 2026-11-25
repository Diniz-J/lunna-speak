package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/config"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Retention apaga do historico o que passou do prazo configurado.
//
// POR QUE ISTO EXISTE SEPARADO. `history.retentionDays` aparece na tela de
// configuracoes, rotulado "Retencao (dias, 0 = para sempre)", e a tela inicial
// chega a anunciar "guardado por N dias". Os repositorios implementam
// PurgeOlderThan e a porta documenta que ele "implementa a retencao
// configurada" -- mas ninguem chamava. O usuario pedia 30 dias, a interface
// confirmava 30 dias, e o banco guardava para sempre.
//
// Para um app cujo texto de privacidade promete que o historico fica so na
// maquina, prometer tambem um prazo e nao cumprir e pior que nao oferecer o
// ajuste.
type Retention struct {
	repo      ports.HistoryRepository
	cfg       func() config.Config
	clock     ports.Clock
	log       *slog.Logger
	intervalo time.Duration
}

// RetentionDeps sao as dependencias da varredura.
type RetentionDeps struct {
	History ports.HistoryRepository
	Config  func() config.Config
	Clock   ports.Clock
	Log     *slog.Logger
	// Every e o intervalo entre varreduras. Zero usa o padrao.
	Every time.Duration
}

// intervaloPadrao entre varreduras.
//
// Seis horas para um prazo medido em DIAS: a precisao de uma varredura a cada
// seis horas e folgada para "apagar o que tem mais de 30 dias", e o custo de
// um DELETE indexado nesse ritmo e indistinguivel de zero.
//
// Varrer mais rapido nao melhora nada -- ninguem percebe a diferenca entre
// apagar as 00:00 e as 06:00 do 31o dia. Varrer so no boot deixaria um app que
// fica semanas aberto (que e o uso esperado: ele sobe no login) sem nunca
// aplicar a retencao.
const intervaloPadrao = 6 * time.Hour

// NewRetention monta a varredura.
func NewRetention(d RetentionDeps) *Retention {
	cada := d.Every
	if cada <= 0 {
		cada = intervaloPadrao
	}
	log := d.Log
	if log == nil {
		log = slog.Default()
	}
	var clock ports.Clock = ports.SystemClock{}
	if d.Clock != nil {
		clock = d.Clock
	}
	return &Retention{repo: d.History, cfg: d.Config, clock: clock, log: log, intervalo: cada}
}

// Run varre uma vez e depois a cada intervalo, ate o ctx terminar.
//
// Varre JA na entrada, antes de esperar o primeiro tique: quem abriu o app
// depois de um mes fechado tem um mes de historico vencido, e faze-lo esperar
// seis horas para que o prazo que ele configurou valesse seria absurdo.
//
// Nunca devolve erro. Uma falha de retencao nao justifica derrubar o app, e o
// chamador trata este Run como as outras goroutines de longa duracao -- se ele
// devolvesse erro, uma falha transitoria de banco encerraria o programa.
func (r *Retention) Run(ctx context.Context) error {
	r.Once(ctx)

	t := time.NewTicker(r.intervalo)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			r.Once(ctx)
		}
	}
}

// Once executa uma varredura. Exportada para que a mudanca de configuracao
// possa forcar uma: quem acabou de baixar a retencao de 90 para 7 dias espera
// ver o efeito, nao esperar o proximo tique.
func (r *Retention) Once(ctx context.Context) {
	if r.repo == nil || r.cfg == nil {
		return
	}
	cfg := r.cfg()

	// Zero dias = guardar para sempre. E o padrao, e e o que o rotulo da tela
	// de configuracoes promete.
	dias := cfg.History.RetentionDays
	if dias <= 0 {
		return
	}
	// Historico desligado: nao ha nada entrando, e apagar o que ja existe
	// seria decidir por quem so desligou a gravacao de novos ditados.
	if !cfg.History.Enabled {
		return
	}

	corte := r.clock.Now().AddDate(0, 0, -dias)

	// Prazo proprio: a varredura e trabalho de fundo e nao pode ficar presa
	// num banco travado ate o fim do app.
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	n, err := r.repo.PurgeOlderThan(cctx, corte)
	if err != nil {
		r.log.Warn("nao foi possivel aplicar a retencao do historico",
			slog.Int("dias", dias), slog.Any("erro", err))
		return
	}
	if n > 0 {
		r.log.Info("retencao do historico aplicada",
			slog.Int("dias", dias), slog.Int64("apagados", n))
	}
}
