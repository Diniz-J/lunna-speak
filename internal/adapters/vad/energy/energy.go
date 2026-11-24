// Package energy e um detector de atividade de voz por energia.
//
// PREVISTO NA ARQUITETURA, NAO IMPLEMENTADO (desligado por padrao).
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

// TrimSilence recorta silencio do inicio e do fim de um segmento.
//
// TODO(impl): varrer o segmento em janelas do tamanho do frame, achar o
// primeiro e o ultimo indice com fala e devolver o subslice (sem copia).
func TrimSilence(seg domain.Segment, thresholdDB float64) domain.Segment {
	return seg
}
