// Command lunnactl e a ferramenta de linha de comando do lunna-speak.
//
// Existe porque diagnostico e benchmark nao devem depender da UI: em uma
// maquina com problema de microfone, de modelo ou de motor, o caminho mais
// curto para saber o que esta errado e um comando que imprime fatos.
//
// Subcomandos:
//
//	doctor    verifica configuracao, banco, modelos, motor e dispositivos
//	config    imprime a configuracao efetiva (padroes + arquivo + ambiente)
//	migrate   aplica as migrations do banco e imprime a versao
//	model     list | ensure <id> | verify <id> | remove <id>
//	bench     roda o conjunto de benchmark (ver docs/BENCHMARK.md)
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

var (
	version = "dev"
	commit  = "none"
)

// command e um subcomando do lunnactl.
type command struct {
	name  string
	short string
	run   func(ctx context.Context, args []string) error
}

func commands() []command {
	return []command{
		{"doctor", "verifica o ambiente e imprime um relatorio", runDoctor},
		{"config", "imprime a configuracao efetiva", runConfig},
		{"migrate", "aplica as migrations do banco", runMigrate},
		{"model", "list | ensure <id> | verify <id> | remove <id>", runModel},
		{"bench", "mede latencia e WER (ver docs/BENCHMARK.md)", runBench},
	}
}

func main() {
	flag.Usage = usage
	flag.Parse()

	args := flag.Args()
	if len(args) == 0 {
		usage()
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	for _, c := range commands() {
		if c.name == args[0] {
			if err := c.run(ctx, args[1:]); err != nil {
				if errors.Is(err, context.Canceled) {
					os.Exit(130)
				}
				fmt.Fprintf(os.Stderr, "lunnactl %s: %v\n", c.name, err)
				os.Exit(1)
			}
			return
		}
	}
	fmt.Fprintf(os.Stderr, "lunnactl: subcomando desconhecido %q\n\n", args[0])
	usage()
	os.Exit(2)
}

func usage() {
	fmt.Fprintf(os.Stderr, "lunnactl %s (%s)\n\nUso: lunnactl <subcomando> [opcoes]\n\n", version, commit)
	for _, c := range commands() {
		fmt.Fprintf(os.Stderr, "  %-9s %s\n", c.name, c.short)
	}
	fmt.Fprintln(os.Stderr, "\nUse 'lunnactl <subcomando> -h' para as opcoes de cada um.")
}
