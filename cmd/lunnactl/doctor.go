package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"text/tabwriter"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/adapters/models"
	"github.com/Diniz-J/lunna-speak/internal/adapters/storage/sqlite"
	"github.com/Diniz-J/lunna-speak/internal/config"
	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/platform/sqlitedriver"
)

// runDoctor imprime um relatorio do ambiente.
//
// Cada linha e um fato verificavel, com veredito OK / AVISO / ERRO. Nenhuma
// verificacao aborta as seguintes: o valor de um diagnostico esta em mostrar
// tudo de uma vez.
func runDoctor(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ExitOnError)
	dataDirFlag := fs.String("data-dir", "", "sobrescreve o diretorio de dados")
	if err := fs.Parse(args); err != nil {
		return err
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	defer w.Flush()
	line := func(nome, veredito, detalhe string) {
		fmt.Fprintf(w, "%s\t%s\t%s\n", nome, veredito, detalhe)
	}

	fmt.Printf("lunnactl doctor — %s (%s)\n\n", version, commit)
	fmt.Fprintln(w, "VERIFICACAO\tSTATUS\tDETALHE")

	dataDir, err := config.DataDir(*dataDirFlag)
	if err != nil {
		line("diretorio de dados", "ERRO", err.Error())
		return nil
	}
	line("diretorio de dados", "OK", dataDir)

	store := config.NewStore(dataDir)
	loaded, err := store.Load()
	switch {
	case err != nil:
		line("configuracao", "ERRO", err.Error())
	case loaded.Created:
		line("configuracao", "AVISO", "arquivo ausente; usando padroes ("+store.Path()+")")
	default:
		line("configuracao", "OK", store.Path())
	}
	cfg := loaded.Config
	if cfg.Version == 0 {
		cfg = config.Default()
	}

	line("atalho de ditado", vereditoDe(config.ValidateCombo(cfg.Hotkeys.Dictate)), cfg.Hotkeys.Dictate)

	// Banco: abrir aplica PRAGMAs e migrations.
	dbPath := config.DatabasePath(cfg, dataDir)
	dbCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	db, err := sqlitedriver.Open(dbCtx, dbPath)
	if err != nil {
		line("banco de dados", "ERRO", err.Error())
	} else {
		defer db.Close()
		v, _ := sqlite.SchemaVersion()
		line("banco de dados", "OK", fmt.Sprintf("%s (esquema v%d)", dbPath, v))
	}

	// Modelos.
	mgr := models.NewManager(config.ModelsDir(cfg, dataDir), cfg.Model.AllowDownload)
	states, err := mgr.States(ctx)
	if err != nil {
		line("modelos", "ERRO", err.Error())
	} else {
		for _, st := range states {
			veredito := "AVISO"
			if st.Status == domain.ModelStatusReady {
				veredito = "OK"
			} else if st.Status == domain.ModelStatusCorrupt {
				veredito = "ERRO"
			}
			ativo := ""
			if string(st.Info.ID) == cfg.Model.Active {
				ativo = " (ativo)"
			}
			line("modelo "+string(st.Info.ID), veredito, string(st.Status)+ativo)
		}
	}

	// Binario do whisper-server.
	if cfg.Whisper.BinaryPath == "" {
		line("whisper-server", "AVISO", "caminho nao configurado (scripts/fetch-whisper-server.ps1)")
	} else if _, err := os.Stat(cfg.Whisper.BinaryPath); err != nil {
		line("whisper-server", "ERRO", cfg.Whisper.BinaryPath+" ausente")
	} else {
		line("whisper-server", "OK", cfg.Whisper.BinaryPath)
	}

	// TODO(impl): microfone (wasapi.Devices) e saude do motor (Supervisor.Start
	// + Health). Dependem dos adaptadores de plataforma; enquanto nao existem,
	// o doctor reporta explicitamente que nao verificou, em vez de dar OK falso.
	line("microfone", "PENDENTE", "requer o adaptador de captura (-tags malgo)")
	line("motor de transcricao", "PENDENTE", "requer o supervisor do whisper-server")

	return nil
}

func vereditoDe(err error) string {
	if err != nil {
		return "ERRO"
	}
	return "OK"
}
