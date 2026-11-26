package frontend_test

import (
	"io/fs"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/Diniz-J/lunna-speak/frontend"
	"github.com/Diniz-J/lunna-speak/internal/adapters/hotkey/win32"
)

var parDeTecla = regexp.MustCompile(`(\d+): '(\w+)'`)

// A captura monta o texto do atalho na tela e quem o entende e o adaptador
// Win32: um nome ou um codigo divergente salvaria um atalho recusado ou, pior,
// outra tecla.
func TestNomesDeTeclaDaCapturaBatemComOAdaptador(t *testing.T) {
	js, err := fs.ReadFile(frontend.Assets, "main/main.js")
	if err != nil {
		t.Fatal(err)
	}
	_, resto, achou := strings.Cut(string(js), "const TECLA_POR_CODIGO = {")
	if !achou {
		t.Fatal("a tabela TECLA_POR_CODIGO nao foi encontrada em main.js")
	}
	tabela, _, achou := strings.Cut(resto, "};")
	if !achou {
		t.Fatal("a tabela TECLA_POR_CODIGO nao termina")
	}
	pares := parDeTecla.FindAllStringSubmatch(tabela, -1)
	if len(pares) < 20 {
		t.Fatalf("lidos so %d pares", len(pares))
	}
	for _, p := range pares {
		codigo, err := strconv.Atoi(p[1])
		if err != nil {
			t.Fatal(err)
		}
		combo, err := win32.ParseCombo("ctrl+" + p[2])
		if err != nil {
			t.Errorf("o adaptador nao conhece %q: %v", p[2], err)
			continue
		}
		if combo.VK != uint32(codigo) {
			t.Errorf("%q: a tela usa o codigo %d, o adaptador %d", p[2], codigo, combo.VK)
		}
	}
}
