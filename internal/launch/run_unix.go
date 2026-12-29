//go:build !windows

package launch

import (
	"os"
	"os/exec"
	"syscall"
)

// detach keeps the game from closing together with the launcher.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// lend gives a file to a program, which has it until it ends.
func lend(cmd *exec.Cmd, f *os.File) { cmd.ExtraFiles = append(cmd.ExtraFiles, f) }

func hideWindow(*exec.Cmd) {}

// stop asks politely. The game saves its world before it closes.
func stop(p *os.Process) error { return p.Signal(syscall.SIGTERM) }
