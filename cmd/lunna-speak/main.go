// Command lunna-speak e o aplicativo de ditado por voz.
//
// Este arquivo e o ponto de entrada SEM Wails: monta o grafo de dependencias,
// registra os atalhos e roda o orquestrador em modo headless. Serve para
// desenvolver e depurar o pipeline sem a UI, e e o que mantem
// `go build ./...` funcionando sem o toolchain do Wails (ver
// docs/DECISOES.md, ADR-001).
//
// A UI entra em main_wails.go, atras da tag de build `wails`. As tags
// `desktop,production` sao exigencia do proprio Wails (ADR-013):
//
//	go build -tags desktop,production,wails ./cmd/lunna-speak   # app com janela
//	go build ./cmd/lunna-speak                                  # nucleo headless
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/Diniz-J/lunna-speak/internal/adapters/instancia"
	"github.com/Diniz-J/lunna-speak/internal/bootstrap"
	"github.com/Diniz-J/lunna-speak/internal/domain"
)

// Preenchidos no link time pelo script de build:
//
//	-ldflags "-X main.version=1.2.3 -X main.commit=abc1234"
var (
	version = "dev"
	commit  = "none"
)

func main() {
	if err := run(); err != nil {
		// Erro sai por stderr e codigo 1; nada de panic na borda do programa.
		fmt.Fprintf(os.Stderr, "lunna-speak: %v\n", err)
		if h := domain.Hint(err); h != "" {
			fmt.Fprintf(os.Stderr, "  %s\n", h)
		}
		os.Exit(1)
	}
}

func run() error {
	var (
		showVersion = flag.Bool("version", false, "imprime a versao e sai")
		dataDir     = flag.String("data-dir", "", "sobrescreve o diretorio de dados")
		fakeAudio   = flag.Bool("fake-audio", false, "usa captura sintetica em vez do microfone")
	)
	flag.Parse()

	if *showVersion {
		fmt.Printf("lunna-speak %s (%s)\n", version, commit)
		return nil
	}

	// ANTES do bootstrap, que sobe o motor: a segunda abertura tem de sair sem
	// carregar o modelo. `Local\` limita a trava a sessao do usuario.
	trava, err := instancia.Adquirir(`Local\lunna-speak`)
	if errors.Is(err, instancia.ErrJaAberta) {
		fmt.Fprintf(os.Stderr, "lunna-speak: %v\n", err)
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = trava.Fechar() }()

	// SIGINT/SIGTERM derrubam o contexto; tudo o que bloqueia observa ctx.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	a, err := bootstrap.Build(ctx, bootstrap.Options{
		Version: version, Commit: commit,
		DataDirOverride: *dataDir, UseFakeAudio: *fakeAudio, StartEngine: true,
	})
	if err != nil {
		return err
	}
	defer a.Close()

	// runApp tem duas implementacoes, escolhidas pela tag `wails`:
	// headless.go (sem janela) e main_wails.go (com janela).
	return runApp(ctx, a, trava.Chamados())
}
