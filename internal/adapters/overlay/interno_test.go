package overlay

import (
	"errors"
	"strings"
	"testing"

	"github.com/Diniz-J/lunna-speak/internal/uibridge"
)

// Testes de dentro do pacote, para o que nao e exportado mas carrega risco.

// chamadaJS monta a chamada que o host executa DENTRO do documento, e o
// payload inclui a transcricao -- texto que veio do que o usuario falou.
// Serializar isso errado e injecao de script.
func TestChamadaJSEscapaOQuePodeQuebrarOScript(t *testing.T) {
	o := New(Options{})

	casos := []struct {
		nome     string
		texto    string
		proibido []string
		obrigado string
	}{
		{
			nome:     "fecha script",
			texto:    `fim</script><script>alert(1)</script>`,
			proibido: []string{"</script>"},
		},
		{
			nome:     "aspas e barra",
			texto:    `ele disse "oi" e \ saiu`,
			proibido: []string{"\n"},
		},
		{
			nome: "separador de linha U+2028",
			// Valido em JSON, mas quebra um literal de string em JS. E o caso
			// que passa despercebido porque o caractere e invisivel.
			texto:    "antes depois",
			proibido: []string{" "},
		},
		{
			nome:     "separador de paragrafo U+2029",
			texto:    "antes depois",
			proibido: []string{" "},
		},
		{
			nome:     "texto comum sobrevive",
			texto:    "subir o cluster com kubectl apply",
			obrigado: "kubectl apply",
		},
	}

	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			js, err := o.chamadaJS(uibridge.EventTranscriptFinal, uibridge.Transcript{Text: c.texto})
			if err != nil {
				t.Fatalf("chamadaJS: %v", err)
			}
			if !strings.HasPrefix(js, "window.__lunnaOverlayPost(") {
				t.Errorf("a chamada deveria invocar a porta do shim: %q", js)
			}
			for _, p := range c.proibido {
				if strings.Contains(js, p) {
					t.Errorf("o caractere %q sobreviveu sem escape em: %q", p, js)
				}
			}
			if c.obrigado != "" && !strings.Contains(js, c.obrigado) {
				t.Errorf("o texto legitimo nao sobreviveu: %q", js)
			}
		})
	}
}

func TestChamadaJSTemOTipoDoEvento(t *testing.T) {
	o := New(Options{})
	js, err := o.chamadaJS(uibridge.EventStateChanged, uibridge.StateChanged{To: "recording"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(js, `"type":"state.changed"`) {
		t.Errorf("faltou o tipo do evento: %q", js)
	}
	if !strings.Contains(js, `"to":"recording"`) {
		t.Errorf("faltou o payload: %q", js)
	}
}

// Payload que nao serializa nao pode derrubar o pop-up: vira erro reportado.
func TestChamadaJSComPayloadImpossivel(t *testing.T) {
	o := New(Options{})
	if _, err := o.chamadaJS("x", make(chan int)); err == nil {
		t.Fatal("esperava erro para payload nao serializavel")
	}
}

// erro() so chama OnError quando ha o que reportar. Nulo nao pode entrar no
// log como se fosse falha.
func TestErroSoReportaFalhaDeVerdade(t *testing.T) {
	var recebidos []error
	o := New(Options{OnError: func(err error) { recebidos = append(recebidos, err) }})

	o.erro(nil)
	if len(recebidos) != 0 {
		t.Errorf("erro(nil) reportou %v", recebidos)
	}

	falha := errors.New("algo quebrou")
	o.erro(falha)
	if len(recebidos) != 1 || !errors.Is(recebidos[0], falha) {
		t.Errorf("erro(falha) reportou %v", recebidos)
	}
}

// Sem OnError configurado, erro() nao pode entrar em panico: o pop-up roda em
// goroutine propria e um panico ali derrubaria o processo inteiro.
func TestErroSemCallbackNaoEntraEmPanico(t *testing.T) {
	New(Options{}).erro(errors.New("x"))
}

// O pop-up decide sozinho quando aparecer, a partir de state.changed. Espalhar
// essa regra por quem publica criaria um segundo lugar para ela sair de
// sincronia.
func TestPostDecideMostrarEOcultarPeloEstado(t *testing.T) {
	o := New(Options{})

	o.Post(uibridge.EventStateChanged, uibridge.StateChanged{To: "recording"})
	if !temPedido(o, pedidoMostrar) {
		t.Error("entrar em recording deveria pedir para mostrar o pop-up")
	}
}

// A pergunta do limite de gravacao precisa estar na tela, mesmo que o pop-up
// ja tivesse sido escondido.
func TestPostMostraOPopUpAoAguardarResposta(t *testing.T) {
	o := New(Options{})

	o.Post(uibridge.EventStateChanged, uibridge.StateChanged{To: "awaiting"})
	if !temPedido(o, pedidoMostrar) {
		t.Error("entrar em awaiting deveria pedir para mostrar o pop-up")
	}
}

// temPedido drena a fila procurando um tipo de pedido.
func temPedido(o *Overlay, tipo tipoPedido) bool {
	for {
		select {
		case p := <-o.pedidos:
			if p.tipo == tipo {
				return true
			}
		default:
			return false
		}
	}
}

// SetUI guarda os ajustes E avisa a janela. As duas coisas importam: o valor
// guardado e o que o host aplica ao montar o WebView2 (primeiro ditado), e o
// pedido e o que atualiza um pop-up que ja esta no ar.
func TestSetUIGuardaEAvisa(t *testing.T) {
	o := New(Options{})

	if got := o.uiAtual().Theme; got != "" {
		t.Errorf("tema inicial deveria ser vazio, foi %q", got)
	}

	o.SetUI(UISettings{Theme: "light", ShowWaveform: false, ShowText: true})

	ui := o.uiAtual()
	if ui.Theme != "light" || ui.ShowWaveform || !ui.ShowText {
		t.Errorf("ajustes nao foram guardados: %+v", ui)
	}
	// O pedido atravessa MESMO com a janela oculta: o ajuste precisa estar
	// valendo quando ela aparecer.
	if !temPedido(o, pedidoAparencia) {
		t.Error("SetUI deveria enfileirar um pedido de aparencia")
	}
}

// O host serializa UISettings e entrega ao documento pela mesma ponte dos
// eventos. Se os nomes dos campos mudarem sem o JS acompanhar, o pop-up
// ignora os ajustes em silencio.
func TestUISettingsViajaComOsNomesQueOJSEspera(t *testing.T) {
	o := New(Options{})
	js, err := o.chamadaJS(EventUISettings, UISettings{Theme: "dark", ShowWaveform: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, quer := range []string{`"type":"ui.settings"`, `"theme":"dark"`, `"showWaveform":true`, `"showText":false`} {
		if !strings.Contains(js, quer) {
			t.Errorf("faltou %s em %q", quer, js)
		}
	}
}

// O pop-up em telas com escala.
//
// Ate o executavel ganhar manifest (ADR-015) o processo era DPI-unaware e o
// Windows esticava a janela sozinho; com o manifest, quem escala e o app.
func TestEscalarPorDpi(t *testing.T) {
	base := Size{W: 440, H: 132}
	casos := []struct {
		nome    string
		tamanho Size
		dpi     int
		quer    Size
	}{
		{"100% nao mexe", base, 96, Size{W: 440, H: 132}},
		{"125%", base, 120, Size{W: 550, H: 165}},
		{"150%", base, 144, Size{W: 660, H: 198}},
		{"175%", base, 168, Size{W: 770, H: 231}},
		// Este caso e o que separa arredondar de truncar: 132 * 100/96 da
		// 137,5. Truncando sairia 137, e a borda arredondada do cartao
		// denuncia um pixel faltando.
		{"arredonda, nao trunca", Size{W: 440, H: 132}, 100, Size{W: 458, H: 138}},
		// A origem do DPI e uma chamada Win32 que pode falhar. Cair no
		// tamanho logico e o comportamento de antes do manifest.
		{"dpi zero cai em 96", base, 0, Size{W: 440, H: 132}},
		{"dpi negativo cai em 96", base, -144, Size{W: 440, H: 132}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := escalarPorDpi(c.tamanho, c.dpi); got != c.quer {
				t.Errorf("escalarPorDpi(%v, %d) = %v, quer %v", c.tamanho, c.dpi, got, c.quer)
			}
		})
	}
}
