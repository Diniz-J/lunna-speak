// Package instancia impede que o app rode duas vezes na mesma sessao.
//
// Cada instancia sobe o proprio whisper-server, com mais de 1 GB de memoria
// confirmada. Como fechar a janela so a esconde, reabrir o app empilhava
// processos. Ver docs/DECISOES.md, ADR-017.
package instancia

import "errors"

// ErrJaAberta indica que outra instancia detem a trava. Ela ja foi avisada
// para se mostrar; quem recebe este erro so precisa sair.
var ErrJaAberta = errors.New("o lunna-speak ja esta aberto")
