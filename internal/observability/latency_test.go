package observability_test

import (
	"testing"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/observability"
)

func TestSummaryVazio(t *testing.T) {
	r := observability.NewLatencyRecorder(10)
	if got := r.Summary(); got.Count != 0 || got.P50 != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestPercentis(t *testing.T) {
	r := observability.NewLatencyRecorder(100)
	for i := 1; i <= 100; i++ {
		r.Observe(time.Duration(i) * time.Millisecond)
	}
	s := r.Summary()
	if s.Count != 100 {
		t.Fatalf("count = %d", s.Count)
	}
	if s.P50 != 51*time.Millisecond {
		t.Errorf("p50 = %v", s.P50)
	}
	if s.P95 != 96*time.Millisecond {
		t.Errorf("p95 = %v", s.P95)
	}
	if s.Max != 100*time.Millisecond {
		t.Errorf("max = %v", s.Max)
	}
}

func TestJanelaDeslizanteDescartaAntigos(t *testing.T) {
	r := observability.NewLatencyRecorder(3)
	for i := 1; i <= 5; i++ {
		r.Observe(time.Duration(i) * time.Second)
	}
	s := r.Summary()
	if s.Count != 3 {
		t.Fatalf("count = %d, quer 3", s.Count)
	}
	if s.Max != 5*time.Second {
		t.Errorf("max = %v, quer 5s", s.Max)
	}
	if s.P50 < 4*time.Second {
		t.Errorf("p50 = %v: as amostras antigas deveriam ter saido", s.P50)
	}
}
