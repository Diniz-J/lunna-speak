// Package dsp contem o processamento de sinal puro usado pela onda de
// frequencia do pop-up: RMS, pico e energia por banda.
//
// Puro de proposito: nenhuma dependencia de Windows, audio ou UI. E o pacote
// mais facil de testar do projeto e o unico que tem custo por frame relevante.
package dsp

import "math"

// RMS devolve a raiz do valor quadratico medio das amostras, em 0..1.
func RMS(samples []float32) float32 {
	if len(samples) == 0 {
		return 0
	}
	var sum float64
	for _, s := range samples {
		sum += float64(s) * float64(s)
	}
	return float32(math.Sqrt(sum / float64(len(samples))))
}

// Peak devolve a maior magnitude absoluta das amostras.
func Peak(samples []float32) float32 {
	var p float32
	for _, s := range samples {
		if s < 0 {
			s = -s
		}
		if s > p {
			p = s
		}
	}
	return p
}

// Clipping indica saturacao do microfone (amostras no teto). O limiar de 0.99
// evita falso positivo por arredondamento de int16 para float32.
func Clipping(samples []float32) bool { return Peak(samples) >= 0.99 }

// DBFS converte amplitude linear (0..1) em decibeis full-scale, com piso em
// floorDB para nao gerar -Inf na UI.
func DBFS(amp float32, floorDB float64) float64 {
	if amp <= 0 {
		return floorDB
	}
	db := 20 * math.Log10(float64(amp))
	return math.Max(db, floorDB)
}

// NormalizeDB mapeia dBFS em 0..1 usando floorDB como zero. E essa escala, nao
// a linear, que faz a onda "parecer" com o que o ouvido percebe.
func NormalizeDB(db, floorDB float64) float32 {
	if floorDB >= 0 {
		return 0
	}
	v := (db - floorDB) / (0 - floorDB)
	return float32(math.Min(math.Max(v, 0), 1))
}
