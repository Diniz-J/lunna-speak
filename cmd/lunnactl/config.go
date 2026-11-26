package main

import (
	"context"
	"flag"
	"fmt"

	"github.com/Diniz-J/lunna-speak/internal/config"
)

// runConfig imprime a configuracao efetiva, isto e, padroes sobrepostos pelo
// arquivo e depois pelas variaveis de ambiente LUNNA_*.
//
// Util para responder "por que o app esta usando o modelo X" sem adivinhar.
func runConfig(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("config", flag.ExitOnError)
	dataDirFlag := fs.String("data-dir", "", "sobrescreve o diretorio de dados")
	defaults := fs.Bool("defaults", false, "imprime os padroes de fabrica, ignorando arquivo e ambiente")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *defaults {
		fmt.Println(config.Default())
		return nil
	}

	dataDir, err := config.DataDir(*dataDirFlag)
	if err != nil {
		return err
	}
	store := config.NewStore(dataDir)
	loaded, err := store.Load()
	if err != nil {
		// Imprime o erro e segue com os padroes: o objetivo do comando e
		// mostrar o que o app usaria.
		fmt.Printf("// aviso: %v\n", err)
		loaded.Config = config.Default()
	}
	// NAO diz "criado": Load nao grava nada. Ausente e o estado normal de
	// quem nunca mexeu nas configuracoes, e o que o comando mostra sao os
	// padroes que o app usaria.
	if loaded.UsedDefaults {
		fmt.Printf("// arquivo: %s (ausente; abaixo estao os padroes)\n", store.Path())
	} else {
		fmt.Printf("// arquivo: %s\n", store.Path())
	}
	fmt.Println(loaded.Config)
	return nil
}
