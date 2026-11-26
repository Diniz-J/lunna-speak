package overlay

// Calculo de posicao do pop-up. Puro e sem Win32 de proposito: e a parte que
// mais erra (monitor secundario com coordenada negativa, barra de tarefas
// lateral, pop-up maior que a area util) e a que mais barato se testa.

// Rect e um retangulo em coordenadas de tela, no formato do Win32: Right e
// Bottom sao EXCLUSIVOS, e as coordenadas podem ser negativas num monitor a
// esquerda do principal.
type Rect struct {
	Left, Top, Right, Bottom int
}

// Width devolve a largura do retangulo.
func (r Rect) Width() int { return r.Right - r.Left }

// Height devolve a altura do retangulo.
func (r Rect) Height() int { return r.Bottom - r.Top }

// Point e um ponto em coordenadas de tela.
type Point struct{ X, Y int }

// Size e o tamanho do pop-up em pixels fisicos.
type Size struct{ W, H int }

// Posicoes aceitas em ui.overlay.position (ver docs/CONFIG.md).
const (
	PositionBottomCenter = "bottom-center"
	PositionTopCenter    = "top-center"
	PositionNearCursor   = "near-cursor"
)

// margemDaBorda e a folga entre o pop-up e a borda da area util.
//
// Nao e estetica: o pop-up e sempre-no-topo e sem foco, entao encostado na
// borda ele cobriria a barra de tarefas (ou o que estiver ali) sem que o
// usuario consiga move-lo.
const margemDaBorda = 24

// offsetDoCursor afasta o pop-up do ponteiro no modo near-cursor.
//
// Abaixo e a direita, como um tooltip: colocar o pop-up SOBRE o cursor
// esconderia o ponto de insercao justamente enquanto a pessoa fala para
// escrever ali.
const (
	offsetCursorX = 16
	offsetCursorY = 24
)

// Place calcula a posicao do pop-up dentro da area util.
//
// area e a area de trabalho do monitor (sem a barra de tarefas), nao a tela
// inteira. cursor so e usado em PositionNearCursor.
//
// O resultado e SEMPRE contido na area util: uma posicao que jogaria o pop-up
// para fora e corrigida, porque uma janela sem foco e sem borda fora da tela
// seria invisivel e impossivel de resgatar pelo usuario.
func Place(posicao string, area Rect, tamanho Size, cursor Point) Point {
	var p Point
	switch posicao {
	case PositionTopCenter:
		p = Point{
			X: area.Left + (area.Width()-tamanho.W)/2,
			Y: area.Top + margemDaBorda,
		}
	case PositionNearCursor:
		p = Point{X: cursor.X + offsetCursorX, Y: cursor.Y + offsetCursorY}
	default: // PositionBottomCenter e qualquer valor inesperado
		p = Point{
			X: area.Left + (area.Width()-tamanho.W)/2,
			Y: area.Bottom - tamanho.H - margemDaBorda,
		}
	}
	return conter(p, area, tamanho)
}

// conter empurra o pop-up para dentro da area util.
//
// A ordem importa: primeiro encosta no limite inferior/direito, depois no
// superior/esquerdo. Assim, quando o pop-up e MAIOR que a area (monitor
// minusculo, ou DPI alto com area util pequena), o que sobra para fora e a
// parte de baixo e da direita, e o canto superior esquerdo -- onde fica o
// indicador de estado -- continua visivel.
func conter(p Point, area Rect, tamanho Size) Point {
	if limite := area.Right - tamanho.W; p.X > limite {
		p.X = limite
	}
	if limite := area.Bottom - tamanho.H; p.Y > limite {
		p.Y = limite
	}
	if p.X < area.Left {
		p.X = area.Left
	}
	if p.Y < area.Top {
		p.Y = area.Top
	}
	return p
}

// escalarPorDpi converte um tamanho em unidades logicas (96 dpi) para pixels
// fisicos do monitor.
//
// POR QUE ISTO PASSOU A SER NECESSARIO. Ate o executavel ganhar manifest
// (ADR-015), o processo era DPI-unaware: o Windows mentia sobre a tela e
// ESTICAVA a janela ao compor. O pop-up de 440x132 aparecia com 660x198 numa
// tela a 150% sem ninguem pedir -- borrado, mas do tamanho certo. Com o
// manifest nao ha mais esticamento, e sem esta conta o pop-up sairia um terco
// menor justamente nas telas boas.
//
// O WebView2 nao precisa de ajuda do lado de dentro: ele detecta a escala do
// monitor e aplica em RasterizationScale, entao o documento continua medindo
// 440x132 em pixels de CSS. O que ele NAO faz e redimensionar o controle
// quando a janela hospedeira muda de tamanho -- isso e com quem chama.
//
// DPI invalido (zero, negativo) vira 96: a origem e uma chamada Win32 que
// pode falhar, e cair no tamanho logico e o mesmo comportamento de antes.
func escalarPorDpi(s Size, dpi int) Size {
	if dpi <= 0 {
		dpi = 96
	}
	// Arredonda em vez de truncar: a 150% a altura de 132 da 198 exatos, mas
	// 125% sobre 132 da 171,25 -- truncar perderia um pixel em cada eixo, e
	// o cartao tem borda arredondada que denuncia isso.
	return Size{
		W: (s.W*dpi + 48) / 96,
		H: (s.H*dpi + 48) / 96,
	}
}
