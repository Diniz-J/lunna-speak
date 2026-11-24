package llm_test

import (
	"testing"

	"github.com/Diniz-J/lunna-speak/internal/adapters/postproc/llm"
)

func TestAcceptableRewrite(t *testing.T) {
	casos := []struct {
		orig, novo string
		quer       bool
	}{
		{"eh entao vamos rodar o deploy", "entao vamos rodar o deploy", true},
		{"rodar o deploy", "rodar o deploy agora mesmo com muito cuidado extra", false},
		{"rodar o deploy", "", false},
		{"", "qualquer coisa", false},
		{"um dois tres quatro cinco", "um dois tres quatro", true},
	}
	for _, c := range casos {
		if got := llm.AcceptableRewrite(c.orig, c.novo); got != c.quer {
			t.Errorf("AcceptableRewrite(%q, %q) = %v, quer %v", c.orig, c.novo, got, c.quer)
		}
	}
}
