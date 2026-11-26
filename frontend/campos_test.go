package frontend_test

import (
	"encoding/json"
	"io/fs"
	"regexp"
	"strings"
	"testing"

	"github.com/Diniz-J/lunna-speak/frontend"
	"github.com/Diniz-J/lunna-speak/internal/config"
)

var caminhoDeCampo = regexp.MustCompile(`path: '([^']+)'`)

// Um nome errado no formulario faz o backend recusar o Salvar inteiro, porque
// o campo vai no patch mesmo sem ter sido mexido. Os testes da tela usam um
// stub e nao pegam isso: a conferencia tem de ser contra a Config de verdade.
func TestCamposDoFormularioExistemNaConfig(t *testing.T) {
	js, err := fs.ReadFile(frontend.Assets, "main/main.js")
	if err != nil {
		t.Fatal(err)
	}
	_, resto, achou := strings.Cut(string(js), "const CAMPOS = [")
	if !achou {
		t.Fatal("a lista CAMPOS nao foi encontrada em main.js")
	}
	lista, _, achou := strings.Cut(resto, "];")
	if !achou {
		t.Fatal("a lista CAMPOS nao termina")
	}
	campos := caminhoDeCampo.FindAllStringSubmatch(lista, -1)
	// Um padrao que parasse de casar aprovaria o teste sem conferir nada.
	if len(campos) < 10 || len(campos) != strings.Count(lista, "secao:") {
		t.Fatalf("lidos %d caminhos de %d campos", len(campos), strings.Count(lista, "secao:"))
	}

	bruto, err := json.Marshal(config.Default())
	if err != nil {
		t.Fatal(err)
	}
	var padrao map[string]any
	if err := json.Unmarshal(bruto, &padrao); err != nil {
		t.Fatal(err)
	}

	for _, c := range campos {
		var no any = padrao
		for _, parte := range strings.Split(c[1], ".") {
			objeto, ok := no.(map[string]any)
			if ok {
				no, ok = objeto[parte]
			}
			if !ok {
				t.Errorf("o campo %q do formulario nao existe na config", c[1])
				break
			}
		}
	}
}
