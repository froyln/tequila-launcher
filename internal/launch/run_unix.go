//go:build !windows

package launch

import (
	"os"
	"os/exec"
	"syscall"
)

// detach keeps the game from closing together with the launcher.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

func hideWindow(*exec.Cmd) {}

// stop asks politely. The game saves its world before it closes.
func stop(p *os.Process) error { return p.Signal(syscall.SIGTERM) }
