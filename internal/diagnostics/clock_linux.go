package diagnostics

import "syscall"

func clockStatus() string {
	var t syscall.Timex
	state, err := syscall.Adjtimex(&t)
	if err != nil {
		return "unknown"
	}
	if state == 5 || t.Status&0x40 != 0 {
		return "unsynchronized"
	}
	return "kernel synchronized"
}
