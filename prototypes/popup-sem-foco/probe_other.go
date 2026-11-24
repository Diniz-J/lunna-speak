//go:build !windows

package main

import "errors"

// probe nao existe fora do Windows: o experimento mede comportamento de foco
// do gerenciador de janelas do Windows, e nao ha equivalente para simular.
//
// Este arquivo existe para que `go build ./...` e o CI continuem passando em
// Linux, como todo adaptador de plataforma do projeto.
func probe(options) (result, error) {
	return result{}, errors.New("este experimento roda apenas no Windows: compile e execute em uma sessao grafica do Windows 10/11 (ver prototypes/popup-sem-foco/README.md)")
}
