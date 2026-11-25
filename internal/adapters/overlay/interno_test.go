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
