package dictionary

import "testing"

func TestCompileOrdenaVariantesMaisLongasPrimeiro(t *testing.T) {
	ps := compile(map[string]string{
		"cube":        "kube",
		"cube cuttle": "kubectl",
	})
	if len(ps) != 2 {
		t.Fatalf("len = %d", len(ps))
	}
	// Se a ordem estiver errada, "cube" come o inicio de "cube cuttle".
	got := Apply(ps, "rodar cube cuttle apply")
	if got != "rodar kubectl apply" {
		t.Fatalf("got %q", got)
	}
}

func TestApplyRespeitaFronteiraDePalavra(t *testing.T) {
	ps := compile(map[string]string{"go": "Go"})
	// "algo" nao deve virar "alGo".
	if got := Apply(ps, "algo em go hoje"); got != "algo em Go hoje" {
		t.Fatalf("got %q", got)
	}
}

func TestApplyIgnoraCaixa(t *testing.T) {
	ps := compile(map[string]string{"terra form": "Terraform"})
	if got := Apply(ps, "aplicar Terra Form agora"); got != "aplicar Terraform agora" {
		t.Fatalf("got %q", got)
	}
}

func TestApplyNoInicioEFimDaFrase(t *testing.T) {
	ps := compile(map[string]string{"cube cuttle": "kubectl"})
	if got := Apply(ps, "cube cuttle"); got != "kubectl" {
		t.Fatalf("got %q", got)
	}
	if got := Apply(ps, "usar cube cuttle."); got != "usar kubectl." {
		t.Fatalf("got %q", got)
	}
}

func TestCompileEhDeterministico(t *testing.T) {
	m := map[string]string{"a a": "A", "b b": "B", "c": "C", "d": "D"}
	primeiro := compile(m)
	for i := 0; i < 20; i++ {
		got := compile(m)
		for j := range got {
			if got[j].re.String() != primeiro[j].re.String() {
				t.Fatalf("ordem variou na iteracao %d, posicao %d", i, j)
			}
		}
	}
}
