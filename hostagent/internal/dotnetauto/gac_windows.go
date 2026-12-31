package dotnetauto

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
	"github.com/cilcenk/coremetry/hostagent/internal/winsvc"
)

// refsLimit — PowerShell compiles refsScript first.
const refsLimit = 2 * time.Minute

func references(ctx context.Context, of []Place) ([][]string, error) {
	out, err := powershell(ctx, refsLimit, refsScript, namesVar+"="+refNames(of))
	if err != nil {
		return nil, err
	}
	return parseRefs(out, len(of))
}

// netProcesses reads every process that runs .NET Framework.
func netProcesses(ctx context.Context) (out []process, unread []string, err error) {
	if admin, err := tracing.IsAdmin(); err != nil {
		return nil, nil, err
	} else if !admin {
		return nil, nil, ErrNoAdmin
	}
	r, err := winsvc.Open()
	if err != nil {
		return nil, nil, err
	}
	services, err := r.ByPID()
	_ = r.Close()
	if err != nil {
		return nil, nil, err
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = windows.CloseHandle(snap) }()
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		name := windows.UTF16ToString(e.ExeFile[:])
		p, err := tracing.ReadProcess(e.ProcessID)
		if err == nil && !slices.ContainsFunc(p.Modules, netRuntime) {
			continue
		}
		x := process{pool: p.Pool(), exe: name, pid: e.ProcessID}
		if err == nil {
			x.files, err = tracing.MappedFiles(e.ProcessID, func(path string) bool {
				base := strings.ToLower(filepath.Base(path))
				return strings.HasPrefix(base, "opentelemetry") && strings.HasSuffix(base, ".dll")
			})
		}
		if err != nil {
			// Without a path it is a part of Windows itself, or gone.
			if p.Exe != "" && running(e.ProcessID) && !slices.Contains(unread, name) {
				unread = append(unread, name)
			}
			continue
		}
		for _, s := range services[e.ProcessID] {
			if s != "" {
				x.services = append(x.services, s)
			}
		}
		out = append(out, x)
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, nil, err
	}
	slices.Sort(unread)
	return out, unread, nil
}

// netRuntime — the module that runs .NET Framework 4, or 2.0 to 3.5.
func netRuntime(module string) bool {
	b := filepath.Base(module)
	return strings.EqualFold(b, "clr.dll") || strings.EqualFold(b, "mscorwks.dll")
}

func running(pid uint32) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	defer func() { _ = windows.CloseHandle(h) }()
	ev, err := windows.WaitForSingleObject(h, 0)
	return err == nil && ev != windows.WAIT_OBJECT_0
}
