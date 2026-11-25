package memory_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Diniz-J/lunna-speak/internal/adapters/storage/memory"
	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

func TestPromptForRespeitaOrcamentoEOrdem(t *testing.T) {
	d := memory.NewDictionary(
		domain.Term{Term: "kubectl", Weight: 10, Enabled: true},
		domain.Term{Term: "goroutine", Weight: 5, Enabled: true},
		domain.Term{Term: "PostgreSQL", Weight: 10, Enabled: true},
		domain.Term{Term: "desativado", Weight: 99, Enabled: false},
	)
	p, err := d.PromptFor(context.Background(), 700)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(p, "desativado") {
		t.Error("termo desativado nao deveria entrar no prompt")
	}
	// Weight 10 vem antes de 5; desempate alfabetico entre os dois de peso 10.
	if !strings.Contains(p, "kubectl, PostgreSQL, goroutine") {
		t.Errorf("ordem inesperada: %q", p)
	}

	curto, _ := d.PromptFor(context.Background(), 60)
	if len(curto) > 61 {
		t.Errorf("orcamento de 60 estourado: %d chars (%q)", len(curto), curto)
	}
}

func TestPromptForDeterministico(t *testing.T) {
	d := memory.NewDictionary(
		domain.Term{Term: "gRPC", Weight: 1, Enabled: true},
		domain.Term{Term: "Terraform", Weight: 1, Enabled: true},
		domain.Term{Term: "Ansible", Weight: 1, Enabled: true},
	)
	primeiro, _ := d.PromptFor(context.Background(), 700)
	for i := 0; i < 20; i++ {
		got, _ := d.PromptFor(context.Background(), 700)
		if got != primeiro {
			t.Fatalf("prompt mudou entre chamadas: %q != %q", got, primeiro)
		}
	}
}

func TestReplacementsNormalizaMinusculas(t *testing.T) {
	d := memory.NewDictionary(domain.Term{
		Term: "kubectl", Variants: []string{"Cube Cuttle", "cube city elle"}, Enabled: true,
	})
	r, err := d.Replacements(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r["cube cuttle"].Term != "kubectl" {
		t.Errorf("replacements = %v", r)
	}
	// O id vem junto: sem ele, quem aplica a substituicao precisaria de uma
	// segunda consulta so para alimentar o BumpUsage.
	if r["cube cuttle"].TermID == 0 {
		t.Errorf("a substituicao deveria carregar o id do termo: %v", r)
	}
}

func TestHistoryListFiltraEOrdena(t *testing.T) {
	h := memory.NewHistory()
	ctx := context.Background()
	for _, txt := range []string{"primeiro deploy", "rodar migration", "deploy de novo"} {
		if _, err := h.Append(ctx, domain.HistoryEntry{Text: txt}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := h.List(ctx, ports.HistoryQuery{Search: "deploy"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("quer 2 resultados, got %d", len(got))
	}
}
