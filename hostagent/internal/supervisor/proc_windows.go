//go:build windows

package supervisor

import (
	"log"
	"os/exec"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// prepare: no console window for the child.
func prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}

// attach puts the child in a job object with KILL_ON_JOB_CLOSE, so a
// crashed or killed agent never leaves an orphan Collector behind (the
// next agent start would otherwise run a second one). Failure is logged
// and tolerated: supervision still works, only the orphan guard is lost.
func attach(cmd *exec.Cmd, logger *log.Logger) func() {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		logger.Printf("job object: %v (orphan guard off)", err)
		return func() {}
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		logger.Printf("job object limits: %v (orphan guard off)", err)
		_ = windows.CloseHandle(job)
		return func() {}
	}
	ph, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		logger.Printf("open collector process: %v (orphan guard off)", err)
		_ = windows.CloseHandle(job)
		return func() {}
	}
	defer func() { _ = windows.CloseHandle(ph) }()
	if err := windows.AssignProcessToJobObject(job, ph); err != nil {
		logger.Printf("assign job object: %v (orphan guard off)", err)
		_ = windows.CloseHandle(job)
		return func() {}
	}
	return func() { _ = windows.CloseHandle(job) }
}

// stop terminates the child. A console-less child of a service cannot be
// sent CTRL_BREAK, so there is no graceful path in Faz 1: in-memory
// exporter queue contents are lost on service stop (bounded, K2).
func stop(cmd *exec.Cmd, done <-chan error, grace time.Duration) {
	_ = cmd.Process.Kill()
	select {
	case <-done:
	case <-time.After(grace):
	}
}
