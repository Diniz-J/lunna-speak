package frontend_test

import (
	"io/fs"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/Diniz-J/lunna-speak/frontend"
)

// referencias casa o que um documento ou modulo pede ao servidor: href e src
// do HTML, e import ... from do JavaScript.
var referencias = regexp.MustCompile(
	`(?:href|src)="([^"#:]+\.(?:css|js))"|(?:\bfrom|\bimport)\s+['"]([^'"]+\.js)['"]`)

// percorrer pede o documento de entrada e tudo o que ele referencia, resolvendo
// cada endereco como o navegador resolve: a partir da URL de quem referencia, e
// nao da pasta do arquivo no disco. Devolve os caminhos pedidos.
func percorrer(t *testing.T, arvore fs.FS, entrada string) []string {
	t.Helper()
	pendentes := []*url.URL{{Path: entrada}}
	vistos := map[string]bool{}

	for len(pendentes) > 0 {
		atual := pendentes[0]
		pendentes = pendentes[1:]
		if vistos[atual.Path] {
			continue
		}
		vistos[atual.Path] = true

		conteudo, err := fs.ReadFile(arvore, strings.TrimPrefix(atual.Path, "/"))
		if err != nil {
			t.Errorf("%s e referenciado e o binario nao o serve: %v", atual.Path, err)
			continue
		}
		for _, m := range referencias.FindAllStringSubmatch(string(conteudo), -1) {
			ref, err := url.Parse(m[1] + m[2])
			if err != nil {
				t.Errorf("%s: referencia invalida: %v", atual.Path, err)
				continue
			}
			pendentes = append(pendentes, atual.ResolveReference(ref))
		}
	}

	caminhos := make([]string, 0, len(vistos))
	for c := range vistos {
		caminhos = append(caminhos, c)
	}
	sort.Strings(caminhos)
	return caminhos
}

// O Wails abre "." antes de procurar o index.html, e recusa subir se falhar.
func TestJanelaPrincipalAbreARaiz(t *testing.T) {
	f, err := frontend.JanelaPrincipal().Open(".")
	if err != nil {
		t.Fatalf("Open(\".\"): %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// Os testes de interface servem a pasta frontend/ direto do DISCO, entao um
// arquivo esquecido no go:embed passa por todos eles e so falta no app de
// verdade. Foi o que aconteceu com shared/icons.js.
//
// A lista esperada e explicita para o teste nao passar por vazio: se a
// expressao parar de casar, o percurso visita so o documento de entrada.
func TestTudoQueAsPaginasPedemEstaEmbutido(t *testing.T) {
	casos := []struct {
		nome    string
		arvore  fs.FS
		entrada string
		quer    []string
	}{
		{
			// O Wails abre "/" e usa como raiz a pasta onde acha index.html.
			nome:    "janela principal",
			arvore:  frontend.JanelaPrincipal(),
			entrada: "/index.html",
			quer: []string{
				"/index.html", "/main.css", "/main.js",
				"/shared/base.css", "/shared/bridge.js", "/shared/icons.js",
			},
		},
		{
			nome:    "pop-up",
			arvore:  frontend.Assets,
			entrada: "/overlay/index.html",
			quer: []string{
				"/overlay/index.html", "/overlay/overlay.css", "/overlay/overlay.js",
				"/shared/base.css", "/shared/bridge.js", "/shared/icons.js",
			},
		},
	}

	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			pedidos := percorrer(t, c.arvore, c.entrada)
			if got, quer := strings.Join(pedidos, " "), strings.Join(c.quer, " "); got != quer {
				t.Errorf("arquivos pedidos:\n  %s\nesperados:\n  %s", got, quer)
			}
		})
	}
}
