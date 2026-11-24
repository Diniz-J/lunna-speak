package whisper

import (
	"strings"
	"sync"
)

// tailLines e quantas linhas de saida do processo filho ficam guardadas.
// Pouco de proposito: o unico uso e anexar o motivo real da falha ao erro de
// boot ("failed to load model", "invalid model file"), e o whisper-server
// reporta isso nas ultimas linhas.
const tailLines = 20

// tailBuffer guarda as ultimas linhas escritas pelo processo filho.
//
// Implementa io.Writer para ser ligado direto em exec.Cmd.Stdout/Stderr. Isso
// e melhor que StdoutPipe: com pipe, cmd.Wait() fecha o descritor e corre com
// a goroutine que le, e a documentacao do os/exec diz que e incorreto chamar
// Wait antes de as leituras terminarem. Como Writer, o proprio Wait espera a
// copia acabar.
type tailBuffer struct {
	mu sync.Mutex
	// pending acumula bytes de uma linha ainda incompleta entre Writes: o
	// processo filho escreve em pedacos arbitrarios, nao em linhas.
	pending []byte
	lines   []string
	max     int
}

func newTailBuffer(max int) *tailBuffer {
	if max <= 0 {
		max = tailLines
	}
	return &tailBuffer{lines: make([]string, 0, max), max: max}
}

// Write implementa io.Writer. Nunca devolve erro: perder log de diagnostico
// nao pode derrubar o processo filho.
func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.pending = append(t.pending, p...)
	for {
		i := indexByte(t.pending, '\n')
		if i < 0 {
			break
		}
		t.appendLocked(strings.TrimRight(string(t.pending[:i]), "\r"))
		t.pending = t.pending[i+1:]
	}
	// Linha sem fim de linha que cresce demais (barra de progresso com \r, por
	// exemplo): corta para o buffer nao crescer sem limite.
	if len(t.pending) > 8<<10 {
		t.appendLocked(string(t.pending))
		t.pending = t.pending[:0]
	}
	return len(p), nil
}

func (t *tailBuffer) appendLocked(line string) {
	if strings.TrimSpace(line) == "" {
		return
	}
	if len(t.lines) == t.max {
		copy(t.lines, t.lines[1:])
		t.lines = t.lines[:t.max-1]
	}
	t.lines = append(t.lines, line)
}

// String devolve as linhas guardadas, da mais antiga para a mais recente.
func (t *tailBuffer) String() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	out := make([]string, 0, len(t.lines)+1)
	out = append(out, t.lines...)
	if rest := strings.TrimSpace(string(t.pending)); rest != "" {
		out = append(out, rest)
	}
	return strings.Join(out, " | ")
}

func indexByte(b []byte, c byte) int {
	for i := range b {
		if b[i] == c {
			return i
		}
	}
	return -1
}
