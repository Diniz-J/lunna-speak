package whisper

import (
	"encoding/binary"
	"testing"

	"github.com/Diniz-J/lunna-speak/internal/domain"
)

func TestEncodeWAVCabecalhoEDados(t *testing.T) {
	seg := domain.Segment{
		Samples: []float32{0, 1, -1, 0.5},
		Format:  domain.CanonicalFormat(),
	}
	b, err := EncodeWAV(seg)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) != 44+4*2 {
		t.Fatalf("tamanho = %d, quer %d", len(b), 44+8)
	}
	if string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		t.Fatalf("cabecalho invalido: %q", b[:12])
	}
	if sr := binary.LittleEndian.Uint32(b[24:28]); sr != 16000 {
		t.Errorf("sample rate = %d", sr)
	}
	if ch := binary.LittleEndian.Uint16(b[22:24]); ch != 1 {
		t.Errorf("canais = %d", ch)
	}
	// Clamp: 1.0 -> 32767, -1.0 -> -32767.
	if v := int16(binary.LittleEndian.Uint16(b[46:48])); v != 32767 {
		t.Errorf("amostra 1.0 = %d", v)
	}
	if v := int16(binary.LittleEndian.Uint16(b[48:50])); v != -32767 {
		t.Errorf("amostra -1.0 = %d", v)
	}
}

func TestEncodeWAVFormatoInvalido(t *testing.T) {
	if _, err := EncodeWAV(domain.Segment{}); err == nil {
		t.Fatal("formato zerado deveria falhar")
	}
}

func TestEncodeWAVLimitaAmostrasForaDeFaixa(t *testing.T) {
	seg := domain.Segment{Samples: []float32{3, -7}, Format: domain.CanonicalFormat()}
	b, err := EncodeWAV(seg)
	if err != nil {
		t.Fatal(err)
	}
	if v := int16(binary.LittleEndian.Uint16(b[44:46])); v != 32767 {
		t.Errorf("3.0 deveria saturar em 32767, got %d", v)
	}
	if v := int16(binary.LittleEndian.Uint16(b[46:48])); v != -32767 {
		t.Errorf("-7.0 deveria saturar em -32767, got %d", v)
	}
}

func TestParseResponseVerboseJSON(t *testing.T) {
	raw := []byte(`{
	  "text": " rodar o kubectl apply ",
	  "language": "pt",
	  "segments": [
	    {"start": 0.0, "end": 1.2, "text": " rodar o kubectl apply ", "no_speech_prob": 0.01}
	  ]
	}`)
	res, err := parseResponse(raw, "ggml-small")
	if err != nil {
		t.Fatal(err)
	}
	if res.Transcript.Text != "rodar o kubectl apply" {
		t.Errorf("text = %q", res.Transcript.Text)
	}
	if res.ModelID != "ggml-small" {
		t.Errorf("modelID = %q", res.ModelID)
	}
	if len(res.Transcript.Phrases) != 1 {
		t.Fatalf("frases = %d", len(res.Transcript.Phrases))
	}
	if res.Transcript.Phrases[0].End.Milliseconds() != 1200 {
		t.Errorf("end = %v", res.Transcript.Phrases[0].End)
	}
}

func TestParseResponseMontaTextoDosSegmentos(t *testing.T) {
	raw := []byte(`{"text":"","language":"pt","segments":[{"text":"primeiro"},{"text":"segundo"}]}`)
	res, err := parseResponse(raw, "m")
	if err != nil {
		t.Fatal(err)
	}
	if res.Transcript.Text != "primeiro segundo" {
		t.Errorf("text = %q", res.Transcript.Text)
	}
}

// O whisper-server escreve cada segmento seguido de "\n" no campo `text`. Sem
// remover, o ditado e colado com um paragrafo a cada poucas palavras. O espaco
// entre palavras ja vem no comeco do segmento, e um segmento pode comecar no
// meio de uma palavra: nao se acrescenta nada no lugar da quebra.
func TestParseResponseDevolveTextoContinuo(t *testing.T) {
	raw := []byte(`{"text":" conferir os\n logs do deplo\nyment que reinicia\n","language":"pt",
	  "segments":[{"text":" conferir os"},{"text":" logs do deplo"},{"text":"yment que reinicia"}]}`)
	res, err := parseResponse(raw, "m")
	if err != nil {
		t.Fatal(err)
	}
	if quer := "conferir os logs do deployment que reinicia"; res.Transcript.Text != quer {
		t.Errorf("text = %q, quer %q", res.Transcript.Text, quer)
	}
}

func TestParseResponseJSONInvalido(t *testing.T) {
	if _, err := parseResponse([]byte("nao e json"), "m"); err == nil {
		t.Fatal("deveria falhar")
	}
}
