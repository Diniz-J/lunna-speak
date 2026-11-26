// Package wintheme traduz o tema do app para a barra de titulo nativa do
// Windows.
//
// POR QUE ISTO EXISTE. A janela do Wails tinha `Theme` em SystemDefault, entao
// a barra de titulo seguia o Windows enquanto o CONTEUDO seguia `ui.theme`.
// Com o sistema no claro e `ui.theme = "dark"`, a janela ficava com barra
// clara e corpo escuro. Aqui as duas passam a vir da mesma decisao.
//
// POR QUE SEM BUILD TAG. `wails/v2/pkg/options/windows` e so declaracao de
// tipos -- nao tem restricao de plataforma nem cgo (conferido). Entao este
// pacote compila e e TESTADO em Linux, no mesmo CI de sempre, em vez de ficar
// atras da tag `wails`, onde o CI so faz build cruzado e nao roda teste.
//
// ONDE ISTO NAO VALE. O Wails libera as cores customizadas a partir do build
// 17763 (Windows 10 1809), mas o atributo DWMWA_CAPTION_COLOR so existe no
// WINDOWS 11 (build 22000). Em Windows 10 a chamada falha e o Wails descarta
// o erro em silencio: a barra continua a do sistema. Ver docs/RISCOS.md, R-12.
package wintheme

import wopt "github.com/wailsapp/wails/v2/pkg/options/windows"

// cor e um RGB de 8 bits por canal, escrito como esta no CSS.
type cor struct{ r, g, b uint8 }

// dwm converte para o 0x00BBGGRR que o DwmSetWindowAttribute espera.
func (c cor) dwm() int32 { return wopt.RGB(c.r, c.g, c.b) }

// paleta sao as cores de uma variante de tema.
type paleta struct {
	fundo        cor // --bg
	texto        cor // --fg
	textoApagado cor // --fg-subtle
	borda        cor // --border
	bordaForte   cor // --border-strong
}

// AS CORES SAO COPIA DE frontend/shared/base.css, e isso e uma duplicacao
// declarada. O base.css diz que e a unica fonte da paleta, e um literal aqui
// seria a segunda -- o tipo de divergencia que ninguem percebe, porque a barra
// de titulo e nativa e nao aparece em nenhum teste de interface.
//
// O que torna a duplicacao segura e o teste: ele LE o base.css do embed e
// confere cada campo abaixo contra o token correspondente. Mudar a paleta no
// CSS sem mudar aqui reprova.
var (
	escuro = paleta{
		fundo:        cor{0x0b, 0x0d, 0x14},
		texto:        cor{0xe7, 0xea, 0xf4},
		textoApagado: cor{0x6a, 0x71, 0x87},
		borda:        cor{0x23, 0x28, 0x38},
		bordaForte:   cor{0x36, 0x3d, 0x52},
	}
	claro = paleta{
		fundo:        cor{0xf5, 0xf6, 0xfb},
		texto:        cor{0x14, 0x18, 0x26},
		textoApagado: cor{0x82, 0x8a, 0xa0},
		borda:        cor{0xe0, 0xe4, 0xf0},
		bordaForte:   cor{0xc6, 0xcd, 0xe0},
	}
)

// Modo traduz `ui.theme` para o tema da janela nativa.
//
// Qualquer valor que nao seja "light" ou "dark" cai em SystemDefault --
// inclusive "system", que e o padrao, e inclusive lixo. E a mesma regra do
// frontend (main.js, aplicarTema): o que a palavra "system" promete e que
// quem decide e o sistema.
func Modo(uiTheme string) wopt.Theme {
	switch uiTheme {
	case "light":
		return wopt.Light
	case "dark":
		return wopt.Dark
	default:
		return wopt.SystemDefault
	}
}

// Cores devolve as doze cores da barra de titulo, nas duas variantes.
//
// AS DOZE, E NAO SO AS DA VARIANTE EM USO. O Wails escolhe sozinho entre o par
// ativo e o inativo a cada mudanca de foco, e entre claro e escuro conforme o
// tema resolvido -- inclusive quando Modo devolve SystemDefault, caso em que
// so o registro do Windows decide. Deixar qualquer campo em branco nao
// significa "padrao": zero e PRETO (o "deixe como estava" do DWM e
// 0xFFFFFFFF). Seis campos zerados dariam uma barra preta toda vez que a
// janela perdesse o foco.
//
// Devolve ponteiro para valor novo a cada chamada: o Wails guarda o ponteiro
// nas opcoes, e um global compartilhado viraria estado mutavel entre janelas.
func Cores() *wopt.ThemeSettings {
	return &wopt.ThemeSettings{
		// A COR DA BARRA NAO MUDA COM O FOCO. Quem muda e o texto, que e o
		// que o proprio Windows faz: uma barra que troca de cor ao perder o
		// foco chama mais atencao do que a janela que ganhou o foco.
		DarkModeTitleBar:         escuro.fundo.dwm(),
		DarkModeTitleBarInactive: escuro.fundo.dwm(),
		DarkModeTitleText:        escuro.texto.dwm(),
		// Inativo usa --fg-subtle, o mesmo token com que a interface apaga
		// texto secundario.
		DarkModeTitleTextInactive: escuro.textoApagado.dwm(),
		// A borda, sim, enfraquece: --border-strong na ativa e --border na
		// inativa. E o unico sinal de foco que sobra depois de fixar a cor
		// da barra.
		DarkModeBorder:         escuro.bordaForte.dwm(),
		DarkModeBorderInactive: escuro.borda.dwm(),

		LightModeTitleBar:          claro.fundo.dwm(),
		LightModeTitleBarInactive:  claro.fundo.dwm(),
		LightModeTitleText:         claro.texto.dwm(),
		LightModeTitleTextInactive: claro.textoApagado.dwm(),
		LightModeBorder:            claro.bordaForte.dwm(),
		LightModeBorderInactive:    claro.borda.dwm(),
	}
}
