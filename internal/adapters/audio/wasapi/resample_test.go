package wasapi_test

import (
	"math"
	"testing"

	"github.com/Diniz-J/lunna-speak/internal/adapters/audio/wasapi"
)

func TestDownmixToMono(t *testing.T) {
	in := []float32{1, -1, 0.5, 0.5, 0, 1}
	got := wasapi.DownmixToMono(in, 2, nil)
	quer := []float32{0, 0.5, 0.5}
	if len(got) != len(quer) {
		t.Fatalf("len = %d, quer %d", len(got), len(quer))
	}
	for i := range quer {
		if math.Abs(float64(got[i]-quer[i])) > 1e-6 {
			t.Errorf("[%d] = %v, quer %v", i, got[i], quer[i])
		}
	}
}

func TestDownmixMonoEhNoOp(t *testing.T) {
	in := []float32{1, 2, 3}
	got := wasapi.DownmixToMono(in, 1, nil)
	if &got[0] != &in[0] {
		t.Error("mono deveria devolver o mesmo slice, sem copia")
	}
}

func TestResampleReduzTaxaPreservandoDuracao(t *testing.T) {
	const inRate, outRate = 48000, 16000
	in := make([]float32, inRate/10) // 100 ms
	for i := range in {
		in[i] = float32(math.Sin(2 * math.Pi * 200 * float64(i) / inRate))
	}
	got := wasapi.ResampleLinear(in, inRate, outRate, nil)
	quer := outRate / 10
	if math.Abs(float64(len(got)-quer)) > 2 {
		t.Fatalf("len = %d, quer ~%d", len(got), quer)
	}
}

func TestResampleMesmaTaxaEhNoOp(t *testing.T) {
	in := []float32{1, 2, 3}
	got := wasapi.ResampleLinear(in, 16000, 16000, nil)
	if &got[0] != &in[0] {
		t.Error("taxas iguais deveriam devolver o mesmo slice")
	}
}

func TestResampleVazio(t *testing.T) {
	if got := wasapi.ResampleLinear(nil, 48000, 16000, nil); len(got) != 0 {
		t.Fatalf("len = %d", len(got))
	}
}
