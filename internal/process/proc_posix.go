//go:build !windows

package process

import (
	"os/exec"
	"syscall"
)

type Group int

func Start(cmd *exec.Cmd) (Group, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	return Group(cmd.Process.Pid), nil
}
func (g Group) Terminate(force bool) bool {
	syscall.Kill(-int(g), syscall.SIGTERM)
	return true
}
func (g Group) Kill() { syscall.Kill(-int(g), syscall.SIGKILL) }
