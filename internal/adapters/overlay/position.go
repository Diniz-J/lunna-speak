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
