//go:build windows

package netconn

import (
	"errors"
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
	"github.com/cilcenk/coremetry/hostagent/internal/winsvc"
)

// processAccess is all this package asks a process for: when it started, its
// program and its command line. Nothing can be read from its memory or changed,
// and the debug privilege is not switched on for it.
const processAccess = windows.PROCESS_QUERY_LIMITED_INFORMATION

const tcpTableOwnerPIDAll = 5 // TCP_TABLE_OWNER_PID_ALL

// maxTable — more than a million connections: no size to follow.
const maxTable = 64 << 20

var getExtendedTCPTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

// Reader holds what one reading leaves for the next.
type Reader struct {
	sys32 string
	buf   []byte
	svc   *winsvc.Reader // nil = to be opened
	last  hosted
	v4    heard
	v6    heard
	pools pools
}

// Open looks whether the table can be asked for.
func Open() (*Reader, error) {
	if err := getExtendedTCPTable.Find(); err != nil {
		return nil, err
	}
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	return &Reader{sys32: dir, buf: make([]byte, 64<<10), pools: pools{}}, nil
}

// Close ends the connection to the service control manager.
func (r *Reader) Close() error {
	if r.svc == nil {
		return nil
	}
	svc := r.svc
	r.svc = nil
	return svc.Close()
}

// Read returns the connections and the names of their processes. The table is
// read first: a process that is not in the list any more has no name, and its
// connections are gone with it.
func (r *Reader) Read() (Reading, error) {
	at := time.Now()
	var out Reading
	conns4, err4 := r.table(windows.AF_INET, row4)
	conns6, err6 := r.table(windows.AF_INET6, row6)
	if err4 != nil {
		err4 = fmt.Errorf("the IPv4 table: %w", err4)
	}
	if err6 != nil {
		err6 = fmt.Errorf("the IPv6 table: %w", err6)
	}
	if out.Missing = errors.Join(err4, err6); err4 != nil && err6 != nil {
		return Reading{}, out.Missing
	}
	conns4, ok4 := r.v4.take(conns4, err4)
	conns6, ok6 := r.v6.take(conns6, err6)
	if !ok4 || !ok6 {
		return Reading{}, out.Missing
	}
	out.Conns = append(conns4[:len(conns4):len(conns4)], conns6...)
	procs, err := processes()
	if err != nil {
		return Reading{}, fmt.Errorf("list processes: %w", err)
	}
	by, err := r.services()
	if err != nil {
		err = fmt.Errorf("the names of the services: %w", err)
		out.Missing = errors.Join(out.Missing, err)
	}
	services, ok := r.last.take(by, err, procs)
	if !ok {
		return Reading{}, err
	}
	r.pools.forget(procs)
	out.Names = nameAll(out.Conns, procs, services, func(pid uint32) (string, bool) { return r.pool(pid, at) })
	out.Own = ownPIDs(procs, windows.GetCurrentProcessId())
	return out, nil
}

// table asks for one address family, growing the buffer as needed.
func (r *Reader) table(family uintptr, f row) ([]Conn, error) {
	for try := 0; ; try++ {
		size := uint32(len(r.buf))
		code, _, _ := getExtendedTCPTable.Call(uintptr(unsafe.Pointer(&r.buf[0])), uintptr(unsafe.Pointer(&size)),
			0, family, tcpTableOwnerPIDAll, 0)
		if code == 0 {
			return parse(nil, r.buf, f)
		}
		if err := windows.Errno(code); err != windows.ERROR_INSUFFICIENT_BUFFER || try == 4 || size > maxTable {
			return nil, err
		}
		// New connections come while this one asks again.
		r.buf = make([]byte, max(int(size), len(r.buf))*5/4+4<<10)
	}
}

func processes() (map[uint32]Proc, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = windows.CloseHandle(snap) }()
	out := map[uint32]Proc{}
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		out[e.ProcessID] = Proc{Exe: windows.UTF16ToString(e.ExeFile[:]), Parent: e.ParentProcessID}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	return out, nil
}

func (r *Reader) services() (map[uint32][]string, error) {
	if r.svc == nil {
		svc, err := winsvc.Open()
		if err != nil {
			return nil, err
		}
		r.svc = svc
	}
	return r.svc.ByPID()
}

// pool — see nameAll. A process that started after the table was read got the
// number of one that is in it.
func (r *Reader) pool(pid uint32, table time.Time) (string, bool) {
	h, err := windows.OpenProcess(processAccess, false, pid)
	if err != nil {
		return "", !errors.Is(err, windows.ERROR_INVALID_PARAMETER) // = it ended
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return "", true
	}
	started := created.Nanoseconds()
	if reused(started, table.UnixNano(), time.Now().UnixNano()) {
		return "", false
	}
	return r.pools.of(pid, started, func() (string, error) {
		pool, _, err := tracing.PoolOf(h, r.sys32)
		return pool, err
	}), true
}
