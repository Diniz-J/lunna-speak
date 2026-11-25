//go:build !windows

package whisper

import "os/exec"

// Fora do Windows nao existe Job Object. O supervisor derruba o processo com
// Kill, o que basta para o uso real (desenvolvimento e CI em Linux) mas NAO da
// a garantia de "morre junto com o pai em caso de crash" que o Windows da — e
// e por isso que o app so e distribuido para Windows.
//
// Estes arquivos existem para que `go build ./...` e os testes rodem em Linux,
// como todo codigo de plataforma do projeto.

func configureProc(cmd *exec.Cmd) {}

func createJob() (uintptr, error) { return 0, nil }

func assignJob(job uintptr, cmd *exec.Cmd) error { return nil }

func closeJob(job uintptr) {}
