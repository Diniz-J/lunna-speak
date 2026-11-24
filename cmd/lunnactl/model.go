package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"text/tabwriter"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/adapters/models"
	"github.com/Diniz-J/lunna-speak/internal/config"
	"github.com/Diniz-J/lunna-speak/internal/domain"
)

// runModel implementa "lunnactl model <acao>".
func runModel(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("uso: lunnactl model list | ensure <id> | verify <id> | remove <id>")
	}
	// A acao vem primeiro e as flags depois ("model ensure <id> -data-dir X"),
	// porque o flag.FlagSet para de parsear no primeiro argumento posicional.
	acao := args[0]
	fs := flag.NewFlagSet("model "+acao, flag.ExitOnError)
	dataDirFlag := fs.String("data-dir", "", "sobrescreve o diretorio de dados")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	rest := append([]string{acao}, fs.Args()...)

	dataDir, err := config.DataDir(*dataDirFlag)
	if err != nil {
		return err
	}
	store := config.NewStore(dataDir)
	loaded, _ := store.Load()
	cfg := loaded.Config
	if cfg.Version == 0 {
		cfg = config.Default()
	}
	mgr := models.NewManager(config.ModelsDir(cfg, dataDir), cfg.Model.AllowDownload)

	switch rest[0] {
	case "list":
		states, err := mgr.States(ctx)
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		defer w.Flush()
		fmt.Fprintln(w, "ID\tSTATUS\tTAMANHO\tSHA-256 NO CATALOGO\tCAMINHO")
		for _, st := range states {
			sha := "pendente"
			if st.Info.SHA256 != "" {
				sha = st.Info.SHA256[:12] + "..."
			}
			fmt.Fprintf(w, "%s\t%s\t%.1f MB\t%s\t%s\n",
				st.Info.ID, st.Status, float64(st.Info.SizeBytes)/(1<<20), sha, st.Path)
		}
		return nil

	case "ensure":
		if len(rest) < 2 {
			return fmt.Errorf("uso: lunnactl model ensure <id>")
		}
		var ultimo int64
		path, err := mgr.Ensure(ctx, domain.ModelID(rest[1]), func(p domain.DownloadProgress) {
			// Reporta por linha, nao por carriage return: a saida pode ir para
			// um log de CI.
			if p.BytesDone-ultimo < 32<<20 && !p.Verifying {
				return
			}
			ultimo = p.BytesDone
			fase := "baixando"
			if p.Verifying {
				fase = "verificando"
			}
			fmt.Printf("%s %.0f%% (%.1f/%.1f MB)\n", fase,
				100*float64(p.BytesDone)/float64(max64(p.BytesTotal, 1)),
				float64(p.BytesDone)/(1<<20), float64(p.BytesTotal)/(1<<20))
		})
		if err != nil {
			return err
		}
		fmt.Printf("pronto: %s\n", path)
		return nil

	case "verify":
		if len(rest) < 2 {
			return fmt.Errorf("uso: lunnactl model verify <id>")
		}
		vctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		if err := mgr.Verify(vctx, domain.ModelID(rest[1])); err != nil {
			return err
		}
		fmt.Println("SHA-256 confere")
		return nil

	case "remove":
		if len(rest) < 2 {
			return fmt.Errorf("uso: lunnactl model remove <id>")
		}
		rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if err := mgr.Remove(rctx, domain.ModelID(rest[1])); err != nil {
			return err
		}
		fmt.Println("removido")
		return nil

	default:
		return fmt.Errorf("acao desconhecida: %s", rest[0])
	}
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
