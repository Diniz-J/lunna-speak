//go:build windows

package whisper

import (
	"fmt"
	"os/exec"
	"unsafe"

	"golang.org/x/sys/windows"
)

// configureProc aplica as decisoes de processo filho especificas do Windows:
//
//   - CREATE_NO_WINDOW: sem console preto piscando a cada boot;
//   - CREATE_BREAKAWAY_FROM_JOB NAO e usado: queremos justamente ficar no job;
//   - HideWindow como cinto de seguranca para binarios que criam janela.
func configureProc(cmd *exec.Cmd) {
	cmd.SysProcAttr = &windows.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
}

// Assercao de layout verificada pelo COMPILADOR: a struct vai por ponteiro
// para SetInformationJobObject com o tamanho em bytes, e um layout divergente
// faria o Windows ler lixo em LimitFlags — silenciosamente deixando de matar o
// processo filho, que e exatamente a garantia que queremos.
var _ [unsafe.Sizeof(windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{})]byte = [144]byte{}

// createJob cria um Job Object com JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE.
//
// E isso que garante que o whisper-server morre junto com o app, inclusive em
// crash nosso: quando o nosso processo termina, o Windows fecha todos os
// handles, o ultimo handle do job vai embora e o kernel mata a arvore. Sem
// isso, um crash deixaria um orfao segurando 1-3 GB e o arquivo do modelo.
func createJob() (uintptr, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, fmt.Errorf("CreateJobObject: %w", err)
	}

	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		windows.CloseHandle(job)
		return 0, fmt.Errorf("SetInformationJobObject: %w", err)
	}
	return uintptr(job), nil
}

// assignJob coloca o processo filho dentro do job.
//
// Existe uma janela entre cmd.Start() e esta chamada em que o filho esta fora
// do job. Fechar essa janela exigiria criar o processo suspenso e retomar
// depois, e o os/exec nao expoe o handle da thread para fazer o ResumeThread.
// Quem chama trata a falha derrubando o filho, entao o pior caso e um boot
// recusado, nao um orfao.
func assignJob(job uintptr, cmd *exec.Cmd) error {
	if job == 0 || cmd.Process == nil {
		return nil
	}
	h, err := windows.OpenProcess(
		windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE,
		false,
		uint32(cmd.Process.Pid),
	)
	if err != nil {
		return fmt.Errorf("OpenProcess(%d): %w", cmd.Process.Pid, err)
	}
	defer windows.CloseHandle(h)

	if err := windows.AssignProcessToJobObject(windows.Handle(job), h); err != nil {
		return fmt.Errorf("AssignProcessToJobObject: %w", err)
	}
	return nil
}

// closeJob fecha o handle do job, o que mata a arvore de processos dentro dele.
func closeJob(job uintptr) {
	if job == 0 {
		return
	}
	windows.CloseHandle(windows.Handle(job))
}
