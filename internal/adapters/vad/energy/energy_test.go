package energy_test

import (
	"math"
	"testing"

	"github.com/Diniz-J/lunna-speak/internal/adapters/vad/energy"
	"github.com/Diniz-J/lunna-speak/internal/domain"
)

func frame(amp float32, n int) domain.Frame {
	s := make([]float32, n)
	for i := range s {
		s[i] = amp * float32(math.Sin(float64(i)))
	}
	return domain.Frame{Samples: s}
}

func TestDetectaFalaESilencio(t *testing.T) {
	d := energy.New(-30, 1)
	if fala, _ := d.Process(frame(0.5, 320)); !fala {
		t.Error("amplitude 0.5 deveria contar como fala")
	}
	d.Reset()
	if fala, _ := d.Process(frame(0.0001, 320)); fala {
		t.Error("silencio nao deveria contar como fala")
	}
}

func TestHangoverMantemFalaPorAlgunsFrames(t *testing.T) {
	d := energy.New(-30, 3)
	if fala, _ := d.Process(frame(0.5, 320)); !fala {
		t.Fatal("primeiro frame deveria ser fala")
	}
	// Tres frames de silencio ainda contam como fala (hangover).
	for i := 0; i < 3; i++ {
		if fala, _ := d.Process(frame(0, 320)); !fala {
			t.Fatalf("frame de hangover %d deveria contar como fala", i)
		}
	}
	if fala, _ := d.Process(frame(0, 320)); fala {
		t.Error("apos o hangover deveria virar silencio")
	}
}

func TestResetLimpaHangover(t *testing.T) {
	d := energy.New(-30, 5)
	_, _ = d.Process(frame(0.5, 320))
	d.Reset()
	if fala, _ := d.Process(frame(0, 320)); fala {
		t.Error("Reset deveria zerar o hangover")
	}
}
