//go:build windows

package overlay

import (
	"context"
	"runtime"
	"testing"
	"time"
)

// Estes testes rodam no job do Windows do CI. Eles criam a janela DE VERDADE e
// leem os estilos de volta do sistema — não o valor que passamos a
// CreateWindowExW, mas o que o Windows registrou.
//
// A diferença importa: uma constante errada, ou um estilo que o sistema
// recusasse, passaria despercebido num teste que só olhasse o que enviamos.
//
// O que eles NÃO cobrem: se a janela de fato não rouba o foco em uso real.
// Isso foi medido pelo experimento de prototypes/popup-sem-foco (R-01); aqui
// o que se garante é que a janela sobe com os estilos que a medição exigiu.

const tamanhoDeTeste = 380

func janelaDeTeste(t *testing.T) *janela {
	t.Helper()
	// Nome de classe próprio por teste: duas classes com o mesmo nome no mesmo
	// processo colidem, e um teste anterior que falhou pode não ter
	// desregistrado a dele.
	j, err := criarJanela("LunnaSpeakOverlayTest_"+t.Name(), Size{W: tamanhoDeTeste, H: 120}, 0.9)
	if err != nil {
		t.Fatalf("criarJanela: %v", err)
	}
	t.Cleanup(j.destruir)
	return j
}

// O teste central: os estilos estendidos que as medições do pop-up exigiram.
// Cada um responde a um problema concreto, e perder qualquer um quebra o
// produto de um jeito que só aparece em uso real.
func TestJanelaTemOsEstilosQueOR01Exigiu(t *testing.T) {
	j := janelaDeTeste(t)
	estilos := j.estilosEstendidos()

	exigidos := []struct {
		nome   string
		bit    uint32
		porque string
	}{
		{"WS_EX_NOACTIVATE", wsExNoActivate, "sem ele o Ctrl+V entrega o texto no nosso proprio app"},
		{"WS_EX_TOPMOST", wsExTopmost, "o pop-up ficaria atras da janela do usuario"},
		{"WS_EX_TOOLWINDOW", wsExToolWindow, "o pop-up apareceria no Alt+Tab e na barra de tarefas"},
		{"WS_EX_LAYERED", wsExLayered, "a opacidade nao funcionaria e o clique deixaria de atravessar"},
		{"WS_EX_TRANSPARENT", wsExTransparent, "o clique chegaria no pop-up e poderia ativa-lo (R-01)"},
		{"WS_EX_NOREDIRECTIONBITMAP", wsExNoRedirectionBitmap, "a margem do pop-up mostraria o fundo branco da janela"},
	}
	for _, e := range exigidos {
		if estilos&e.bit == 0 {
			t.Errorf("falta %s (0x%X) nos estilos 0x%X: %s", e.nome, e.bit, estilos, e.porque)
		}
	}
}

// A janela nasce OCULTA: criar visível a faria piscar no canto superior
// esquerdo antes de ir para a posição certa.
func TestJanelaNasceOculta(t *testing.T) {
	j := janelaDeTeste(t)
	if j.estaVisivel() {
		t.Error("a janela deveria nascer oculta")
	}
}

// Criar a janela não pode, por si só, ativar nada: é o requisito que o R-01
// mediu, verificado aqui na janela de produção e não na do protótipo.
func TestCriarAJanelaNaoAtivaNada(t *testing.T) {
	antesAtiv, antesFoco, _ := ActivationCounters()

	j := janelaDeTeste(t)
	j.mostrar(PositionBottomCenter)

	depoisAtiv, depoisFoco, _ := ActivationCounters()
	if depoisAtiv != antesAtiv {
		t.Errorf("a janela foi ativada ao aparecer: %d -> %d", antesAtiv, depoisAtiv)
	}
	if depoisFoco != antesFoco {
		t.Errorf("a janela recebeu foco ao aparecer: %d -> %d", antesFoco, depoisFoco)
	}
}

func TestMostrarEOcultarAlternamOEstado(t *testing.T) {
	j := janelaDeTeste(t)

	j.mostrar(PositionBottomCenter)
	if !j.estaVisivel() {
		t.Error("deveria estar visivel depois de mostrar")
	}
	j.ocultar()
	if j.estaVisivel() {
		t.Error("deveria estar oculta depois de ocultar")
	}
	// Idempotente: o orquestrador pode pedir duas vezes seguidas.
	j.ocultar()
	if j.estaVisivel() {
		t.Error("ocultar duas vezes deveria continuar oculta")
	}
}

// A área útil tem de ser plausível: zero significa que nem o monitor sob o
// cursor nem o primário responderam, e aí o pop-up iria para o canto.
func TestAreaUtilEhPlausivel(t *testing.T) {
	a, _ := areaUtil()
	if a.Width() <= 0 || a.Height() <= 0 {
		t.Fatalf("area util vazia: %+v", a)
	}
	if a.Width() < 320 || a.Height() < 240 {
		t.Errorf("area util implausivelmente pequena: %dx%d", a.Width(), a.Height())
	}
	t.Logf("area util do monitor sob o cursor: %+v (%dx%d)", a, a.Width(), a.Height())
}

// O bombeamento de mensagens tem de responder sem travar, mesmo com a fila
// vazia: ele roda no laço principal do pop-up.
func TestBombearNaoTrava(t *testing.T) {
	janelaDeTeste(t)
	for i := 0; i < 10; i++ {
		if !bombear() {
			t.Fatalf("bombear devolveu false na volta %d, sem WM_QUIT", i)
		}
	}
}

// Destruir a janela NAO pode deixar um WM_QUIT na fila do thread.
//
// Este teste existe por uma falha concreta: a primeira versao do window proc
// chamava PostQuitMessage no WM_DESTROY, como manda o manual. O resultado era
// que cada teste que destruia sua janela envenenava a fila do thread, e o
// TestBombearNaoTrava reprovava. Em producao o estrago seria pior e invisivel:
// o thread volta ao pool do runtime com o WM_QUIT dentro, e o listener do
// atalho global encerra ao ver um -- o push-to-talk morreria em silencio.
//
// LockOSThread e essencial aqui. A fila de mensagens e do THREAD: sem travar,
// o DestroyWindow e o PeekMessage poderiam cair em threads diferentes e o
// teste passaria sem testar nada.
func TestDestruirNaoDeixaWMQuitNaFila(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	j, err := criarJanela("LunnaSpeakOverlayTest_"+t.Name(), Size{W: tamanhoDeTeste, H: 120}, 0.9)
	if err != nil {
		t.Fatalf("criarJanela: %v", err)
	}
	j.destruir()

	if !bombear() {
		t.Error("destruir a janela deixou um WM_QUIT na fila do thread")
	}
}

// Um ctx ja cancelado tem de ser respeitado ANTES de montar qualquer coisa.
//
// Este teste mede TEMPO, e e de proposito. O caminho normal do run() sobe um
// servidor HTTP, registra uma classe de janela e chama Embed do WebView2 --
// e foi exatamente o Embed que pendurou o job do CI por dez minutos quando um
// teste chegou aqui sem querer. Verificar o ctx na entrada transforma essa
// corrida de encerramento num retorno imediato.
//
// O timeout vive num select em vez de deixar o teste travar: um teste que
// pendura leva o pacote inteiro junto, que foi o estrago da primeira vez.
func TestRunComContextoCanceladoNaoMontaNada(t *testing.T) {
	ctx, cancelar := context.WithCancel(context.Background())
	cancelar()

	o := New(Options{})
	feito := make(chan error, 1)
	go func() { feito <- o.Run(ctx) }()

	select {
	case err := <-feito:
		if err != nil {
			t.Errorf("Run com ctx cancelado deveria sair limpo, deu %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run com ctx cancelado nao retornou: ele montou janela ou WebView2 antes de olhar o ctx")
	}
}
