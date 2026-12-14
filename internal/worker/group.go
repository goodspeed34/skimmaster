package worker

import (
	"os/exec"
	"skimmaster/internal/process"
)

type processGroup struct{ process.Group }

func startGroup(c *exec.Cmd) (processGroup, error) {
	g, e := process.Start(c)
	return processGroup{g}, e
}
func (g processGroup) kill()                     { g.Kill() }
func (g processGroup) terminate(force bool) bool { return g.Terminate(force) }
