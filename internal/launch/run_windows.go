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

// lend gives a file to a program, which has it until it ends. It comes after
// detach.
func lend(cmd *exec.Cmd, f *os.File) {
	h := syscall.Handle(f.Fd())
	if syscall.SetHandleInformation(h, syscall.HANDLE_FLAG_INHERIT, syscall.HANDLE_FLAG_INHERIT) == nil {
		cmd.SysProcAttr.AdditionalInheritedHandles = append(cmd.SysProcAttr.AdditionalInheritedHandles, h)
	}
}

func hideWindow(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: noWindow} }

func stop(p *os.Process) error { return p.Kill() }
