// Package energy e um detector de atividade de voz por energia.
//
// Desligado por padrao (audio.vad.enabled): no push-to-talk o ditado funciona
// sem ele, e um recorte mal calibrado custa a primeira silaba -- um estrago
// pior que o silencio que ele economiza.
//
// Escolha de abordagem: limiar de energia com histerese (hangover), nao um
// modelo (Silero VAD). Motivos:
//   - no push-to-talk o usuario JA delimita a fala; o VAD aqui so serve para
//     (a) recortar silencio das pontas e (b) descartar toque acidental no
//     atalho. Para isso, energia basta;
//   - um modelo custaria mais um runtime (ONNX) e mais um download de peso,
//     dobrando a superficie de instalacao por ganho marginal.
//
// Se o benchmark mostrar que o recorte por energia atrapalha em ambiente
// ruidoso, a troca fica isolada atras de ports.VoiceActivityDetector.
package energy

import (
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/dsp"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Detector implementa ports.VoiceActivityDetector.
type Detector struct {
	thresholdDB    float64
	hangoverFrames int
	// remaining conta quantos frames ainda contam como fala apos a energia
	// cair (evita cortar o fim das palavras).
	remaining int
}

var _ ports.VoiceActivityDetector = (*Detector)(nil)

// New cria o detector. thresholdDB tipicamente -45; hangoverFrames = hangover
// em ms dividido pelo tamanho do frame.
func New(thresholdDB float64, hangoverFrames int) *Detector {
	return &Detector{thresholdDB: thresholdDB, hangoverFrames: max(hangoverFrames, 1)}
}

// janelaDeAnalise e o tamanho da janela usada por Trim.
//
// 20 ms e o mesmo tamanho do frame que vem do microfone, e nao e coincidencia:
// o limiar foi calibrado para a energia media de 20 ms de audio. Analisar numa
// janela diferente mudaria o significado do mesmo thresholdDB -- janelas
// curtas pegam o pico de uma consoante, longas diluem a fala no silencio em
// volta.
const janelaDeAnalise = 20 * time.Millisecond

// Reset implementa ports.VoiceActivityDetector.
func (d *Detector) Reset() { d.remaining = 0 }

// Process implementa ports.VoiceActivityDetector.
//
// Alocacao zero: usa apenas dsp.RMS sobre o slice recebido.
func (d *Detector) Process(f domain.Frame) (bool, float32) {
	rms := dsp.RMS(f.Samples)
	db := dsp.DBFS(rms, -120)
	if db >= d.thresholdDB {
		d.remaining = d.hangoverFrames
		return true, rms
	}
	if d.remaining > 0 {
		d.remaining--
		return true, rms
	}
	return false, rms
}

// Trim implementa ports.VoiceActivityDetector.
//
// Recorta silencio das PONTAS -- nunca do meio. Uma pausa no meio da frase e
// informacao: o whisper usa o silencio para decidir pontuacao e fronteira de
// palavra, e costurar os pedacos faria o motor receber um audio que ninguem
// falou.
//
// O QUE ISSO ECONOMIZA. No push-to-talk o usuario aperta, pensa, fala, para de
// falar e so entao solta. As duas pontas costumam ter algumas centenas de
// milissegundos de nada, e a inferencia do whisper cresce com a duracao do
// audio: o que for cortado aqui sai direto da latencia que o usuario sente
// (R-03).
//
// A MARGEM E O QUE IMPEDE O ESTRAGO. O recorte se afasta do limite detectado
// pelo mesmo hangover usado na deteccao por frame: a energia de uma plosiva
// inicial ("p", "t", "k") sobe depois do silencio de oclusao, entao cortar
// exatamente na primeira janela com fala come o comeco da palavra. Com a
// margem, o pior caso e sobrar silencio -- que custa tempo, nao texto.
//
// SEM COPIA: devolve um subslice do mesmo array. O segmento pode ter minutos
// de audio, e copia-lo para economizar latencia seria contraditorio.
//
// Devolve um segmento VAZIO quando nao ha nenhuma janela acima do limiar. E o
// toque acidental no atalho, e quem decide o que fazer com isso e o
// orquestrador -- nao cabe ao detector inventar politica.
func (d *Detector) Trim(seg domain.Segment) domain.Segment {
	n := seg.Format.FrameSamples(janelaDeAnalise)
	if n <= 0 || len(seg.Samples) == 0 {
		return seg
	}
	// Segmento menor que uma janela: nao ha o que varrer, e decidir por uma
	// janela incompleta seria decidir por ruido.
	if len(seg.Samples) < n {
		return seg
	}

	janelas := len(seg.Samples) / n
	primeira, ultima := -1, -1
	for i := 0; i < janelas; i++ {
		db := dsp.DBFS(dsp.RMS(seg.Samples[i*n:(i+1)*n]), -120)
		if db < d.thresholdDB {
			continue
		}
		if primeira < 0 {
			primeira = i
		}
		ultima = i
	}

	if primeira < 0 {
		vazio := seg
		vazio.Samples = seg.Samples[:0]
		return vazio
	}

	margem := d.hangoverFrames
	ini := max(primeira-margem, 0) * n
	fim := min((ultima+1+margem)*n, len(seg.Samples))

	out := seg
	out.Samples = seg.Samples[ini:fim]
	// StartedAt acompanha o corte: o segmento passa a comecar mais tarde, e um
	// carimbo de tempo que nao andasse junto poria no historico um horario que
	// nao corresponde ao audio guardado.
	out.StartedAt = seg.StartedAt.Add(seg.Format.Duration(ini))
	return out
}
