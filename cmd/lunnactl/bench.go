package main

import (
	"context"
	"flag"
	"fmt"

	"github.com/Diniz-J/lunna-speak/internal/domain"
)

// runBench roda o conjunto de benchmark descrito em docs/BENCHMARK.md.
//
// Desenho (TODO(impl)):
//
//  1. carrega o manifesto do conjunto (testdata/bench/manifest.json): para
//     cada item, um WAV 16 kHz mono e a transcricao de referencia em pt-BR;
//  2. para cada combinacao de (modelo, GPU on/off, threads, dicionario on/off):
//     sobe o whisper-server com essa configuracao, alimenta cada WAV pelo
//     adaptador fake de captura (que entrega os frames no ritmo real, para
//     medir o pipeline inteiro, nao so a inferencia) e coleta as metricas;
//  3. calcula WER global e WER restrito ao vocabulario tecnico, mediana do
//     fator de tempo real e p50/p95 da latencia ponta a ponta;
//  4. grava em benchmark_runs e imprime uma tabela comparativa.
//
// A latencia medida aqui NAO inclui o tempo de deteccao do release do atalho
// (~15 ms de polling) nem a espera de restauracao do clipboard (~150 ms): esses
// dois sao constantes conhecidas, somadas no relatorio final. Ver
// docs/BENCHMARK.md para o orcamento completo.
func runBench(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("bench", flag.ExitOnError)
	dataset := fs.String("dataset", "testdata/bench/manifest.json", "manifesto do conjunto de audios")
	modelos := fs.String("models", "ggml-small,ggml-large-v3-turbo", "modelos a comparar, separados por virgula")
	repeticoes := fs.Int("repeat", 3, "repeticoes por item (a mediana e usada)")
	comDicionario := fs.Bool("dictionary", true, "tambem roda a variante com dicionario no initial_prompt")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_ = dataset
	_ = modelos
	_ = repeticoes
	_ = comDicionario

	fmt.Println("Consulte docs/BENCHMARK.md para o protocolo de medicao.")
	return domain.Wrap("lunnactl.bench", "o executor de benchmark ainda nao foi implementado",
		domain.ErrNotImplemented)
}
