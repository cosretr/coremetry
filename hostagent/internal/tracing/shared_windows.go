package tracing

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// IsAdmin — is this process elevated, or LocalSystem?
func IsAdmin() (bool, error) { return isAdmin() }

// AgentAccount of the installed agent service, "" when it is not installed.
func AgentAccount() (string, error) { return serviceAccount() }

// MachineVar — a variable of the whole server, "" = none.
func MachineVar(name string) (string, error) { return machineVar(name) }

// NetRelease — the "Release" value of .NET Framework 4, 0 = none.
func NetRelease() (uint32, error) {
	n, err := number(`SOFTWARE\Microsoft\NET Framework Setup\NDP\v4\Full`, "Release")
	return uint32(n), err
}

// TakeLock opens path for this process alone, see takeLock.
func TakeLock(ctx context.Context, path string) (unlock func(), err error) {
	return takeLock(ctx, path)
}

// WatchLog calls seen with the XML of every new entry that fits the query.
func WatchLog(ctx context.Context, channel, query string, seen func(string)) error {
	return watchLog(ctx, channel, query, seen)
}

// QueryLog returns the XML of the entries that fit the query, newest first.
func QueryLog(ctx context.Context, channel, query string) ([]string, error) {
	sys32, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	b, err := run(ctx, time.Minute, filepath.Join(sys32, "wevtutil.exe"), "qe", channel, "/q:"+query,
		"/f:xml", "/rd:true", "/c:"+strconv.Itoa(maxEvents), "/uni:true")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, part := range strings.SplitAfter(text(b), "</Event>") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out, nil
}

// Process — what can be seen of a running process.
type Process struct {
	Exe     string
	Line    string // command line
	Started time.Time
	Modules []string // full paths
}

// ReadProcess looks at one process, 64 or 32 bit.
func ReadProcess(pid uint32) (p Process, err error) {
	h, err := openProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, pid)
	if err != nil {
		return p, err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return p, err
	}
	p.Started = time.Unix(0, created.Nanoseconds())
	if p.Exe, err = imagePath(h); err != nil {
		return p, err
	}
	if p.Line, err = commandLine(h); err != nil {
		return p, err
	}
	p.Modules, err = modules(pid)
	return p, err
}

// Pool — the IIS application pool the process works for, "" = none.
func (p Process) Pool() string {
	sys32, err := windows.GetSystemDirectory()
	if err != nil || !isWorker(p.Exe, sys32) {
		return ""
	}
	pool, _ := poolOf(p.Line)
	return pool
}

var procMappedFile = windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetMappedFileNameW")

// MappedFiles lists the files in the memory of a process, 64 or 32 bit, that
// want takes. .NET may map an assembly without loading it as a module, and
// Modules does not show it then.
func MappedFiles(pid uint32, want func(path string) bool) ([]string, error) {
	h, err := openProcess(windows.PROCESS_QUERY_INFORMATION|windows.PROCESS_VM_READ, pid)
	if err != nil {
		return nil, err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	const image, mapped = 0x1000000, 0x40000 // MEM_IMAGE, MEM_MAPPED
	var out []string
	drives, seen := devices(), map[string]bool{}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	var m windows.MemoryBasicInformation
	var last uintptr
	for at, n := uintptr(0), 0; ; n++ {
		// Fails behind the last address.
		if err := windows.VirtualQueryEx(h, at, &m, unsafe.Sizeof(m)); err != nil {
			if n == 0 {
				return nil, err
			}
			return out, nil
		}
		next := m.BaseAddress + m.RegionSize
		if next <= at {
			return out, nil
		}
		at = next
		if m.Type != image && m.Type != mapped || m.AllocationBase == last {
			continue
		}
		last = m.AllocationBase
		size, _, _ := procMappedFile.Call(uintptr(h), m.AllocationBase, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if size == 0 {
			continue // memory without a file
		}
		path := windows.UTF16ToString(buf[:size])
		for device, drive := range drives {
			if rest, ok := strings.CutPrefix(path, device+`\`); ok {
				path = drive + `\` + rest
				break
			}
		}
		if !seen[path] && want(path) {
			seen[path] = true
			out = append(out, path)
		}
	}
}

// devices — the drive letter of each \Device\HarddiskVolume…
func devices() map[string]string {
	out := map[string]string{}
	buf := make([]uint16, windows.MAX_PATH)
	for c := 'A'; c <= 'Z'; c++ {
		drive := string(c) + ":"
		name, err := windows.UTF16PtrFromString(drive)
		if err != nil {
			continue
		}
		if _, err := windows.QueryDosDevice(name, &buf[0], uint32(len(buf))); err == nil {
			out[windows.UTF16ToString(buf)] = drive
		}
	}
	return out
}

// FileVersion — the product version of a file, "" = it has none.
func FileVersion(path string) string {
	n, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil || n == 0 {
		return ""
	}
	buf := make([]byte, n)
	if windows.GetFileVersionInfo(path, 0, n, unsafe.Pointer(&buf[0])) != nil {
		return ""
	}
	var v *windows.VS_FIXEDFILEINFO
	size := uint32(unsafe.Sizeof(*v))
	if windows.VerQueryValue(unsafe.Pointer(&buf[0]), `\`, unsafe.Pointer(&v), &size) != nil || v == nil {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d.%d", v.ProductVersionMS>>16, v.ProductVersionMS&0xffff, v.ProductVersionLS>>16, v.ProductVersionLS&0xffff)
}
