//go:build windows

package tracing

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
)

// server is this Windows machine.
type server struct {
	mu    sync.Mutex // rounds of this process
	sys32 string
}

// NewSystem returns the IIS of this machine.
func NewSystem() System {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		dir = `C:\Windows\System32`
	}
	return &server{sys32: dir}
}

func (s *server) config(name string) string { return filepath.Join(s.sys32, `inetsrv\config`, name) }
func (s *server) appcmd() string            { return filepath.Join(s.sys32, `inetsrv\appcmd.exe`) }

// lockFile — one for the machine: the service and the console commands. It
// lies next to the file it protects, where only administrators can create or
// open anything. A named mutex could be created first by any program of any
// user, who would then keep the agent from taking a pool back.
const lockFile = "coremetry-agent.lock"

// lockWait — a round takes seconds; the first one, which unpacks and
// registers the package, a few minutes.
const lockWait = 5 * time.Minute

func (s *server) Locked(ctx context.Context, f func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if admin, err := isAdmin(); err != nil || !admin {
		return f() // it will find out itself and write nothing
	}
	unlock, err := takeLock(ctx, s.config(lockFile))
	if err != nil {
		return fmt.Errorf("lock: %w", err)
	}
	defer unlock()
	return f()
}

// takeLock opens path for itself alone. Windows closes and deletes the file
// with the handle, also when the process dies.
func takeLock(ctx context.Context, path string) (unlock func(), err error) {
	// Not even readable for others: an open file cannot be had alone.
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;SY)(A;;FA;;;BA)")
	if err != nil {
		return nil, err
	}
	sa := &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	start, denied := time.Now(), 0
	for {
		h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE|windows.DELETE, 0, sa,
			windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_DELETE_ON_CLOSE, 0)
		switch {
		case err == nil:
			return func() { _ = windows.CloseHandle(h) }, nil
		case errors.Is(err, windows.ERROR_PATH_NOT_FOUND):
			return func() {}, nil // no IIS, or no state yet: nothing to protect
		case errors.Is(err, windows.ERROR_SHARING_VIOLATION):
			denied = 0
		case errors.Is(err, windows.ERROR_ACCESS_DENIED) && denied < 25:
			denied++ // it is just being deleted; not for five seconds, though
		default:
			return nil, err
		}
		if time.Since(start) > lockWait {
			return nil, errors.New("another coremetry-agent is at work")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func isAdmin() (bool, error) {
	sid, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return false, err
	}
	return windows.Token(0).IsMember(sid) // false for a prompt that is not elevated
}

func (s *server) Facts() (Facts, error) {
	var f Facts
	var err error
	if f.Host, err = os.Hostname(); err != nil {
		return f, err
	}
	if f.Admin, err = isAdmin(); err != nil || !f.Admin {
		return f, err
	}
	b, err := os.ReadFile(s.config("redirection.config"))
	if err == nil {
		f.SharedConfig, err = sharedConfig(b)
	} else if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err != nil {
		return f, err
	}
	if f.ServiceAccount, err = serviceAccount(); err != nil {
		return f, err
	}
	iis, err := number(`SOFTWARE\Microsoft\InetStp`, "MajorVersion")
	if err != nil {
		return f, err
	}
	net, err := NetRelease()
	if err != nil {
		return f, err
	}
	f.IISMajor, f.NetRelease = int(iis), net
	for _, svc := range []string{"W3SVC", "WAS"} {
		vars, err := serviceEnv(svc)
		if err != nil {
			return f, err
		}
		f.Env = append(f.Env, EnvSource{svc + " servisi", vars})
	}
	machine := EnvSource{Where: "makine"}
	for _, name := range []string{varProfiler, varSQLText} {
		v, err := machineVar(name)
		if err != nil {
			return f, err
		}
		machine.Vars = append(machine.Vars, iispool.Var{Name: name, Value: v})
	}
	f.Env = append(f.Env, machine)
	return f, nil
}

// serviceAccount of the agent, "" when it is not installed.
func serviceAccount() (string, error) {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return "", err
	}
	defer func() { _ = windows.CloseServiceHandle(scm) }()
	name, err := windows.UTF16PtrFromString(evlog.Source) // also the service's name
	if err != nil {
		return "", err
	}
	h, err := windows.OpenService(scm, name, windows.SERVICE_QUERY_CONFIG)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	svc := &mgr.Service{Name: evlog.Source, Handle: h}
	defer svc.Close()
	c, err := svc.Config()
	if err != nil {
		return "", err
	}
	if c.ServiceStartName == "" {
		return "LocalSystem", nil
	}
	return c.ServiceStartName, nil
}

// open — the 64-bit view, nil when the key does not exist.
func open(path string) (*registry.Key, error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &k, nil
}

// number — 0 when it is not there.
func number(path, name string) (uint64, error) {
	k, err := open(path)
	if k == nil {
		return 0, err
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue(name)
	if errors.Is(err, registry.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf(`%s\%s: %w`, path, name, err)
	}
	return v, nil
}

func serviceEnv(service string) ([]iispool.Var, error) {
	path := `SYSTEM\CurrentControlSet\Services\` + service
	k, err := open(path)
	if k == nil {
		return nil, err
	}
	defer k.Close()
	lines, _, err := k.GetStringsValue("Environment")
	if errors.Is(err, registry.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf(`%s\Environment: %w`, path, err)
	}
	var out []iispool.Var
	for _, l := range lines {
		if n, v, ok := strings.Cut(l, "="); ok {
			out = append(out, iispool.Var{Name: n, Value: v})
		}
	}
	return out, nil
}

func machineVar(name string) (string, error) {
	k, err := open(`SYSTEM\CurrentControlSet\Control\Session Manager\Environment`)
	if k == nil {
		return "", err
	}
	defer k.Close()
	v, _, err := k.GetStringValue(name)
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	return v, err
}

func (s *server) ReadConfig() ([]byte, error) {
	b, err := readHealed(winFiles{}, s.config("applicationHost.config"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoIIS
	}
	return b, err
}

func (s *server) ReplaceConfig(old, next []byte, mend func([]byte) []byte) error {
	return swap(winFiles{}, s.config("applicationHost.config"), old, next, mend)
}

type winFiles struct{ osFiles }

var procReplaceFile = windows.NewLazySystemDLL("kernel32.dll").NewProc("ReplaceFileW")

func (winFiles) Read(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	return b, orBusy(err)
}

func (winFiles) Replace(target, with, backup string) error {
	t, err1 := windows.UTF16PtrFromString(target)
	w, err2 := windows.UTF16PtrFromString(with)
	b, err3 := windows.UTF16PtrFromString(backup)
	if err := errors.Join(err1, err2, err3); err != nil {
		return err
	}
	if r, _, e := procReplaceFile.Call(uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(w)), uintptr(unsafe.Pointer(b)), 0, 0, 0); r == 0 {
		return fmt.Errorf("replace %s: %w", target, orBusy(e))
	}
	return nil
}

// orBusy marks the errors after which both files are still where they were.
func orBusy(err error) error {
	for _, e := range []error{windows.ERROR_SHARING_VIOLATION, windows.ERROR_LOCK_VIOLATION, windows.ERROR_USER_MAPPED_FILE, windows.ERROR_UNABLE_TO_REMOVE_REPLACED} {
		if errors.Is(err, e) {
			return fmt.Errorf("%w: %w", errBusy, err)
		}
	}
	return err
}

// run starts a Windows tool without a window and returns what it prints.
func run(ctx context.Context, limit time.Duration, exe string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	var out, bad bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &bad
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		said := strings.Join(strings.Fields(oem(append(bad.Bytes(), out.Bytes()...))), " ")
		if len(said) > 300 {
			said = strings.ToValidUTF8(said[:300], "") + "…"
		}
		return nil, fmt.Errorf("%s %s: %w: %s", filepath.Base(exe), args[0], err, said)
	}
	return out.Bytes(), nil
}

// oem — console output that is not UTF-8 or UTF-16 is in the OEM code page.
func oem(b []byte) string {
	if s := text(b); strings.ToValidUTF8(s, "") == s || len(b) == 0 {
		return s
	}
	const cpOEM = 1
	n, err := windows.MultiByteToWideChar(cpOEM, 0, &b[0], int32(len(b)), nil, 0)
	if err != nil || n == 0 {
		return strings.ToValidUTF8(string(b), "?")
	}
	u := make([]uint16, n)
	if _, err := windows.MultiByteToWideChar(cpOEM, 0, &b[0], int32(len(b)), &u[0], n); err != nil {
		return strings.ToValidUTF8(string(b), "?")
	}
	return windows.UTF16ToString(u)
}

func (s *server) CheckConfig(ctx context.Context) error {
	_, err := run(ctx, time.Minute, s.appcmd(), "list", "config", "-section:system.applicationHost/applicationPools")
	return err
}

func (s *server) PoolStates(ctx context.Context) (map[string]PoolState, error) {
	b, err := run(ctx, time.Minute, s.appcmd(), "list", "apppool", "/xml")
	if err != nil {
		return nil, err
	}
	return poolStates([]byte(oem(b)))
}

func (s *server) RecyclePool(ctx context.Context, pool string) error {
	_, err := run(ctx, time.Minute, s.appcmd(), "recycle", "apppool", "/apppool.name:"+pool)
	return err
}

func (s *server) Application(dir string, ours func(string) bool) (AppFiles, error) {
	full, err := registry.ExpandString(dir)
	if err != nil {
		return AppFiles{}, err
	}
	return inspect(full, ours)
}

// maxEvents per query, newest first: a pool in trouble shows in far fewer.
const maxEvents = 2000

func (s *server) Events(ctx context.Context, since time.Time) ([]Event, error) {
	ask := func(log, query string) ([]Event, error) {
		b, err := run(ctx, time.Minute, filepath.Join(s.sys32, "wevtutil.exe"), "qe", log, "/q:"+query,
			"/f:xml", "/rd:true", "/c:"+strconv.Itoa(maxEvents), "/uni:true")
		if err != nil {
			return nil, err
		}
		return parseEvents(b)
	}
	was, err := ask("System", eventQuery("Microsoft-Windows-WAS", since, evDisabled, evDied, evFatal, evUnread, evNoRead))
	if err != nil || len(was) == 0 {
		return nil, err
	}
	// Only adds the name of the module that crashed.
	app, err := ask("Application", eventQuery("Application Error", since, evAppError))
	if err != nil {
		app = nil
	}
	return append(was, app...), nil
}

func (s *server) Workers() ([]Worker, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = windows.CloseHandle(snap) }()
	var out []Worker
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if !strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), "w3wp.exe") {
			continue
		}
		w, ok, werr := s.worker(e.ProcessID)
		if werr != nil {
			return nil, fmt.Errorf("w3wp.exe %d: %w", e.ProcessID, werr)
		}
		if ok {
			out = append(out, w)
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	return out, nil
}

// worker reads one process; false = it is gone, or not one of IIS.
func (s *server) worker(pid uint32) (Worker, bool, error) {
	w := Worker{PID: pid}
	h, err := openProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, pid)
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return w, false, nil
	}
	if err != nil {
		return w, false, err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	gone := func() bool {
		var code uint32
		const stillActive = 259
		return windows.GetExitCodeProcess(h, &code) == nil && code != stillActive
	}
	var ok bool
	if w.Pool, ok, err = PoolOf(h, s.sys32); err != nil {
		return w, false, unless(gone(), err)
	}
	if !ok {
		return w, false, nil
	}
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return w, false, err
	}
	w.Started = time.Unix(0, created.Nanoseconds())
	if w.Modules, err = modules(pid); err != nil {
		if gone() {
			return w, false, nil
		}
		w.Err = err.Error()
	}
	return w, true, nil
}

// PoolOf — the IIS pool a w3wp.exe works for; false = not one of IIS. h needs
// PROCESS_QUERY_LIMITED_INFORMATION, sys32 is the system folder.
func PoolOf(h windows.Handle, sys32 string) (string, bool, error) {
	exe, err := imagePath(h)
	if err != nil {
		return "", false, err
	}
	if !isWorker(exe, sys32) {
		return "", false, nil
	}
	line, err := commandLine(h)
	if err != nil {
		return "", false, err
	}
	pool, ok := poolOf(line)
	return pool, ok, nil
}

// isWorker — only the real one, 64 or 32 bit; anybody can call a program
// w3wp.exe.
func isWorker(exe, sys32 string) bool {
	return strings.EqualFold(exe, filepath.Join(sys32, `inetsrv\w3wp.exe`)) ||
		strings.EqualFold(exe, filepath.Join(filepath.Dir(sys32), `SysWOW64\inetsrv\w3wp.exe`))
}

func unless(gone bool, err error) error {
	if gone {
		return nil
	}
	return err
}

// openProcess tries as it is, then with the debug privilege an elevated
// administrator has but must switch on.
func openProcess(access, pid uint32) (windows.Handle, error) {
	h, err := windows.OpenProcess(access, false, pid)
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		debugPrivilege()
		h, err = windows.OpenProcess(access, false, pid)
	}
	return h, err
}

var debugPrivilege = sync.OnceFunc(func() {
	var t windows.Token
	if windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &t) != nil {
		return
	}
	defer t.Close()
	name, err := windows.UTF16PtrFromString("SeDebugPrivilege")
	if err != nil {
		return
	}
	p := windows.Tokenprivileges{PrivilegeCount: 1}
	p.Privileges[0].Attributes = windows.SE_PRIVILEGE_ENABLED
	if windows.LookupPrivilegeValue(nil, name, &p.Privileges[0].Luid) == nil {
		_ = windows.AdjustTokenPrivileges(t, false, &p, 0, nil, nil)
	}
})

func imagePath(h windows.Handle) (string, error) {
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return "", err
	}
	return windows.UTF16ToString(buf[:n]), nil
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

// modules lists every module, of a 32-bit process too.
func modules(pid uint32) ([]string, error) {
	h, err := openProcess(windows.PROCESS_QUERY_INFORMATION|windows.PROCESS_VM_READ, pid)
	if err != nil {
		return nil, err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var list []windows.Handle
	for try := 0; ; try++ {
		buf := make([]windows.Handle, 1024<<min(try, 4))
		size := uint32(len(buf)) * uint32(unsafe.Sizeof(buf[0]))
		var need uint32
		err := windows.EnumProcessModulesEx(h, &buf[0], size, &need, windows.LIST_MODULES_ALL)
		if err == nil && need <= size {
			list = buf[:need/uint32(unsafe.Sizeof(buf[0]))]
			break
		}
		if try == 8 {
			if err == nil {
				err = errors.New("too many modules")
			}
			return nil, err
		}
		if err != nil { // the process is just loading or unloading something
			time.Sleep(100 * time.Millisecond)
		}
	}
	out := make([]string, 0, len(list))
	path := make([]uint16, windows.MAX_LONG_PATH)
	for _, m := range list {
		if err := windows.GetModuleFileNameEx(h, m, &path[0], uint32(len(path))); err != nil {
			continue // unloaded since
		}
		out = append(out, windows.UTF16ToString(path))
	}
	if len(out) == 0 {
		return nil, errors.New("no module could be read")
	}
	return slices.Clip(out), nil
}
