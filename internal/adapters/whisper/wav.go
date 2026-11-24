package whisper

import (
	"bytes"
	"encoding/binary"
	"fmt"

	"github.com/Diniz-J/lunna-speak/internal/domain"
)

// EncodeWAV serializa um segmento como WAV PCM 16 bits little-endian.
//
// O whisper-server aceita o WAV por multipart; mandar PCM cru exigiria um
// endpoint que o binario oficial nao expoe. O cabecalho tem 44 bytes fixos.
//
// Amostras fora de [-1, 1] sao limitadas (clamp) em vez de causarem wraparound,
// que soaria como estalo e degradaria a transcricao.
func EncodeWAV(seg domain.Segment) ([]byte, error) {
	if seg.Format.SampleRate <= 0 || seg.Format.Channels <= 0 {
		return nil, fmt.Errorf("whisper.EncodeWAV: formato invalido %+v", seg.Format)
	}
	const bitsPerSample = 16
	n := len(seg.Samples)
	dataSize := n * bitsPerSample / 8
	byteRate := seg.Format.SampleRate * seg.Format.Channels * bitsPerSample / 8
	blockAlign := seg.Format.Channels * bitsPerSample / 8

	buf := bytes.NewBuffer(make([]byte, 0, 44+dataSize))
	w := func(v any) {
		_ = binary.Write(buf, binary.LittleEndian, v)
	}
	buf.WriteString("RIFF")
	w(uint32(36 + dataSize))
	buf.WriteString("WAVEfmt ")
	w(uint32(16)) // tamanho do bloco fmt
	w(uint16(1))  // PCM
	w(uint16(seg.Format.Channels))
	w(uint32(seg.Format.SampleRate))
	w(uint32(byteRate))
	w(uint16(blockAlign))
	w(uint16(bitsPerSample))
	buf.WriteString("data")
	w(uint32(dataSize))

	for _, s := range seg.Samples {
		if s > 1 {
			s = 1
		} else if s < -1 {
			s = -1
		}
		w(int16(s * 32767))
	}
	return buf.Bytes(), nil
}
