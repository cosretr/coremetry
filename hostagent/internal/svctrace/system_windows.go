package svctrace

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

// server is this Windows machine.
type server struct {
	round sync.Mutex // of this process
	mu    sync.Mutex
	held  map[process]windows.Handle // see Ended
}

// NewSystem returns the services of this machine.
func NewSystem() System { return &server{held: map[process]windows.Handle{}} }

const (
	servicesKey = `SYSTEM\CurrentControlSet\Services`
	envValue    = "Environment"
	lockFile    = "service-tracing.lock"
	provider    = "Service Control Manager"
)

func (s *server) Locked(ctx context.Context, dir string, f func() error) error {
	s.round.Lock()
	defer s.round.Unlock()
	if admin, err := tracing.IsAdmin(); err != nil || !admin {
		return f() // it will find out itself and write nothing
	}
	unlock, err := tracing.TakeLock(ctx, filepath.Join(dir, lockFile))
	if err != nil {
		return fmt.Errorf("lock: %w", err)
	}
	defer unlock()
	return f()
}

func (s *server) Facts() (f Facts, err error) {
	if f.Host, err = os.Hostname(); err != nil {
		return f, err
	}
	if f.Admin, err = tracing.IsAdmin(); err != nil {
		return f, err
	}
	if f.ServiceAccount, err = tracing.AgentAccount(); err != nil {
		return f, err
	}
	f.Boot = time.Now().Add(-windows.DurationSinceBoot())
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return f, fmt.Errorf("server variables: %w", err)
	}
	defer k.Close()
	names, err := k.ReadValueNames(0)
	if err != nil {
		return f, fmt.Errorf("server variables: %w", err)
	}
	for _, n := range names {
		if up := strings.ToUpper(n); up != varJava && !strings.HasPrefix(up, "OTEL_") {
			continue
		}
		v, _, err := k.GetStringValue(n)
		if err != nil {
			return f, fmt.Errorf("server variable %s: %w", n, err)
		}
		f.Machine = append(f.Machine, Var{n, v})
	}
	return f, nil
}

func (s *server) Services(ctx context.Context, names []string, java bool) ([]Service, error) {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT|windows.SC_MANAGER_ENUMERATE_SERVICE)
	if err != nil {
		return nil, err
	}
	m := &mgr.Mgr{Handle: scm}
	defer func() { _ = m.Disconnect() }()
	procs, err := snapshot()
	if err != nil {
		return nil, fmt.Errorf("processes: %w", err)
	}
	var out []Service
	for _, n := range names {
		x, ok, err := s.service(m, n)
		if err != nil {
			return nil, err
		}
		if ok {
			x.look(procs)
			out = append(out, x)
		}
	}
	if !java {
		return out, nil
	}
	every, err := m.ListServices()
	if err != nil {
		return nil, err
	}
	for _, n := range every {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if slices.ContainsFunc(names, func(o string) bool { return same(o, n) }) {
			continue
		}
		// What cannot be read is not shown: nobody has asked for it.
		if x, ok, err := s.service(m, n); err == nil && ok && x.Single && x.PID != 0 {
			if x.look(procs); len(x.Java) > 0 {
				out = append(out, x)
			}
		}
	}
	return out, nil
}

// service reads one with the least rights; false = there is none.
func (s *server) service(m *mgr.Mgr, name string) (x Service, ok bool, err error) {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return x, false, err
	}
	h, err := windows.OpenService(m.Handle, n, windows.SERVICE_QUERY_CONFIG|windows.SERVICE_QUERY_STATUS)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) || errors.Is(err, windows.ERROR_INVALID_NAME) {
		return x, false, nil
	}
	if err != nil {
		return x, false, fmt.Errorf("service %s: %w", name, err)
	}
	o := &mgr.Service{Name: name, Handle: h}
	defer o.Close()
	c, err := o.Config()
	if err != nil {
		return x, false, fmt.Errorf("service %s: %w", name, err)
	}
	st, err := o.Query()
	if err != nil {
		return x, false, fmt.Errorf("service %s: %w", name, err)
	}
	x = Service{Name: name, Display: c.DisplayName, PID: st.ProcessId, State: Between,
		Single: c.ServiceType&^windows.SERVICE_INTERACTIVE_PROCESS == windows.SERVICE_WIN32_OWN_PROCESS}
	switch st.State {
	case svc.Stopped:
		x.State, x.PID = Stopped, 0
	case svc.Running:
		x.State = Running
	}
	if x.Env, err = readEnv(name); err != nil {
		return x, false, fmt.Errorf("service %s: %w", name, err)
	}
	x.Settings = procrun(name)
	return x, true, nil
}

// procrun — the Java options that Apache Commons Daemon (Tomcat) keeps for a
// service; it is a 32-bit view also on 64-bit Windows.
func procrun(service string) []string {
	var out []string
	for _, sub := range []string{`Java`, ``} {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Apache Software Foundation\Procrun 2.0\`+service+`\Parameters\`+sub, registry.QUERY_VALUE|registry.WOW64_32KEY)
		if err != nil {
			continue
		}
		for _, v := range []string{"Options", "Options9", "Environment"} {
			if texts, _, err := k.GetStringsValue(v); err == nil {
				out = append(out, texts...)
			}
		}
		_ = k.Close()
	}
	return out
}

func openService(name string, access uint32) (registry.Key, error) {
	return registry.OpenKey(registry.LOCAL_MACHINE, servicesKey+`\`+name, access|registry.WOW64_64KEY)
}

func readEnv(name string) (Value, error) {
	k, err := openService(name, registry.QUERY_VALUE)
	if err != nil {
		return Value{}, err
	}
	defer k.Close()
	return envOf(k)
}

func envOf(k registry.Key) (Value, error) {
	buf := make([]byte, 4096)
	for {
		n, typ, err := k.GetValue(envValue, buf)
		switch {
		case errors.Is(err, registry.ErrNotExist):
			return Value{}, nil
		case errors.Is(err, registry.ErrShortBuffer):
			buf = make([]byte, max(n, 2*len(buf)))
			continue
		case err != nil:
			return Value{}, fmt.Errorf("%s: %w", envValue, err)
		}
		return Value{Exists: true, Type: typ, Data: bytes.Clone(buf[:n])}, nil
	}
}

var procRegSetValueEx = windows.NewLazySystemDLL("advapi32.dll").NewProc("RegSetValueExW")

func (s *server) WriteEnv(name string, old, next Value) error {
	k, err := openService(name, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	now, err := envOf(k)
	if err != nil {
		return err
	}
	if !now.equal(old) {
		return ErrChanged
	}
	if !next.Exists {
		if err := k.DeleteValue(envValue); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
	} else {
		n, err := windows.UTF16PtrFromString(envValue)
		if err != nil {
			return err
		}
		// Windows looks behind a text that has no NUL at its end, and takes a
		// NUL it finds there along: here it finds something else.
		data := append(bytes.Clone(next.Data), 1, 0)
		if r, _, _ := procRegSetValueEx.Call(uintptr(k), uintptr(unsafe.Pointer(n)), 0, uintptr(next.Type), uintptr(unsafe.Pointer(&data[0])), uintptr(len(next.Data))); r != 0 {
			return windows.Errno(r)
		}
	}
	if now, err = envOf(k); err != nil {
		return err
	}
	if !now.equal(next) {
		return fmt.Errorf("%s of %s is not what was written", envValue, name)
	}
	return nil
}

func (s *server) Marked(text string) ([]string, error) {
	root, err := registry.OpenKey(registry.LOCAL_MACHINE, servicesKey, registry.ENUMERATE_SUB_KEYS|registry.WOW64_64KEY)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	names, err := root.ReadSubKeyNames(0)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, n := range names {
		v, err := readEnv(n)
		if err != nil {
			continue // gone, or closed even to administrators: nothing of ours
		}
		es, err := v.entries()
		if err != nil {
			continue
		}
		if slices.ContainsFunc(es, func(e string) bool { return strings.Contains(strings.ToLower(e), strings.ToLower(text)) }) {
			out = append(out, n)
		}
	}
	return out, nil
}

func (s *server) Events(ctx context.Context, since time.Time) ([]Event, error) {
	xs, err := tracing.QueryLog(ctx, "System", tracing.EventQuery(provider, since, troubles...))
	if err != nil {
		return nil, err
	}
	var out []Event
	for _, x := range xs {
		if e, err := parseEvent(x); err == nil {
			out = append(out, e)
		}
	}
	if len(out) == 0 && len(xs) > 0 {
		return nil, errors.New("wevtutil: no entry could be read")
	}
	return out, nil
}

func (s *server) Watch(ctx context.Context, seen func(Event)) error {
	return tracing.WatchLog(ctx, "System", tracing.EventQuery(provider, time.Unix(0, 0), troubles...), func(x string) {
		if e, err := parseEvent(x); err == nil {
			seen(e)
		}
	})
}

// Ended keeps the process open while it runs: Windows then still knows its
// end when it is gone, and does not give the PID to another one.
func (s *server) Ended(pid uint32, started time.Time) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := process{PID: pid, Started: started}
	h, held := s.held[key]
	if !held {
		var err error
		if h, err = windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, pid); err != nil {
			return time.Time{}
		}
	}
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil || !time.Unix(0, created.Nanoseconds()).Equal(started) {
		_ = windows.CloseHandle(h)
		delete(s.held, key)
		return time.Time{}
	}
	if ev, err := windows.WaitForSingleObject(h, 0); err != nil || ev != windows.WAIT_OBJECT_0 {
		s.held[key] = h
		return time.Time{}
	}
	_ = windows.CloseHandle(h)
	delete(s.held, key)
	return time.Unix(0, exited.Nanoseconds())
}

// processes of the server: the children of each.
type processes map[uint32][]uint32

func snapshot() (processes, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = windows.CloseHandle(snap) }()
	out := processes{}
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		out[e.ParentProcessID] = append(out[e.ParentProcessID], e.ProcessID)
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	return out, nil
}

// look reads the process of the service and all below it.
func (x *Service) look(procs processes) {
	if x.PID == 0 {
		return
	}
	first, err := tracing.ReadProcess(x.PID)
	x.Started = first.Started
	if err != nil {
		x.Err = err.Error()
		if x.Started.IsZero() {
			return
		}
	}
	type node struct {
		pid     uint32
		started time.Time
	}
	seen := map[uint32]bool{x.PID: true}
	x.add(x.PID, first)
	for queue := []node{{x.PID, first.Started}}; len(queue) > 0; queue = queue[1:] {
		for _, pid := range procs[queue[0].pid] {
			if seen[pid] {
				continue
			}
			seen[pid] = true
			p, err := tracing.ReadProcess(pid)
			if p.Started.IsZero() || p.Started.Before(queue[0].started) {
				continue // gone, or the PID of its parent was used again
			}
			queue = append(queue, node{pid, p.Started})
			if name := strings.ToLower(filepath.Base(p.Exe)); err != nil && (name == "java.exe" || name == "javaw.exe") && alive(pid) {
				x.Err = cmp.Or(x.Err, fmt.Sprintf("%s: %v", name, err))
			}
			x.add(pid, p)
		}
	}
}

func alive(pid uint32) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return false
	}
	defer func() { _ = windows.CloseHandle(h) }()
	ev, err := windows.WaitForSingleObject(h, 0)
	return err == nil && ev != windows.WAIT_OBJECT_0
}

// add notes the process when there is a Java in it.
func (x *Service) add(pid uint32, p tracing.Process) {
	i := slices.IndexFunc(p.Modules, func(m string) bool { return strings.EqualFold(filepath.Base(m), "jvm.dll") })
	if i < 0 {
		return
	}
	j := JVM{PID: pid, Started: p.Started, Line: p.Line, Modules: p.Modules, Version: javaVersion(p.Modules[i])}
	var err error
	if j.Env, err = environment(pid); err != nil && alive(pid) {
		x.Err = cmp.Or(x.Err, fmt.Sprintf("Java %d: %v", pid, err))
	}
	x.Java = append(x.Java, j)
}

// javaVersion reads the file "release" above jvm.dll: <java>\bin\server or
// <jdk 8>\jre\bin\server.
func javaVersion(dll string) string {
	for dir, n := filepath.Dir(dll), 0; n < 5; dir, n = filepath.Dir(dir), n+1 {
		if b, err := os.ReadFile(filepath.Join(dir, "release")); err == nil {
			if v := releaseVersion(b); v != "" {
				return v
			}
		}
	}
	return fileVersion(dll)
}

// fileVersion — the product version of the file, for a Java without "release".
func fileVersion(path string) string {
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
	return fmt.Sprintf("%d.%d.%d", v.ProductVersionMS>>16, v.ProductVersionMS&0xffff, v.ProductVersionLS>>16)
}

// maxEnv — Windows itself allows 32 767 characters per variable.
const maxEnv = 1 << 20

// environment reads the variables of a process as they are now, out of its
// memory: Windows has no call for that.
func environment(pid uint32) ([]string, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION|windows.PROCESS_VM_READ, false, pid)
	if err != nil {
		return nil, err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	read := func(at uintptr, n int) ([]byte, error) {
		b := make([]byte, n)
		var got uintptr
		if err := windows.ReadProcessMemory(h, at, &b[0], uintptr(n), &got); err != nil || got != uintptr(n) {
			return nil, fmt.Errorf("variables not readable: %w", cmp.Or(err, error(windows.ERROR_PARTIAL_COPY)))
		}
		return b, nil
	}
	// A 32-bit process has a second set, the one it works with.
	var peb32 uintptr
	if err := windows.NtQueryInformationProcess(h, windows.ProcessWow64Information, unsafe.Pointer(&peb32), uint32(unsafe.Sizeof(peb32)), nil); err != nil {
		return nil, err
	}
	var env, size uintptr
	if peb32 != 0 {
		b, err := read(peb32+0x10, 4) // ProcessParameters
		if err != nil {
			return nil, err
		}
		params := uintptr(binary.LittleEndian.Uint32(b))
		if b, err = read(params+0x48, 4); err != nil { // Environment
			return nil, err
		}
		env = uintptr(binary.LittleEndian.Uint32(b))
		if b, err = read(params+0x290, 4); err != nil { // EnvironmentSize
			return nil, err
		}
		size = uintptr(binary.LittleEndian.Uint32(b))
	} else {
		var info windows.PROCESS_BASIC_INFORMATION
		if err := windows.NtQueryInformationProcess(h, windows.ProcessBasicInformation, unsafe.Pointer(&info), uint32(unsafe.Sizeof(info)), nil); err != nil {
			return nil, err
		}
		word := func(at uintptr) (uintptr, error) {
			b, err := read(at, 8)
			if err != nil {
				return 0, err
			}
			return uintptr(binary.LittleEndian.Uint64(b)), nil
		}
		var peb windows.PEB
		var p windows.RTL_USER_PROCESS_PARAMETERS
		params, err := word(uintptr(unsafe.Pointer(info.PebBaseAddress)) + unsafe.Offsetof(peb.ProcessParameters))
		if err != nil {
			return nil, err
		}
		if env, err = word(params + unsafe.Offsetof(p.Environment)); err != nil {
			return nil, err
		}
		if size, err = word(params + unsafe.Offsetof(p.EnvironmentSize)); err != nil {
			return nil, err
		}
	}
	if env == 0 || size < 4 || size > maxEnv {
		return nil, fmt.Errorf("variables not readable: size %d", size)
	}
	b, err := read(env, int(size))
	if err != nil {
		return nil, err
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	var out []string
	for len(u) > 0 {
		n := slices.Index(u, 0)
		if n <= 0 {
			break
		}
		out = append(out, string(utf16.Decode(u[:n])))
		u = u[n+1:]
	}
	return out, nil
}
