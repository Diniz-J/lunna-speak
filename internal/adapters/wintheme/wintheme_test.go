package wintheme

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	wopt "github.com/wailsapp/wails/v2/pkg/options/windows"

	"github.com/Diniz-J/lunna-speak/frontend"
)

// O teste que torna segura a copia da paleta neste pacote.
//
// As cores da barra de titulo sao literais em Go, e frontend/shared/base.css
// diz que ele e a UNICA fonte da paleta. Sem este teste, trocar o acento ou o
// fundo no CSS deixaria a barra de titulo na cor antiga -- e ninguem
// perceberia, porque a barra e nativa e nao aparece em nenhum teste de
// interface nem em nenhuma captura de tela.
//
// Le o CSS do EMBED, e nao do disco: e exatamente o arquivo que vai no
// binario.
func TestCoresBatemComOsTokensDoBaseCSS(t *testing.T) {
	css := leBaseCSS(t)

	casos := []struct {
		tema     string
		seletor  string
		esperado map[string]cor
	}{
		{
			tema:    "escuro",
			seletor: ":root {",
			esperado: map[string]cor{
				"--bg": escuro.fundo, "--fg": escuro.texto, "--fg-subtle": escuro.textoApagado,
				"--border": escuro.borda, "--border-strong": escuro.bordaForte,
			},
		},
		{
			// O bloco do data-theme, e nao o de dentro do @media: os dois tem
			// os mesmos valores (ha um teste de interface que garante isso) e
			// este e o que se acha por um seletor exato.
			tema:    "claro",
			seletor: `:root[data-theme="light"] {`,
			esperado: map[string]cor{
				"--bg": claro.fundo, "--fg": claro.texto, "--fg-subtle": claro.textoApagado,
				"--border": claro.borda, "--border-strong": claro.bordaForte,
			},
		},
	}

	for _, c := range casos {
		t.Run(c.tema, func(t *testing.T) {
			tokens := blocoDeTokens(t, css, c.seletor)
			for nome, naGo := range c.esperado {
				bruto, ok := tokens[nome]
				if !ok {
					t.Fatalf("o token %s nao existe no bloco %q de base.css", nome, c.seletor)
				}
				noCSS := corDeHex(t, nome, bruto)
				if noCSS != naGo {
					t.Errorf("%s: base.css tem %s, o Go tem %s", nome, noCSS, naGo)
				}
			}
		})
	}
}

// Zero nao e "padrao" no DWM: zero e PRETO. O valor que significa "deixe como
// estava" e 0xFFFFFFFF. Um campo esquecido daria uma barra de titulo preta --
// e nos seis campos `Inactive` isso so apareceria quando a janela perdesse o
// foco, que e justamente quando ninguem esta olhando para ela.
func TestNenhumCampoFicaZerado(t *testing.T) {
	c := Cores()
	campos := map[string]int32{
		"DarkModeTitleBar": c.DarkModeTitleBar, "DarkModeTitleBarInactive": c.DarkModeTitleBarInactive,
		"DarkModeTitleText": c.DarkModeTitleText, "DarkModeTitleTextInactive": c.DarkModeTitleTextInactive,
		"DarkModeBorder": c.DarkModeBorder, "DarkModeBorderInactive": c.DarkModeBorderInactive,
		"LightModeTitleBar": c.LightModeTitleBar, "LightModeTitleBarInactive": c.LightModeTitleBarInactive,
		"LightModeTitleText": c.LightModeTitleText, "LightModeTitleTextInactive": c.LightModeTitleTextInactive,
		"LightModeBorder": c.LightModeBorder, "LightModeBorderInactive": c.LightModeBorderInactive,
	}
	if len(campos) != 12 {
		t.Fatalf("o teste deveria cobrir os 12 campos, cobre %d", len(campos))
	}
	for nome, v := range campos {
		if v == 0 {
			t.Errorf("%s ficou em zero, que o DWM le como preto", nome)
		}
	}
}

// Cada chamada devolve um valor novo: o Wails guarda o ponteiro nas opcoes da
// janela, e um global compartilhado viraria estado mutavel entre janelas.
func TestCoresDevolveValorNovo(t *testing.T) {
	a, b := Cores(), Cores()
	if a == b {
		t.Fatal("duas chamadas devolveram o mesmo ponteiro")
	}
	a.DarkModeTitleBar = 0x123456
	if b.DarkModeTitleBar == 0x123456 {
		t.Error("mexer no primeiro afetou o segundo")
	}
}

// A ordem dos bytes do DWM e 0x00BBGGRR, e nao RGB. Trocar os extremos daria
// uma barra azul onde deveria ser quase preta, e os dois valores sao
// plausiveis o bastante para passar despercebidos numa revisao.
func TestOrdemDosBytesDoDWM(t *testing.T) {
	// --bg escuro: #0b0d14.
	if got, want := (cor{0x0b, 0x0d, 0x14}).dwm(), int32(0x00140d0b); got != want {
		t.Errorf("dwm() = %#08x, quer %#08x", got, want)
	}
}

func TestModo(t *testing.T) {
	casos := map[string]wopt.Theme{
		"light": wopt.Light,
		"dark":  wopt.Dark,
		// "system" e o padrao da config, e tem de cair em SystemDefault: e o
		// que a palavra promete. Mapea-lo para Dark faria "system" significar
		// "escuro", que foi exatamente o bug do data-theme no frontend.
		"system": wopt.SystemDefault,
		"":       wopt.SystemDefault,
		// Valor invalido nao chega aqui (Validate recusa antes), mas cair no
		// sistema e melhor que entrar num estado nao escolhido por ninguem.
		"roxo": wopt.SystemDefault,
		// Sem normalizacao de caixa de proposito: a config guarda o valor em
		// minusculas e Validate so aceita a lista exata.
		"Dark": wopt.SystemDefault,
	}
	for entrada, querido := range casos {
		if got := Modo(entrada); got != querido {
			t.Errorf("Modo(%q) = %v, quer %v", entrada, got, querido)
		}
	}
}

// --- apoio ---

func leBaseCSS(t *testing.T) string {
	t.Helper()
	b, err := frontend.Assets.ReadFile("shared/base.css")
	if err != nil {
		t.Fatalf("lendo shared/base.css do embed: %v", err)
	}
	return string(b)
}

// blocoDeTokens devolve as custom properties declaradas no bloco que comeca
// em `seletor`.
//
// Exige que o seletor apareca UMA vez. Se um dia houver dois, o teste para em
// vez de ler o primeiro e dar um veredito sobre o bloco errado.
func blocoDeTokens(t *testing.T, css, seletor string) map[string]string {
	t.Helper()
	if n := strings.Count(css, seletor); n != 1 {
		t.Fatalf("o seletor %q aparece %d vezes em base.css; esperado 1", seletor, n)
	}
	corpo := css[strings.Index(css, seletor)+len(seletor):]
	fim := strings.Index(corpo, "}")
	if fim < 0 {
		t.Fatalf("o bloco %q nao fecha", seletor)
	}
	corpo = corpo[:fim]

	tokens := map[string]string{}
	for _, linha := range strings.Split(corpo, "\n") {
		linha = strings.TrimSpace(linha)
		if !strings.HasPrefix(linha, "--") {
			continue
		}
		nome, valor, ok := strings.Cut(linha, ":")
		if !ok {
			continue
		}
		tokens[strings.TrimSpace(nome)] = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(valor), ";"))
	}
	return tokens
}

func corDeHex(t *testing.T, nome, s string) cor {
	t.Helper()
	if len(s) != 7 || s[0] != '#' {
		t.Fatalf("%s = %q: este teste so sabe ler #rrggbb", nome, s)
	}
	var c cor
	for i, dst := range []*uint8{&c.r, &c.g, &c.b} {
		n, err := strconv.ParseUint(s[1+i*2:3+i*2], 16, 8)
		if err != nil {
			t.Fatalf("%s = %q: %v", nome, s, err)
		}
		*dst = uint8(n)
	}
	return c
}

func (c cor) String() string { return fmt.Sprintf("#%02x%02x%02x", c.r, c.g, c.b) }
