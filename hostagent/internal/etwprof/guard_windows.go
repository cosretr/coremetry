//go:build windows

package etwprof

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// own takes the name that says "a profile is being taken". Windows drops the
// name when its last holder ends, however it ends: a session without the name
// has nobody to close it.
func own() (windows.Handle, error) {
	n, _ := windows.UTF16PtrFromString(ownerName)
	h, err := windows.CreateMutex(nil, false, n)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		_ = windows.CloseHandle(h)
		return 0, ErrBusy
	}
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return 0, ErrBusy // held by an account we may not look into: alive
	}
	return h, err
}

// ownWait gives a profile that is just ending the time to end.
func ownWait(d time.Duration) (windows.Handle, error) {
	for end := time.Now().Add(d); ; time.Sleep(100 * time.Millisecond) {
		h, err := own()
		if !errors.Is(err, ErrBusy) || time.Now().After(end) {
			return h, err
		}
	}
}

// backupPath — where Windows keeps the events of a real-time session nobody
// reads. Only the system account can open the folder; Windows deletes the
// file when the session is stopped.
func backupPath() string {
	return filepath.Join(os.Getenv("windir"), "System32", "LogFiles", "WMI", "RtBackup", "EtwRT"+SessionName+".etl")
}

func removeBackup() bool {
	if _, err := os.Stat(backupPath()); err != nil {
		return false
	}
	return os.Remove(backupPath()) == nil
}

// sweep closes a session nobody owns. It is what the start of a profile, the
// start of the service, "disable" and "uninstall" all do.
func sweep(force bool) Swept {
	var out Swept
	h, err := own()
	if errors.Is(err, ErrBusy) && !force {
		out.Alive = true
		return out
	}
	if err == nil {
		defer func() { _ = windows.CloseHandle(h) }()
	}
	switch _, code := control(ctlStop); code {
	case 0:
		out.Session = true
	case errNoSession:
	default:
		out.Err = fmt.Errorf("%w (%d)", code, uint32(code))
	}
	out.File = removeBackup()
	out.Markers = removeMarkers()
	return out
}

func system32(exe string) string { return filepath.Join(os.Getenv("windir"), "System32", exe) }

func markerDir() string { return filepath.Join(os.Getenv("windir"), "Temp") }

const markerPrefix = "coremetry-profiler-"

// removeMarkers takes away what windows that died left.
func removeMarkers() int {
	left, _ := filepath.Glob(filepath.Join(markerDir(), markerPrefix+"*.run"))
	n := 0
	for _, f := range left {
		if os.Remove(f) == nil {
			n++
		}
	}
	return n
}

// guard is the independent stop of one window: a process of Windows' own
// programs that ends the session after a fixed time whatever becomes of this
// program and of everything it started. It works only while the marker file
// of its window is there, so one that is left over cannot touch a later
// window.
//
// The other ways were measured and dropped (docs/agent/iis-profiling-plan.md):
// a second process of ours dies with the process tree, a size limit on a file
// does not end a real-time session, the service is not always running.
type guard struct {
	marker, signal string
	started, done  bool
}

func newGuard() *guard {
	return &guard{
		marker: filepath.Join(markerDir(), fmt.Sprintf("%s%d-%d.run", markerPrefix, os.Getpid(), time.Now().UnixNano())),
		signal: fmt.Sprintf("CoremetryProfiler%d", os.Getpid()),
	}
}

// start sets the helper up. It is not a child of this process (the one in
// between ends at once), has no window and no part in this console.
func (g *guard) start(secs int) error {
	line, err := helperLine(filepath.Join(os.Getenv("windir"), "System32"), g.marker, g.signal, secs)
	if err != nil {
		return err
	}
	if err := os.WriteFile(g.marker, nil, 0o600); err != nil {
		return err
	}
	g.started = true
	const noWindow = 0x08000000
	var last error
	for _, flags := range []uint32{noWindow | windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_BREAKAWAY_FROM_JOB | windows.HIGH_PRIORITY_CLASS, noWindow | windows.CREATE_NEW_PROCESS_GROUP | windows.HIGH_PRIORITY_CLASS} {
		cmd := exec.Command(system32("cmd.exe"))
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: line, CreationFlags: flags}
		if last = cmd.Run(); last == nil {
			return nil
		}
	}
	_ = os.Remove(g.marker)
	g.started = false
	return last
}

// end takes the marker away: from now on the helper does nothing. Then the
// helper itself is ended, so that no process of ours is left after a window
// that went well.
func (g *guard) end() {
	if g.done || !g.started {
		return
	}
	g.done = true
	_ = os.Remove(g.marker)
	endHelpers(g.signal)
}

// endHelpers ends the waitfor.exe of this window. When that fails the helper
// stays until its time and then finds no marker.
func endHelpers(signal string) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return
	}
	defer func() { _ = windows.CloseHandle(snap) }()
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if !strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), "waitfor.exe") {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE, false, e.ProcessID)
		if err != nil {
			continue
		}
		if line, err := commandLine(h); err == nil && hasWord(line, signal) {
			_ = windows.TerminateProcess(h, 0)
		}
		_ = windows.CloseHandle(h)
	}
}

func commandLine(h windows.Handle) (string, error) {
	for size := uint32(4096); size <= 1<<20; size *= 2 {
		buf := make([]uint64, size/8) // aligned for the header
		var n uint32
		err := windows.NtQueryInformationProcess(h, windows.ProcessCommandLineInformation, unsafe.Pointer(&buf[0]), size, &n)
		if errors.Is(err, windows.STATUS_INFO_LENGTH_MISMATCH) {
			continue
		}
		if err != nil {
			return "", err
		}
		s := (*windows.NTUnicodeString)(unsafe.Pointer(&buf[0])).String() // points into buf
		runtime.KeepAlive(buf)
		return s, nil
	}
	return "", errors.New("command line too long")
}
