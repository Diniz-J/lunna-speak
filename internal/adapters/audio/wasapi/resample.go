package wasapi

// DownmixToMono soma os canais intercalados e divide pela quantidade.
//
// Fica neste pacote porque e parte do contrato do adaptador de captura (o
// pipeline recebe mono), mas e pura e testavel sem cgo.
//
// in e intercalado (L,R,L,R...). out deve ter len(in)/channels.
func DownmixToMono(in []float32, channels int, out []float32) []float32 {
	if channels <= 1 {
		return in
	}
	frames := len(in) / channels
	if cap(out) < frames {
		out = make([]float32, frames)
	}
	out = out[:frames]
	inv := 1 / float32(channels)
	for i := 0; i < frames; i++ {
		var sum float32
		base := i * channels
		for c := 0; c < channels; c++ {
			sum += in[base+c]
		}
		out[i] = sum * inv
	}
	return out
}

// ResampleLinear reamostra por interpolacao linear.
//
// Escolha consciente: interpolacao linear, nao um filtro polifase. O whisper
// trabalha em 16 kHz e a fala tem pouca energia acima de 8 kHz; o aliasing
// introduzido e inaudivel para o modelo, e a alternativa custaria CPU dentro
// do callback de audio. Se o benchmark de WER mostrar perda atribuivel a isso,
// a troca por um filtro FIR fica isolada nesta funcao.
func ResampleLinear(in []float32, inRate, outRate int, out []float32) []float32 {
	if inRate == outRate || len(in) == 0 {
		return in
	}
	ratio := float64(inRate) / float64(outRate)
	n := int(float64(len(in)) / ratio)
	if cap(out) < n {
		out = make([]float32, n)
	}
	out = out[:n]
	for i := 0; i < n; i++ {
		pos := float64(i) * ratio
		idx := int(pos)
		frac := float32(pos - float64(idx))
		if idx+1 >= len(in) {
			out[i] = in[len(in)-1]
			continue
		}
		out[i] = in[idx]*(1-frac) + in[idx+1]*frac
	}
	return out
}
