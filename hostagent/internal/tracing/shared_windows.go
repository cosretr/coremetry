package tracing

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"time"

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
