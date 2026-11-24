//go:build !windows

package whisper

import "os/exec"

// configureProc nao faz nada fora do Windows.
//
// Este arquivo existe para que `go build ./...` e os testes rodem em Linux no
// CI de desenvolvimento. O app em si so e distribuido para Windows.
func configureProc(cmd *exec.Cmd) {}
