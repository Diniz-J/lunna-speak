package main

import (
	"context"
	"flag"
	"fmt"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/adapters/storage/sqlite"
	"github.com/Diniz-J/lunna-speak/internal/config"
	"github.com/Diniz-J/lunna-speak/internal/platform/sqlitedriver"
)

// runMigrate aplica as migrations pendentes.
//
// O app tambem migra no boot; este comando existe para o CI e para inspecionar
// um banco de usuario durante o suporte.
func runMigrate(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("migrate", flag.ExitOnError)
	dataDirFlag := fs.String("data-dir", "", "sobrescreve o diretorio de dados")
	dbFlag := fs.String("db", "", "caminho do banco (sobrepoe o da configuracao)")
	listFlag := fs.Bool("list", false, "apenas lista as migrations embutidas")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *listFlag {
		ms, err := sqlite.LoadMigrations()
		if err != nil {
			return err
		}
		for _, m := range ms {
			fmt.Printf("%04d_%s (%d bytes de SQL)\n", m.Version, m.Name, len(m.SQL))
		}
		return nil
	}

	path := *dbFlag
	if path == "" {
		dataDir, err := config.DataDir(*dataDirFlag)
		if err != nil {
			return err
		}
		store := config.NewStore(dataDir)
		loaded, _ := store.Load()
		path = config.DatabasePath(loaded.Config, dataDir)
	}

	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	// Open ja roda Migrate; chamamos de novo para relatar quantas faltavam.
	db, err := sqlitedriver.Open(ctx, path)
	if err != nil {
		return err
	}
	defer db.Close()

	pend, err := sqlite.Migrate(ctx, db)
	if err != nil {
		return err
	}
	v, _ := sqlite.SchemaVersion()
	fmt.Printf("banco: %s\nesquema: v%d\nmigrations aplicadas nesta chamada: %d\n", path, v, pend)
	return nil
}
