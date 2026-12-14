//go:build !windows

package worker

import (
	"os/exec"
	"syscall"
)

type processGroup int

func startGroup(cmd *exec.Cmd) (processGroup, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	return processGroup(cmd.Process.Pid), nil
}
func (g processGroup) terminate(force bool) bool {
	syscall.Kill(-int(g), syscall.SIGTERM)
	return true
}
func (g processGroup) kill() { syscall.Kill(-int(g), syscall.SIGKILL) }
