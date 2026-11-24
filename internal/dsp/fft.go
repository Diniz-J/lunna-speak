package dsp

import "math"

// Analyzer transforma frames de PCM em bandas de energia para a onda de
// frequencia. Um Analyzer guarda buffers reutilizaveis e NAO e seguro para uso
// concorrente: o pipeline tem exatamente um, na goroutine de agregacao.
type Analyzer struct {
	size       int // tamanho da FFT, potencia de 2
	window     []float32
	re, im     []float64
	bands      int
	edges      []int // limites (em bins) de cada banda
	sampleRate int
	// floorDB define o piso da escala logaritmica das bandas.
	floorDB float64
	// smooth e o fator de suavizacao temporal (0 = sem suavizacao).
	smooth float64
	prev   []float32
}

// NewAnalyzer cria o analisador. size deve ser potencia de 2 (512 a 16 kHz da
// ~32 ms de janela, adequado para 30 fps). bands tipicamente domain.BandCount.
func NewAnalyzer(sampleRate, size, bands int) *Analyzer {
	if size < 2 || size&(size-1) != 0 {
		size = 512
	}
	if bands <= 0 {
		bands = 24
	}
	a := &Analyzer{
		size:       size,
		bands:      bands,
		sampleRate: sampleRate,
		floorDB:    -70,
		smooth:     0.6,
		re:         make([]float64, size),
		im:         make([]float64, size),
		window:     hann(size),
		prev:       make([]float32, bands),
	}
	a.edges = logEdges(sampleRate, size, bands)
	return a
}

// Bands devolve a energia normalizada (0..1) por banda para as ultimas
// amostras recebidas. Se len(samples) < size, o restante e preenchido com
// zeros; se for maior, usa a cauda (o mais recente).
//
// O slice devolvido pertence ao Analyzer e e sobrescrito na proxima chamada:
// quem envia para a UI deve copiar. Isso evita alocar 30 slices por segundo.
func (a *Analyzer) Bands(samples []float32) []float32 {
	for i := range a.re {
		a.re[i], a.im[i] = 0, 0
	}
	off := 0
	if len(samples) > a.size {
		off = len(samples) - a.size
	}
	n := min(len(samples)-off, a.size)
	for i := 0; i < n; i++ {
		a.re[i] = float64(samples[off+i] * a.window[i])
	}

	fftInPlace(a.re, a.im)

	for b := 0; b < a.bands; b++ {
		lo, hi := a.edges[b], a.edges[b+1]
		if hi <= lo {
			hi = lo + 1
		}
		var sum float64
		for k := lo; k < hi && k < a.size/2; k++ {
			mag := math.Hypot(a.re[k], a.im[k])
			sum += mag * mag
		}
		rms := math.Sqrt(sum / float64(hi-lo))
		// Fator 2/size compensa a janela de Hann e o espectro unilateral.
		v := NormalizeDB(DBFS(float32(rms*2/float64(a.size)), a.floorDB), a.floorDB)
		// Suavizacao temporal assimetrica: sobe rapido, desce devagar. E o que
		// faz a onda parecer responsiva sem tremer.
		if float64(v) > float64(a.prev[b]) {
			a.prev[b] = v
		} else {
			a.prev[b] = float32(float64(a.prev[b])*a.smooth + float64(v)*(1-a.smooth))
		}
	}
	return a.prev
}

// Reset limpa a suavizacao entre sessoes de gravacao.
func (a *Analyzer) Reset() {
	for i := range a.prev {
		a.prev[i] = 0
	}
}

func hann(n int) []float32 {
	w := make([]float32, n)
	for i := range w {
		w[i] = float32(0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(n-1)))
	}
	return w
}

// logEdges distribui as bandas logaritmicamente entre 80 Hz e 8 kHz (faixa
// util da voz na taxa canonica de 16 kHz).
func logEdges(sampleRate, size, bands int) []int {
	const loHz, defHiHz = 80.0, 8000.0
	// Limita o topo da faixa ao Nyquist: em taxas abaixo da canonica (16 kHz),
	// 8 kHz ficaria acima de sampleRate/2 e as ultimas bandas colapsariam.
	hiHz := defHiHz
	if nyquist := float64(sampleRate) / 2; hiHz > nyquist {
		hiHz = nyquist
	}
	binHz := float64(sampleRate) / float64(size)
	edges := make([]int, bands+1)
	for i := 0; i <= bands; i++ {
		f := loHz * math.Pow(hiHz/loHz, float64(i)/float64(bands))
		edges[i] = int(f / binHz)
	}
	for i := 1; i <= bands; i++ {
		if edges[i] <= edges[i-1] {
			edges[i] = edges[i-1] + 1
		}
	}
	return edges
}

// fftInPlace e uma FFT radix-2 iterativa (Cooley-Tukey). len(re) deve ser
// potencia de 2 e igual a len(im).
func fftInPlace(re, im []float64) {
	n := len(re)
	// Permutacao bit-reversa.
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j |= bit
		if i < j {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	for length := 2; length <= n; length <<= 1 {
		ang := -2 * math.Pi / float64(length)
		wr, wi := math.Cos(ang), math.Sin(ang)
		for i := 0; i < n; i += length {
			cr, ci := 1.0, 0.0
			for j := 0; j < length/2; j++ {
				ur, ui := re[i+j], im[i+j]
				vr := re[i+j+length/2]*cr - im[i+j+length/2]*ci
				vi := re[i+j+length/2]*ci + im[i+j+length/2]*cr
				re[i+j], im[i+j] = ur+vr, ui+vi
				re[i+j+length/2], im[i+j+length/2] = ur-vr, ui-vi
				cr, ci = cr*wr-ci*wi, cr*wi+ci*wr
			}
		}
	}
}
