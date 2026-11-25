package energy_test

import (
	"math"
	"testing"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/adapters/vad/energy"
	"github.com/Diniz-J/lunna-speak/internal/domain"
)

func frame(amp float32, n int) domain.Frame {
	s := make([]float32, n)
	for i := range s {
		s[i] = amp * float32(math.Sin(float64(i)))
	}
	return domain.Frame{Samples: s}
}

func TestDetectaFalaESilencio(t *testing.T) {
	d := energy.New(-30, 1)
	if fala, _ := d.Process(frame(0.5, 320)); !fala {
		t.Error("amplitude 0.5 deveria contar como fala")
	}
	d.Reset()
	if fala, _ := d.Process(frame(0.0001, 320)); fala {
		t.Error("silencio nao deveria contar como fala")
	}
}

func TestHangoverMantemFalaPorAlgunsFrames(t *testing.T) {
	d := energy.New(-30, 3)
	if fala, _ := d.Process(frame(0.5, 320)); !fala {
		t.Fatal("primeiro frame deveria ser fala")
	}
	// Tres frames de silencio ainda contam como fala (hangover).
	for i := 0; i < 3; i++ {
		if fala, _ := d.Process(frame(0, 320)); !fala {
			t.Fatalf("frame de hangover %d deveria contar como fala", i)
		}
	}
	if fala, _ := d.Process(frame(0, 320)); fala {
		t.Error("apos o hangover deveria virar silencio")
	}
}

func TestResetLimpaHangover(t *testing.T) {
	d := energy.New(-30, 5)
	_, _ = d.Process(frame(0.5, 320))
	d.Reset()
	if fala, _ := d.Process(frame(0, 320)); fala {
		t.Error("Reset deveria zerar o hangover")
	}
}

// --- Trim ---

const (
	// 20 ms a 16 kHz mono: a mesma janela que o Trim usa internamente. Os
	// testes falam em JANELAS para que a intencao nao dependa do numero.
	amostrasPorJanela = 320
	limiarDeTeste     = -45.0

	// New faz max(hangoverFrames, 1): a margem MINIMA e uma janela, mesmo
	// pedindo zero. O clamp existe para o hangover do modo streaming, onde
	// zero significaria cortar no instante em que a energia cai, e vale
	// tambem aqui -- 20 ms de folga e o minimo util para nao comer o ataque
	// de uma plosiva.
	margemMinima = 1
)

// segmento monta um segmento com janelas de silencio e de fala, na ordem
// pedida: `padrao` tem um caractere por janela, '.' para silencio e 'x' para
// fala.
func segmento(padrao string) domain.Segment {
	s := make([]float32, 0, len(padrao)*amostrasPorJanela)
	for _, c := range padrao {
		amp := float32(0)
		if c == 'x' {
			amp = 0.5
		}
		for i := 0; i < amostrasPorJanela; i++ {
			// Senoide: silencio exato (zeros) seria -inf dB e nao exercitaria
			// o piso do DBFS.
			v := amp * float32(math.Sin(float64(i)*0.3))
			if amp == 0 {
				v = 0.0005 * float32(math.Sin(float64(i)*0.3)) // ruido de fundo
			}
			s = append(s, v)
		}
	}
	return domain.Segment{Samples: s, Format: domain.CanonicalFormat(), StartedAt: instante}
}

var instante = time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)

// janelas devolve quantas janelas inteiras cabem no segmento.
func janelas(s domain.Segment) int { return len(s.Samples) / amostrasPorJanela }

// O ganho que justifica a funcao: o silencio das pontas sai do audio que vai
// ao motor, e a inferencia do whisper cresce com a duracao.
func TestTrimCortaSilencioDasPontas(t *testing.T) {
	d := energy.New(limiarDeTeste, 0) // vira margemMinima
	in := segmento("....xxxx....")
	out := d.Trim(in)

	quer := 4 + 2*margemMinima
	if got := janelas(out); got != quer {
		t.Errorf("deveria sobrar a fala mais a margem: %d janelas, quer %d", got, quer)
	}
	if out.Duration() >= in.Duration() {
		t.Errorf("o segmento deveria encolher: %v -> %v", in.Duration(), out.Duration())
	}
}

// A MARGEM E O QUE IMPEDE O ESTRAGO: a energia de uma plosiva inicial sobe
// depois do silencio de oclusao, entao cortar exatamente na primeira janela
// com fala come o comeco da palavra.
func TestTrimAfastaOCorteComAMargem(t *testing.T) {
	curta := energy.New(limiarDeTeste, margemMinima).Trim(segmento("....xxxx...."))
	larga := energy.New(limiarDeTeste, margemMinima+2).Trim(segmento("....xxxx...."))

	if janelas(larga) != janelas(curta)+4 {
		t.Errorf("duas janelas a mais de margem deveriam somar 4 no total: %d contra %d",
			janelas(larga), janelas(curta))
	}
}

// Uma pausa no meio da frase e INFORMACAO: o whisper usa o silencio para
// decidir pontuacao e fronteira de palavra. Costurar os pedacos faria o motor
// receber um audio que ninguem falou.
func TestTrimNaoRecortaOMeio(t *testing.T) {
	d := energy.New(limiarDeTeste, 0)
	in := segmento("..xx....xx..")
	out := d.Trim(in)

	// Da primeira fala (janela 2) a ultima (janela 9) sao 8 janelas, com o
	// silencio do meio inteiro dentro, mais a margem dos dois lados.
	quer := 8 + 2*margemMinima
	if got := janelas(out); got != quer {
		t.Errorf("a pausa do meio deveria sobreviver: %d janelas, quer %d", got, quer)
	}
}

// Toque acidental no atalho. O detector nao decide o que fazer -- devolve
// vazio, e a politica e de quem chama.
func TestTrimDevolveVazioQuandoNaoHaFala(t *testing.T) {
	out := energy.New(limiarDeTeste, 2).Trim(segmento("........"))
	if len(out.Samples) != 0 {
		t.Errorf("deveria devolver vazio, devolveu %d amostras", len(out.Samples))
	}
}

// Um segmento pode ter minutos de audio: copia-lo para economizar latencia
// seria contraditorio.
func TestTrimNaoCopiaOAudio(t *testing.T) {
	in := segmento("....xxxx....")
	out := energy.New(limiarDeTeste, 0).Trim(in)
	if len(out.Samples) == 0 {
		t.Fatal("recorte vazio")
	}
	// Escrever no resultado tem de aparecer na entrada: e o mesmo array.
	out.Samples[0] = 0.12345
	achou := false
	for _, v := range in.Samples {
		if v == 0.12345 {
			achou = true
			break
		}
	}
	if !achou {
		t.Error("o recorte copiou o audio em vez de devolver um subslice")
	}
}

// O carimbo de tempo acompanha o corte: um StartedAt parado poria no historico
// um horario que nao corresponde ao audio guardado.
func TestTrimAndaComOStartedAt(t *testing.T) {
	in := segmento("....xxxx....")
	out := energy.New(limiarDeTeste, 0).Trim(in)

	// Quatro janelas de silencio, menos a margem: tres janelas de 20 ms.
	quer := instante.Add(time.Duration(4-margemMinima) * 20 * time.Millisecond)
	if !out.StartedAt.Equal(quer) {
		t.Errorf("StartedAt = %v, quer %v", out.StartedAt, quer)
	}
}

// Decidir por uma janela incompleta seria decidir por ruido.
func TestTrimDeixaIntactoOSegmentoMenorQueUmaJanela(t *testing.T) {
	in := domain.Segment{
		Samples: make([]float32, amostrasPorJanela-1),
		Format:  domain.CanonicalFormat(),
	}
	out := energy.New(limiarDeTeste, 2).Trim(in)
	if len(out.Samples) != len(in.Samples) {
		t.Errorf("deveria devolver intacto: %d, quer %d", len(out.Samples), len(in.Samples))
	}
}

// Segmento sem formato (SampleRate zero) nao pode entrar em divisao por zero.
func TestTrimComFormatoVazioNaoQuebra(t *testing.T) {
	in := domain.Segment{Samples: make([]float32, 1000)}
	out := energy.New(limiarDeTeste, 2).Trim(in)
	if len(out.Samples) != 1000 {
		t.Errorf("sem formato, deveria devolver intacto: %d", len(out.Samples))
	}
}
