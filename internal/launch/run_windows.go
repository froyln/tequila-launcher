package launch

import (
	"os"
	"os/exec"
	"syscall"
)

const noWindow = 0x08000000

// detach keeps the game from closing together with the launcher.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | noWindow}
}

func hideWindow(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: noWindow} }

func stop(p *os.Process) error { return p.Kill() }
