package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"text/tabwriter"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/adapters/audio/wasapi"
	"github.com/Diniz-J/lunna-speak/internal/adapters/models"
	"github.com/Diniz-J/lunna-speak/internal/adapters/storage/sqlite"
	"github.com/Diniz-J/lunna-speak/internal/adapters/whisper"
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
	case loaded.UsedDefaults:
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
	//
	// O caminho E RESOLVIDO, nao lido cru: com whisper.binaryPath vazio o
	// motor e o que veio com a instalacao, e dizer "nao configurado" ali seria
	// mandar o usuario configurar algo que tem padrao. O diagnostico tem de
	// mostrar o caminho em que o app vai mesmo procurar.
	enginePath, errEngine := config.EnginePath(cfg)
	switch {
	case errEngine != nil:
		line("whisper-server", "ERRO", errEngine.Error())
	case enginePath == "":
		line("whisper-server", "AVISO", "caminho nao configurado (scripts/fetch-whisper-server.ps1)")
	default:
		if _, err := os.Stat(enginePath); err != nil {
			line("whisper-server", "ERRO", enginePath+" ausente (scripts/fetch-whisper-server.ps1)")
		} else {
			line("whisper-server", "OK", enginePath)
		}
	}

	checkMicrofone(ctx, cfg, line)

	// O motor e testado de verdade: sobe o processo filho, espera o /health e
	// derruba. E a unica forma honesta de responder "o whisper-server funciona
	// nesta maquina?", e o erro que aparece aqui e o mesmo que o app veria.
	checkEngine(ctx, cfg, enginePath, dataDir, line)

	return nil
}

// checkMicrofone enumera os microfones pelo mesmo adaptador que o app usa.
//
// ANTES ERA UMA LINHA FIXA: o doctor imprimia sempre
// `PENDENTE  requer o adaptador de captura (-tags malgo)`, com um TODO dizendo
// que `wasapi.Devices` nao existia. Ele passou a existir, o TODO envelheceu, e
// o resultado era pior que uma lacuna: a mensagem mandava recompilar com
// `-tags malgo`, e quem fazia isso recebia exatamente a mesma linha. Uma
// instrucao que nao muda nada e pior que nenhuma, porque consome a confianca
// de quem a seguiu.
//
// Nao precisa de arquivo por build tag aqui: o proprio adaptador ja e dividido
// (capture_malgo.go e capture_stub.go), e o stub devolve ErrNotImplemented. O
// doctor so precisa distinguir "este build nao tem captura" de "tem captura e
// algo deu errado" -- que e a distincao que faltava.
func checkMicrofone(ctx context.Context, cfg config.Config, line func(nome, veredito, detalhe string)) {
	devs, err := wasapi.New().Devices(ctx)
	switch {
	case errors.Is(err, domain.ErrNotImplemented):
		line("microfone", "PENDENTE", "este build nao inclui a captura; recompile com -tags malgo")
	case err != nil:
		line("microfone", "ERRO", domain.Hint(err))
	case len(devs) == 0:
		// Nao e erro do app: o Windows nao listou microfone nenhum.
		line("microfone", "ERRO", "nenhum dispositivo de captura encontrado")
	default:
		line("microfone", "OK", resumoDeMicrofones(devs, cfg.Audio.DeviceID))
	}
}

// resumoDeMicrofones descreve o que a captura usaria, e nao so quantos
// existem: o que interessa no diagnostico e se o dispositivo configurado esta
// presente -- um deviceId que nao existe mais (fone desconectado) e uma falha
// que so aparece ao ditar.
func resumoDeMicrofones(devs []domain.Device, configurado string) string {
	escolhido := "padrao do Windows"
	if configurado != "" {
		escolhido = "configurado nao encontrado: " + configurado
		for _, d := range devs {
			if d.ID == configurado {
				escolhido = d.Name
				break
			}
		}
	} else {
		for _, d := range devs {
			if d.IsDefault {
				escolhido = d.Name + " (padrao)"
				break
			}
		}
	}
	return fmt.Sprintf("%d dispositivo(s); em uso: %s", len(devs), escolhido)
}

func checkEngine(ctx context.Context, cfg config.Config, enginePath, dataDir string, line func(nome, veredito, detalhe string)) {
	if enginePath == "" {
		line("motor de transcricao", "PENDENTE", "sem o caminho do whisper-server nao da para testar")
		return
	}
	mgr := models.NewManager(config.ModelsDir(cfg, dataDir), false)
	der := cfg.Derive()

	sup := whisper.NewSupervisor(whisper.SupervisorOptions{
		BinaryPath:       enginePath,
		ModelPath:        mgr.Path(domain.ModelID(cfg.Model.Active)),
		ModelID:          domain.ModelID(cfg.Model.Active),
		ResolveModelPath: mgr.Path,
		Host:             cfg.Whisper.Host,
		Port:             cfg.Whisper.Port,
		Threads:          cfg.Whisper.Threads,
		BeamSize:         cfg.Whisper.BeamSize,
		GPU:              cfg.Whisper.GPU,
		Language:         cfg.Model.Language,
		StartupTimeout:   der.StartupTimeout,
		// Sem reinicio automatico no diagnostico: se morreu, queremos ver o
		// motivo, nao um processo que reaparece e esconde a falha.
		MaxRestarts: 0,
		Health: func(ctx context.Context, endpoint string) error {
			return whisper.NewClient(whisper.Options{Endpoint: endpoint, Timeout: 2 * time.Second}).Health(ctx)
		},
	})

	ectx, cancel := context.WithTimeout(ctx, der.StartupTimeout+5*time.Second)
	defer cancel()

	if err := sup.Start(ectx); err != nil {
		detalhe := domain.Hint(err)
		if detalhe == "" {
			detalhe = err.Error()
		}
		line("motor de transcricao", "ERRO", detalhe)
		return
	}
	st := sup.Status()
	line("motor de transcricao", "OK", fmt.Sprintf("subiu em %s (pid %d), /health respondeu", st.Endpoint, st.PID))

	// O Stop usa um contexto proprio: o do diagnostico pode ja ter estourado.
	_ = sup.Stop(context.Background())
}

func vereditoDe(err error) string {
	if err != nil {
		return "ERRO"
	}
	return "OK"
}
