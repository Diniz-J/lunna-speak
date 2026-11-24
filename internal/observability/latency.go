package observability

import (
	"sort"
	"sync"
	"time"
)

// LatencyRecorder acumula as latencias dos ciclos para os percentis exibidos
// na UI e usados no benchmark.
//
// Janela deslizante de tamanho fixo: o interesse e "como esta agora", nao a
// media historica. Manter todos os ciclos da sessao distorceria o p95 depois
// de uma troca de modelo.
type LatencyRecorder struct {
	mu      sync.Mutex
	samples []time.Duration
	max     int
}

// NewLatencyRecorder cria o acumulador. size <= 0 usa 200 amostras.
func NewLatencyRecorder(size int) *LatencyRecorder {
	if size <= 0 {
		size = 200
	}
	return &LatencyRecorder{samples: make([]time.Duration, 0, size), max: size}
}

// Observe registra uma latencia ponta a ponta.
func (r *LatencyRecorder) Observe(d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.samples) == r.max {
		copy(r.samples, r.samples[1:])
		r.samples = r.samples[:r.max-1]
	}
	r.samples = append(r.samples, d)
}

// Summary e o resumo estatistico da janela.
type Summary struct {
	Count int
	P50   time.Duration
	P95   time.Duration
	Max   time.Duration
}

// Summary calcula os percentis. Devolve zeros quando nao ha amostras.
//
// Percentil por indice (metodo "nearest-rank"), nao interpolado: com 200
// amostras a diferenca e irrelevante e o resultado e reproduzivel.
func (r *LatencyRecorder) Summary() Summary {
	r.mu.Lock()
	cp := make([]time.Duration, len(r.samples))
	copy(cp, r.samples)
	r.mu.Unlock()

	if len(cp) == 0 {
		return Summary{}
	}
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	return Summary{
		Count: len(cp),
		P50:   percentile(cp, 50),
		P95:   percentile(cp, 95),
		Max:   cp[len(cp)-1],
	}
}

func percentile(sorted []time.Duration, p int) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	idx := (p * len(sorted)) / 100
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}
