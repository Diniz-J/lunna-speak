package dsp_test

import (
	"math"
	"testing"

	"github.com/Diniz-J/lunna-speak/internal/dsp"
)

func senoide(freq float64, sampleRate, n int, amp float32) []float32 {
	out := make([]float32, n)
	for i := range out {
		out[i] = amp * float32(math.Sin(2*math.Pi*freq*float64(i)/float64(sampleRate)))
	}
	return out
}

func TestRMSDeSenoide(t *testing.T) {
	s := senoide(440, 16000, 16000, 1)
	got := dsp.RMS(s)
	quer := float32(1 / math.Sqrt2)
	if math.Abs(float64(got-quer)) > 0.01 {
		t.Fatalf("RMS = %v, quer ~%v", got, quer)
	}
}

func TestRMSEPeakVazio(t *testing.T) {
	if dsp.RMS(nil) != 0 || dsp.Peak(nil) != 0 {
		t.Fatal("slice vazio deve dar 0 sem panic")
	}
}

func TestClipping(t *testing.T) {
	if !dsp.Clipping([]float32{0.1, 1.0, -0.2}) {
		t.Fatal("deveria detectar clipping")
	}
	if dsp.Clipping([]float32{0.1, 0.5}) {
		t.Fatal("falso positivo de clipping")
	}
}

func TestNormalizeDB(t *testing.T) {
	if got := dsp.NormalizeDB(0, -70); got != 1 {
		t.Fatalf("0 dBFS deveria normalizar para 1, got %v", got)
	}
	if got := dsp.NormalizeDB(-200, -70); got != 0 {
		t.Fatalf("abaixo do piso deveria dar 0, got %v", got)
	}
}

func TestBandasConcentramEnergiaNaFrequenciaCorreta(t *testing.T) {
	const sr, size, bands = 16000, 512, 24
	a := dsp.NewAnalyzer(sr, size, bands)

	// Alimenta varias vezes para a suavizacao assimetrica estabilizar.
	var out []float32
	for i := 0; i < 20; i++ {
		out = a.Bands(senoide(1000, sr, size, 0.8))
	}
	if len(out) != bands {
		t.Fatalf("len(bands) = %d, quer %d", len(out), bands)
	}

	maiorIdx := 0
	for i := range out {
		if out[i] > out[maiorIdx] {
			maiorIdx = i
		}
	}
	// 1 kHz deve cair no terco medio das bandas (escala log de 80 Hz a 8 kHz).
	if maiorIdx < bands/4 || maiorIdx > 3*bands/4 {
		t.Fatalf("pico em 1 kHz caiu na banda %d de %d: %v", maiorIdx, bands, out)
	}
}

func TestSilencioDaBandasZeradas(t *testing.T) {
	a := dsp.NewAnalyzer(16000, 512, 24)
	out := a.Bands(make([]float32, 512))
	for i, v := range out {
		if v != 0 {
			t.Fatalf("banda %d = %v com silencio", i, v)
		}
	}
}

func TestAnalyzerRejeitaTamanhoInvalido(t *testing.T) {
	a := dsp.NewAnalyzer(16000, 300, 0) // nao-potencia-de-2 e bands invalido
	out := a.Bands(make([]float32, 100))
	if len(out) != 24 {
		t.Fatalf("deveria cair nos defaults (24 bandas), got %d", len(out))
	}
}
