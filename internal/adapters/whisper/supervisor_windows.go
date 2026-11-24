//go:build windows

package whisper

import (
	"os/exec"

	"golang.org/x/sys/windows"
)

// configureProc aplica as decisoes de processo filho especificas do Windows:
//
//   - CREATE_NO_WINDOW: sem console preto piscando a cada boot;
//   - CREATE_BREAKAWAY_FROM_JOB nao e usado: queremos justamente ficar no job;
//   - HideWindow como cinto de seguranca para binarios que criam janela.
//
// TODO(impl): criar o Job Object com
// JOBOBJECT_EXTENDED_LIMIT_INFORMATION.BasicLimitInformation.LimitFlags =
// JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE, atribuir o processo com
// AssignProcessToJobObject e guardar o handle em s.job. Fechar o handle (ou
// morrer) mata o whisper-server junto.
func configureProc(cmd *exec.Cmd) {
	cmd.SysProcAttr = &windows.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
}
