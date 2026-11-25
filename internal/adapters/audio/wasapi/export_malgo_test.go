//go:build malgo

package wasapi

import "github.com/gen2brain/malgo"

// UsarBackendNuloNoTeste troca o backend do miniaudio pelo nulo, que simula um
// dispositivo e entrega silencio sem nenhum hardware.
//
// E o que permite testar a captura de verdade neste repositorio: o laco de
// callback, o downmix, a reamostragem, o recorte em frames, o descarte por
// consumidor lento e o ciclo de vida do dispositivo rodam todos, sem
// microfone e sem Windows. O que o backend nulo NAO da e audio com conteudo:
// ele produz silencio, entao nada aqui afirma qualidade de sinal.
//
// Devolve a funcao que restaura o valor de producao.
func UsarBackendNuloNoTeste() func() {
	anterior := backends
	backends = []malgo.Backend{malgo.BackendNull}
	return func() { backends = anterior }
}
