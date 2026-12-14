//go:build windows

package worker

import (
	"os/exec"
	"syscall"
	"unsafe"
)

var kernel = syscall.NewLazyDLL("kernel32.dll")

type processGroup syscall.Handle

// Start suspended so even a wrapper's first child belongs to the job.
func startGroup(cmd *exec.Cmd) (processGroup, error) {
	job, _, err := kernel.NewProc("CreateJobObjectW").Call(0, 0)
	if job == 0 {
		return 0, err
	}
	group := processGroup(job)
	ok := false
	defer func() {
		if !ok {
			group.kill()
		}
	}()
	// JOBOBJECT_EXTENDED_LIMIT_INFORMATION, JobObjectLimitFlags at offset 16.
	var info [144]byte
	info[17] = 0x20 // JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	size := uintptr(144)
	if unsafe.Sizeof(uintptr(0)) == 4 {
		size = 112
	}
	if r, _, e := kernel.NewProc("SetInformationJobObject").Call(job, 9, uintptr(unsafe.Pointer(&info)), size); r == 0 {
		return 0, e
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 4, HideWindow: true}
	if e := cmd.Start(); e != nil {
		return 0, e
	}
	defer func() {
		if !ok {
			cmd.Process.Kill()
			cmd.Wait()
		}
	}()
	pid := uint32(cmd.Process.Pid)
	proc, e := syscall.OpenProcess(0x101, false, pid)
	if e != nil {
		return 0, e
	}
	defer syscall.CloseHandle(proc)
	if r, _, e := kernel.NewProc("AssignProcessToJobObject").Call(job, uintptr(proc)); r == 0 {
		return 0, e
	}
	snapshot, e := syscall.CreateToolhelp32Snapshot(4, 0)
	if e != nil {
		return 0, e
	}
	defer syscall.CloseHandle(snapshot)
	var entry [7]uint32
	entry[0] = uint32(unsafe.Sizeof(entry))
	for fn := "Thread32First"; ; fn = "Thread32Next" {
		r, _, err := kernel.NewProc(fn).Call(uintptr(snapshot), uintptr(unsafe.Pointer(&entry)))
		if r == 0 {
			return 0, err
		}
		if entry[3] != pid {
			continue
		}
		thread, _, err := kernel.NewProc("OpenThread").Call(2, 0, uintptr(entry[2]))
		if thread == 0 {
			return 0, err
		}
		defer syscall.CloseHandle(syscall.Handle(thread))
		if n, _, err := kernel.NewProc("ResumeThread").Call(thread); uint32(n) == 0xffffffff {
			return 0, err
		}
		ok = true
		return group, nil
	}
}
func (g processGroup) terminate(force bool) bool { return !force }
func (g processGroup) kill()                     { syscall.CloseHandle(syscall.Handle(g)) }
