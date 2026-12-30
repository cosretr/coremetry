//go:build windows

package winsvc

import (
	"errors"
	"fmt"
	"os"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// All this package ever asks for: list and look. With these handles Windows
// itself refuses to start, stop or change a service, whatever the account.
const (
	managerAccess = windows.SC_MANAGER_CONNECT | windows.SC_MANAGER_ENUMERATE_SERVICE
	serviceAccess = windows.SERVICE_QUERY_CONFIG
)

// Services that belong to one signed-in user (CDPUserSvc_3a1f2): a new name at
// every sign-in, so a new series each time.
const perUser = 0x40 | 0x80 // SERVICE_USER_SERVICE, SERVICE_USERSERVICE_INSTANCE

// configEvery — the configuration of a service is asked for again after this
// long. The states come from one call for all services, every time.
const configEvery = 10 * time.Minute

type cached struct {
	Config
	at time.Time
	ok bool
}

// Reader holds the handle of the service control manager.
type Reader struct {
	scm    windows.Handle
	windir string
	buf    []byte
	config map[string]cached
}

// Open connects to the service control manager of this server.
func Open() (*Reader, error) {
	h, err := windows.OpenSCManager(nil, nil, managerAccess)
	if err != nil {
		return nil, fmt.Errorf("service control manager: %w", err)
	}
	return &Reader{scm: h, windir: os.Getenv("SystemRoot"), buf: make([]byte, 128<<10), config: map[string]cached{}}, nil
}

func bootTime() time.Time { return time.Now().Add(-windows.DurationSinceBoot()) }

// Close ends the connection.
func (r *Reader) Close() error { return windows.CloseServiceHandle(r.scm) }

// Read returns every service whose configuration this account may see.
func (r *Reader) Read() ([]Service, error) {
	n, err := r.enumerate()
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}
	if n == 0 {
		return nil, errors.New("list services: Windows returned none")
	}
	now, seen := time.Now(), make(map[string]bool, n)
	out := make([]Service, 0, n)
	for _, e := range unsafe.Slice((*windows.ENUM_SERVICE_STATUS_PROCESS)(unsafe.Pointer(&r.buf[0])), n) {
		st := e.ServiceStatusProcess
		if st.ServiceType&perUser != 0 {
			continue
		}
		name := windows.UTF16PtrToString(e.ServiceName)
		seen[name] = true
		c, known := r.config[name]
		if !known || now.Sub(c.at) >= configEvery {
			c = cached{at: now}
			c.Config, err = r.readConfig(name)
			c.ok = err == nil // refused, or deleted a moment ago: asked again later
			r.config[name] = c
		}
		if c.ok {
			out = append(out, Service{Name: name, Display: windows.UTF16PtrToString(e.DisplayName),
				State: st.CurrentState, ExitCode: st.Win32ExitCode, Config: c.Config})
		}
	}
	for name := range r.config {
		if !seen[name] {
			delete(r.config, name)
		}
	}
	return out, nil
}

// enumerate fills buf with all of them in one go, growing it as needed.
func (r *Reader) enumerate() (uint32, error) {
	for try := 0; ; try++ {
		var needed, n uint32
		err := windows.EnumServicesStatusEx(r.scm, windows.SC_ENUM_PROCESS_INFO, windows.SERVICE_WIN32, windows.SERVICE_STATE_ALL,
			&r.buf[0], uint32(len(r.buf)), &needed, &n, nil, nil)
		if err == nil {
			return n, nil
		}
		if !errors.Is(err, windows.ERROR_MORE_DATA) || try == 4 {
			return 0, err
		}
		r.buf = make([]byte, len(r.buf)+int(needed)+16<<10)
	}
}

func (r *Reader) readConfig(name string) (Config, error) {
	var c Config
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return c, err
	}
	h, err := windows.OpenService(r.scm, p, serviceAccess)
	if err != nil {
		return c, err
	}
	defer func() { _ = windows.CloseServiceHandle(h) }()
	b, err := ask(func(b *byte, size uint32, needed *uint32) error {
		return windows.QueryServiceConfig(h, (*windows.QUERY_SERVICE_CONFIG)(unsafe.Pointer(b)), size, needed)
	})
	if err != nil {
		return c, err
	}
	q := (*windows.QUERY_SERVICE_CONFIG)(unsafe.Pointer(&b[0]))
	c.Start = Start(q.StartType)
	c.Windows = inWindows(windows.UTF16PtrToString(q.BinaryPathName), r.windir)
	// SERVICE_TRIGGER_INFO begins with the number of triggers.
	b, err = ask(func(b *byte, size uint32, needed *uint32) error {
		return windows.QueryServiceConfig2(h, windows.SERVICE_CONFIG_TRIGGER_INFO, b, size, needed)
	})
	if err != nil {
		return c, err
	}
	c.Trigger = *(*uint32)(unsafe.Pointer(&b[0])) > 0
	return c, nil
}

// ask calls f again with the size it asks for.
func ask(f func(b *byte, size uint32, needed *uint32) error) ([]byte, error) {
	b := make([]byte, 1024)
	for try := 0; ; try++ {
		var needed uint32
		err := f(&b[0], uint32(len(b)), &needed)
		if err == nil {
			return b, nil
		}
		if !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) || try == 4 {
			return nil, err
		}
		b = make([]byte, max(needed, uint32(2*len(b))))
	}
}

// ByPID returns the names of the services in each process. A service of one
// signed-in user has none ("" in the list): its name is another one at every
// sign-in.
func (r *Reader) ByPID() (map[uint32][]string, error) {
	n, err := r.enumerate()
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}
	out := map[uint32][]string{}
	if n == 0 {
		return out, nil
	}
	for _, e := range unsafe.Slice((*windows.ENUM_SERVICE_STATUS_PROCESS)(unsafe.Pointer(&r.buf[0])), n) {
		st, name := e.ServiceStatusProcess, ""
		if st.ProcessId == 0 {
			continue
		}
		if st.ServiceType&perUser == 0 {
			name = windows.UTF16PtrToString(e.ServiceName)
		}
		out[st.ProcessId] = append(out[st.ProcessId], name)
	}
	return out, nil
}
