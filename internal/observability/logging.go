// Package observability concentra logging estruturado e a coleta de metricas
// de latencia. Sem dependencia externa: log/slog da biblioteca padrao.
package observability

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// LogOptions parametriza o logger.
type LogOptions struct {
	Level string
	// File vazio escreve apenas em stderr.
	File string
	JSON bool
	// MaxSizeMB dispara a rotacao simples (renomeia para .1 e recomeca).
	MaxSizeMB int
}

// NewLogger monta o logger da aplicacao.
//
// Decisao: rotacao propria, em uma funcao de 20 linhas, em vez de uma
// dependencia de rotacao de log. O app gera poucos KB por sessao; um .1 e
// suficiente para diagnostico.
//
// Privacidade: o texto ditado NAO e logado em nivel info — apenas um prefixo
// truncado em debug (ver app.trimForLog). Log de ditado e dado sensivel.
func NewLogger(o LogOptions) (*slog.Logger, io.Closer, error) {
	var level slog.Level
	switch strings.ToLower(o.Level) {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		level = slog.LevelInfo
	}

	var w io.Writer = os.Stderr
	var closer io.Closer
	if o.File != "" {
		if err := os.MkdirAll(filepath.Dir(o.File), 0o755); err != nil {
			return nil, nil, err
		}
		if o.MaxSizeMB > 0 {
			rotateIfBig(o.File, int64(o.MaxSizeMB)<<20)
		}
		f, err := os.OpenFile(o.File, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return nil, nil, err
		}
		// O arquivo vem PRIMEIRO. O MultiWriter para no primeiro erro, e no
		// build de janela (-H windowsgui) sem console o stderr e um handle
		// invalido: com ele na frente, nada chegava ao arquivo.
		w = io.MultiWriter(f, os.Stderr)
		closer = f
	}

	opts := &slog.HandlerOptions{Level: level}
	var h slog.Handler
	if o.JSON {
		h = slog.NewJSONHandler(w, opts)
	} else {
		h = slog.NewTextHandler(w, opts)
	}
	return slog.New(h), closer, nil
}

// rotateIfBig renomeia o arquivo para "<nome>.1" quando passa do limite.
// Best-effort: falhar nao impede o app de subir.
func rotateIfBig(path string, maxBytes int64) {
	fi, err := os.Stat(path)
	if err != nil || fi.Size() < maxBytes {
		return
	}
	_ = os.Remove(path + ".1")
	_ = os.Rename(path, path+".1")
}

// Discard devolve um logger que nao escreve nada. Usado nos testes.
func Discard() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError + 1}))
}
