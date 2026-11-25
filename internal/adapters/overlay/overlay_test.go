package overlay_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/adapters/overlay"
)

// --- posicionamento ---
//
// Area util de exemplo: 1920x1080 com 40px de barra de tarefas embaixo.
var areaPadrao = overlay.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1040}

var tamanhoPopup = overlay.Size{W: 380, H: 120}

func TestBottomCenterCentralizaEDeixaMargem(t *testing.T) {
	p := overlay.Place(overlay.PositionBottomCenter, areaPadrao, tamanhoPopup, overlay.Point{})
	if quer := (1920 - 380) / 2; p.X != quer {
		t.Errorf("X = %d, quer %d (centralizado)", p.X, quer)
	}
	if p.Y+tamanhoPopup.H > areaPadrao.Bottom {
		t.Errorf("o pop-up invade a barra de tarefas: Y=%d + H=%d > %d", p.Y, tamanhoPopup.H, areaPadrao.Bottom)
	}
	if p.Y+tamanhoPopup.H == areaPadrao.Bottom {
		t.Error("o pop-up ficou colado na borda; a margem existe para ele nao cobrir o que esta ali")
	}
}

func TestTopCenterFicaEmCima(t *testing.T) {
	p := overlay.Place(overlay.PositionTopCenter, areaPadrao, tamanhoPopup, overlay.Point{})
	if quer := (1920 - 380) / 2; p.X != quer {
		t.Errorf("X = %d, quer %d", p.X, quer)
	}
	if p.Y <= areaPadrao.Top {
		t.Errorf("Y = %d: deveria ter margem do topo", p.Y)
	}
	if p.Y > areaPadrao.Top+100 {
		t.Errorf("Y = %d: longe demais do topo", p.Y)
	}
}

// near-cursor posiciona ABAIXO e a direita do ponteiro, como um tooltip:
// sobre o cursor esconderia o ponto de insercao enquanto a pessoa fala para
// escrever ali.
func TestNearCursorNaoCobreOCursor(t *testing.T) {
	c := overlay.Point{X: 800, Y: 400}
	p := overlay.Place(overlay.PositionNearCursor, areaPadrao, tamanhoPopup, c)
	if p.X <= c.X || p.Y <= c.Y {
		t.Errorf("pop-up em (%d,%d) cobre o cursor em (%d,%d)", p.X, p.Y, c.X, c.Y)
	}
}

// O caso que mais quebra na pratica: cursor perto da borda. O pop-up tem de
// entrar inteiro na tela, senao fica invisivel e sem como ser resgatado.
func TestNearCursorNaBordaNaoVazaDaTela(t *testing.T) {
	casos := []struct {
		nome   string
		cursor overlay.Point
	}{
		{"canto inferior direito", overlay.Point{X: 1915, Y: 1035}},
		{"canto superior esquerdo", overlay.Point{X: 0, Y: 0}},
		{"borda direita", overlay.Point{X: 1919, Y: 500}},
		{"borda inferior", overlay.Point{X: 900, Y: 1039}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			p := overlay.Place(overlay.PositionNearCursor, areaPadrao, tamanhoPopup, c.cursor)
			if p.X < areaPadrao.Left || p.X+tamanhoPopup.W > areaPadrao.Right {
				t.Errorf("vaza na horizontal: X=%d W=%d area=[%d,%d]",
					p.X, tamanhoPopup.W, areaPadrao.Left, areaPadrao.Right)
			}
			if p.Y < areaPadrao.Top || p.Y+tamanhoPopup.H > areaPadrao.Bottom {
				t.Errorf("vaza na vertical: Y=%d H=%d area=[%d,%d]",
					p.Y, tamanhoPopup.H, areaPadrao.Top, areaPadrao.Bottom)
			}
		})
	}
}

// Monitor secundario a ESQUERDA do primario tem coordenadas negativas. Tratar
// a area como se comecasse em zero jogaria o pop-up para o monitor errado.
func TestMonitorComCoordenadaNegativa(t *testing.T) {
	area := overlay.Rect{Left: -1920, Top: -200, Right: 0, Bottom: 880}
	p := overlay.Place(overlay.PositionBottomCenter, area, tamanhoPopup, overlay.Point{})
	if p.X < area.Left || p.X+tamanhoPopup.W > area.Right {
		t.Errorf("X=%d fora da area [%d,%d]", p.X, area.Left, area.Right)
	}
	if p.X >= 0 {
		t.Errorf("X=%d: caiu no monitor primario em vez do secundario", p.X)
	}
}

// Area util MENOR que o pop-up (monitor minusculo, DPI alto). O que sobra para
// fora tem de ser a parte de baixo e da direita, para o canto superior
// esquerdo -- onde fica o indicador de estado -- continuar visivel.
func TestAreaMenorQueOPopupPreservaOCantoSuperiorEsquerdo(t *testing.T) {
	area := overlay.Rect{Left: 0, Top: 0, Right: 200, Bottom: 80}
	p := overlay.Place(overlay.PositionBottomCenter, area, tamanhoPopup, overlay.Point{})
	if p.X != area.Left || p.Y != area.Top {
		t.Errorf("(%d,%d): com a area menor que o pop-up, ele deveria encostar em (%d,%d)",
			p.X, p.Y, area.Left, area.Top)
	}
}

// Posicao desconhecida na config nao pode deixar o pop-up fora da tela; cai no
// padrao.
func TestPosicaoDesconhecidaCaiNoPadrao(t *testing.T) {
	p := overlay.Place("canto-do-arco-iris", areaPadrao, tamanhoPopup, overlay.Point{})
	padrao := overlay.Place(overlay.PositionBottomCenter, areaPadrao, tamanhoPopup, overlay.Point{})
	if p != padrao {
		t.Errorf("%v, quer o padrao %v", p, padrao)
	}
}

// --- servidor de assets ---

func arquivosDeTeste() fstest.MapFS {
	return fstest.MapFS{
		"overlay/index.html":       &fstest.MapFile{Data: []byte("<!doctype html><p>pop-up")},
		"overlay/webview2-shim.js": &fstest.MapFile{Data: []byte("globalThis.runtime = {}")},
		"shared/base.css":          &fstest.MapFile{Data: []byte(":root{}")},
	}
}

func TestAssetServerServeOsArquivosDaInterface(t *testing.T) {
	s, err := overlay.StartAssetServer(arquivosDeTeste())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	for _, caminho := range []string{"overlay/index.html", "shared/base.css", "overlay/webview2-shim.js"} {
		resp, err := http.Get(s.URL(caminho))
		if err != nil {
			t.Fatalf("GET %s: %v", caminho, err)
		}
		corpo, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s devolveu %d", caminho, resp.StatusCode)
		}
		if len(corpo) == 0 {
			t.Errorf("%s veio vazio", caminho)
		}
	}
}

// O WebView2 guarda cache entre execucoes. Sem no-store, atualizar o app
// deixaria o pop-up desenhando o HTML da versao anterior -- um bug que so
// aparece depois de uma atualizacao.
func TestAssetServerProibeCache(t *testing.T) {
	s, err := overlay.StartAssetServer(arquivosDeTeste())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	resp, err := http.Get(s.URL("overlay/index.html"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Errorf("Cache-Control = %q, quer no-store", cc)
	}
}

// O servidor expoe o historico de ditados pela interface: escutar fora do
// loopback seria expor isso para a rede.
func TestAssetServerEscutaSoNoLoopback(t *testing.T) {
	s, err := overlay.StartAssetServer(arquivosDeTeste())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	if origem := s.Origin(); !strings.HasPrefix(origem, "http://127.0.0.1:") {
		t.Errorf("origem = %q, quer 127.0.0.1", origem)
	}
}

// Porta efemera, nao fixa: uma porta fixa colidiria com outra instancia do app
// ou com qualquer outro programa.
func TestDoisServidoresNaoColidem(t *testing.T) {
	a, err := overlay.StartAssetServer(arquivosDeTeste())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })

	b, err := overlay.StartAssetServer(arquivosDeTeste())
	if err != nil {
		t.Fatalf("o segundo servidor deveria subir numa porta propria: %v", err)
	}
	t.Cleanup(func() { _ = b.Close() })

	if a.Origin() == b.Origin() {
		t.Errorf("os dois subiram na mesma origem %q", a.Origin())
	}
}

func TestAssetServerFechaLimpo(t *testing.T) {
	s, err := overlay.StartAssetServer(arquivosDeTeste())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if _, err := http.Get(s.URL("overlay/index.html")); err == nil {
		t.Error("o servidor continuou respondendo depois do Close")
	}
}

// --- ciclo de vida ---

// Fora do Windows o pop-up recusa de forma explicita, em vez de fingir que
// subiu. Isso e o que mantem o desenvolvimento em Linux honesto.
func TestRunForaDoWindows(t *testing.T) {
	if testing.Short() {
		t.Skip("curto")
	}
	o := overlay.New(overlay.Options{Assets: arquivosDeTeste()})
	err := o.Run(contextoCancelado())
	if err == nil {
		t.Skip("rodando em Windows: este teste cobre o stub das outras plataformas")
	}
}

// Show, Hide e Post NAO podem bloquear quem chama, mesmo sem Run no ar: eles
// sao chamados do orquestrador, e travar ali pararia o ditado por causa de uma
// janela decorativa.
func TestShowHidePostNuncaBloqueiam(t *testing.T) {
	o := overlay.New(overlay.Options{Assets: arquivosDeTeste()})

	feito := make(chan struct{})
	go func() {
		defer close(feito)
		// Muito mais que a capacidade da fila: tem de descartar, nao travar.
		for i := 0; i < 500; i++ {
			o.Show()
			o.Hide()
			o.Post("audio.levels", map[string]any{"rms": 0.5})
		}
	}()

	select {
	case <-feito:
	case <-timeoutDeUmSegundo():
		t.Fatal("Show/Hide/Post travaram sem Run no ar")
	}
}

// --- auxiliares ---

func contextoCancelado() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

func timeoutDeUmSegundo() <-chan time.Time { return time.After(time.Second) }
