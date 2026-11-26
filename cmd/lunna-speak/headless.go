//go:build !wails

package main

import (
	"context"
	"log/slog"

	"github.com/Diniz-J/lunna-speak/internal/bootstrap"
)

// runApp roda o nucleo SEM janela.
//
// Esta e a versao usada quando a tag `wails` NAO esta ativa: desenvolvimento,
// CI e depuracao do pipeline. A versao com janela esta em main_wails.go, com a
// tag inversa, e expoe a mesma funcao -- e assim que o main.go escolhe entre
// as duas sem conhecer nenhuma das duas.
//
// Concorrencia: quatro goroutines com ciclo de vida amarrado ao mesmo ctx —
// o bombeamento de mensagens do Win32 (atalhos), o orquestrador, o dreno de
// eventos e a retencao do historico. A primeira que falhar termina o programa;
// nenhuma delas tem permissao de vazar depois do cancelamento.
//
// O canal de chamados e ignorado: sem janela, nao ha o que mostrar quando o
// app e aberto de novo.
func runApp(ctx context.Context, a *bootstrap.App, _ <-chan struct{}) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	errs := make(chan error, 4)

	go func() { errs <- a.Hotkeys.Run(ctx) }()

	if err := a.RegisterHotkeys(ctx); err != nil {
		// Conflito de atalho nao derruba o app: o usuario pode ditar pela UI
		// e trocar a combinacao nas configuracoes.
		a.Logger.Warn("nenhum atalho ativo", slog.Any("erro", err))
	}

	go func() { errs <- a.Orchestrator.Run(ctx) }()

	// Retencao do historico: varre na entrada e a cada seis horas. Nunca
	// devolve erro -- uma falha de limpeza nao justifica derrubar o app.
	go func() { errs <- a.Retention.Run(ctx) }()

	// Dreno dos eventos: no modo headless eles viram log; com a UI, viram
	// chamadas de runtime.EventsEmit do Wails (ver main_wails.go).
	go func() { errs <- drainEvents(ctx, a) }()

	a.Logger.Info("lunna-speak em execucao (headless); Ctrl+C para sair",
		slog.String("atalho", a.Store.Current().Hotkeys.Dictate))

	select {
	case <-ctx.Done():
		return nil
	case err := <-errs:
		return err
	}
}

// drainEvents consome o Bus e registra em log. Serve de referencia do contrato
// para a ponte da UI.
func drainEvents(ctx context.Context, a *bootstrap.App) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-a.Bus.Notify():
			for _, ev := range a.Bus.Drain() {
				a.Logger.Debug("evento", slog.String("tipo", ev.Type), slog.Uint64("seq", ev.Seq))
			}
		}
	}
}
