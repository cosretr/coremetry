//go:build windows

package etwprof

import (
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	ownerName = `Global\Coremetry-Profiler-Owner`

	ctlQuery, ctlStop = 0, 1

	modeRealTime     = 0x100
	modeSystemLogger = 0x02000000
	flagProfile      = 0x01000000

	errNoSession   = syscall.Errno(4201) // ERROR_WMI_INSTANCE_NOT_FOUND
	errNoResources = syscall.Errno(1450) // ERROR_NO_SYSTEM_RESOURCES: no system session is free

	// What the CLR is asked for. The list of the methods compiled so far
	// (JIT 0x10, at the start of the session 0x40) from the rundown provider,
	// the ones compiled during the window (JIT 0x10) from the live one. Code
	// that came compiled (NGEN) is not asked for: its list is hundreds of MB
	// (docs/agent/iis-profiling-plan.md, "Framework metotlarının adı").
	keywordsRundown = 0x50
	keywordsLive    = 0x10
	levelVerbose    = 5
)

var (
	advapi             = windows.NewLazySystemDLL("advapi32.dll")
	procStartTrace     = advapi.NewProc("StartTraceW")
	procControlTrace   = advapi.NewProc("ControlTraceW")
	procSetInformation = advapi.NewProc("TraceSetInformation")
	procQueryInfo      = advapi.NewProc("TraceQueryInformation")
	procEnable         = advapi.NewProc("EnableTraceEx2")
	procOpenTrace      = advapi.NewProc("OpenTraceW")
	procProcessTrace   = advapi.NewProc("ProcessTrace")
	procCloseTrace     = advapi.NewProc("CloseTrace")
	procAdjust         = advapi.NewProc("AdjustTokenPrivileges")
	kernel32           = windows.NewLazySystemDLL("kernel32.dll")
	procThreadPriority = kernel32.NewProc("SetThreadPriority")
	psapi              = windows.NewLazySystemDLL("psapi.dll")
	procMemInfo        = psapi.NewProc("GetProcessMemoryInfo")

	guidSession   = windows.GUID{Data1: 0x7d1f5c0a, Data2: 0x3b52, Data3: 0x4d6e, Data4: [8]byte{0x9a, 0x11, 0x5e, 0x2c, 0x77, 0x40, 0x1b, 0x93}}
	guidPerfInfo  = windows.GUID{Data1: 0xce1dbfb4, Data2: 0x137e, Data3: 0x4da6, Data4: [8]byte{0x87, 0xb0, 0x3f, 0x59, 0xaa, 0x10, 0x2c, 0xbc}}
	guidStackWalk = windows.GUID{Data1: 0xdef2fe46, Data2: 0x7bd6, Data3: 0x4b80, Data4: [8]byte{0xbd, 0x94, 0xf5, 0x7f, 0xe2, 0x0d, 0x0c, 0xe3}}
	guidCLR       = windows.GUID{Data1: 0xe13c0d23, Data2: 0xccbc, Data3: 0x4e12, Data4: [8]byte{0x93, 0x1b, 0xd9, 0xcc, 0x2e, 0xee, 0x27, 0xe4}}
	guidRundown   = windows.GUID{Data1: 0xa669021c, Data2: 0xc450, Data3: 0x4609, Data4: [8]byte{0xa0, 0x35, 0x5a, 0xf5, 0x9a, 0xf4, 0xdf, 0x18}}
)

type wnode struct {
	BufferSize, ProviderID uint32
	HistoricalContext      uint64
	TimeStamp              int64
	GUID                   windows.GUID
	ClientContext, Flags   uint32
}

// properties is EVENT_TRACE_PROPERTIES with room for the two names.
type properties struct {
	Wnode                                                                                   wnode
	BufferSize, MinimumBuffers, MaximumBuffers, MaximumFileSize, LogFileMode, FlushTimer    uint32
	EnableFlags                                                                             uint32
	AgeLimit                                                                                int32
	NumberOfBuffers, FreeBuffers, EventsLost, BuffersWritten, LogBuffersLost, RTBuffersLost uint32
	LoggerThreadID                                                                          uintptr
	LogFileNameOffset, LoggerNameOffset                                                     uint32
	names                                                                                   [2048]byte
}

// eventRecord is EVENT_RECORD.
type eventRecord struct {
	Size, HeaderType, Flags, Property uint16
	ThreadID, ProcessID               uint32
	TimeStamp                         int64
	Provider                          windows.GUID
	ID                                uint16
	Version, Channel, Level, Opcode   uint8
	Task                              uint16
	Keyword                           uint64
	Kernel, User                      uint32
	Activity                          windows.GUID
	BufferContext                     uint32
	ExtendedDataCount, UserDataLength uint16
	ExtendedData, UserData            unsafe.Pointer
	Context                           uintptr
}

type filterDesc struct {
	Ptr        uint64
	Size, Type uint32
}

type enableParams struct {
	Version, Property, Control uint32
	Source                     windows.GUID
	_                          uint32
	Filter                     *filterDesc
	Count                      uint32
	_                          uint32
}

func newProps() *properties {
	p := &properties{}
	p.Wnode.BufferSize = uint32(unsafe.Sizeof(*p))
	p.Wnode.Flags = 0x20000 // WNODE_FLAG_TRACED_GUID
	p.LoggerNameOffset = uint32(unsafe.Offsetof(p.names))
	p.LogFileNameOffset = p.LoggerNameOffset + 1024
	return p
}

// control queries or stops the session by name.
func control(code uint32) (*properties, syscall.Errno) {
	n, _ := windows.UTF16PtrFromString(SessionName)
	p := newProps()
	r, _, _ := procControlTrace.Call(0, uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(p)), uintptr(code))
	return p, syscall.Errno(r)
}

// startSession starts the one system session: the CPU samples of the whole
// machine with their stacks, delivered to a reader and written nowhere.
func startSession(least, most uint32) (uint64, error) {
	n, _ := windows.UTF16PtrFromString(SessionName)
	p := newProps()
	p.Wnode.GUID = guidSession
	p.Wnode.ClientContext = 1 // time stamps by the performance counter
	p.BufferSize, p.MinimumBuffers, p.MaximumBuffers, p.FlushTimer = 64, least, most, 1
	p.LogFileMode = modeRealTime | modeSystemLogger
	p.EnableFlags = flagProfile
	var h uint64
	if r, _, _ := procStartTrace.Call(uintptr(unsafe.Pointer(&h)), uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(p))); r != 0 {
		if syscall.Errno(r) == errNoResources {
			return 0, ErrNoSlot
		}
		return 0, fmt.Errorf("izleme oturumu açılamadı (StartTrace): %w (%d)", syscall.Errno(r), r)
	}
	// Stacks for the sample events (PerfInfo, type 46) only.
	type classic struct {
		GUID windows.GUID
		Type uint8
		_    [7]uint8
	}
	ids := classic{GUID: guidPerfInfo, Type: 46}
	if r, _, _ := procSetInformation.Call(uintptr(h), 3, uintptr(unsafe.Pointer(&ids)), unsafe.Sizeof(ids)); r != 0 {
		_, _ = control(ctlStop)
		return 0, fmt.Errorf("çağrı yığınları açılamadı (TraceSetInformation): %w", syscall.Errno(r))
	}
	return h, nil
}

// samplePeriod asks Windows how far apart the samples of a CPU are. It is a
// setting of the machine that another tool may have changed; it is only read.
func samplePeriod() time.Duration {
	var v struct{ Source, Interval uint32 } // TRACE_PROFILE_INTERVAL, in 100 ns
	const traceSampledProfileIntervalInfo = 5
	r, _, _ := procQueryInfo.Call(0, traceSampledProfileIntervalInfo, uintptr(unsafe.Pointer(&v)), unsafe.Sizeof(v), 0)
	if r != 0 || v.Interval == 0 {
		return 0
	}
	return time.Duration(v.Interval) * 100
}

// The reader's callback. Windows calls it on the thread of ProcessTrace; one
// window at a time (ErrBusy) makes one collector enough.
var (
	current   atomic.Pointer[collector]
	eventOnce sync.Once
	eventCB   uintptr
)

func consume(done chan<- error) error {
	eventOnce.Do(func() {
		eventCB = syscall.NewCallback(func(r *eventRecord) uintptr {
			if c := current.Load(); c != nil {
				c.event(r)
			}
			return 0
		})
	})
	// EVENT_TRACE_LOGFILEW, 448 bytes on 64 bit.
	var lf [448]byte
	n, _ := windows.UTF16PtrFromString(SessionName)
	*(**uint16)(unsafe.Pointer(&lf[8])) = n
	binary.LittleEndian.PutUint32(lf[28:], 0x100|0x10000000) // real time, event records
	*(*uintptr)(unsafe.Pointer(&lf[424])) = eventCB
	h, _, err := procOpenTrace.Call(uintptr(unsafe.Pointer(&lf[0])))
	if uint64(h) == ^uint64(0) {
		return fmt.Errorf("oturum okunmaya açılamadı (OpenTrace): %w", err)
	}
	go func() {
		hh := uint64(h)
		r, _, _ := procProcessTrace.Call(uintptr(unsafe.Pointer(&hh)), 1, 0, 0)
		_, _, _ = procCloseTrace.Call(h)
		runtime.KeepAlive(n)
		if r != 0 {
			done <- syscall.Errno(r)
			return
		}
		done <- nil
	}()
	return nil
}

// enable turns a provider of the CLR on for the given processes only.
func enable(h uint64, g windows.GUID, kw uint64, pids []uint32) error {
	f := filterDesc{Ptr: uint64(uintptr(unsafe.Pointer(&pids[0]))), Size: uint32(4 * len(pids)), Type: 0x80000004} // EVENT_FILTER_TYPE_PID
	ep := enableParams{Version: 2, Filter: &f, Count: 1}
	r, _, _ := procEnable.Call(uintptr(h), uintptr(unsafe.Pointer(&g)), 1, levelVerbose, uintptr(kw), 0, 0, uintptr(unsafe.Pointer(&ep)))
	runtime.KeepAlive(pids)
	if r != 0 {
		return syscall.Errno(r)
	}
	return nil
}

// privilege turns a privilege this process already holds on. It never gives
// one: without it the call fails.
func privilege(name string) error {
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &tok); err != nil {
		return err
	}
	defer tok.Close()
	var luid windows.LUID
	n, _ := windows.UTF16PtrFromString(name)
	if err := windows.LookupPrivilegeValue(nil, n, &luid); err != nil {
		return err
	}
	tp := windows.Tokenprivileges{PrivilegeCount: 1, Privileges: [1]windows.LUIDAndAttributes{{Luid: luid, Attributes: windows.SE_PRIVILEGE_ENABLED}}}
	r, _, err := procAdjust.Call(uintptr(tok), 0, uintptr(unsafe.Pointer(&tp)), 0, 0, 0)
	if r == 0 || !errors.Is(err, syscall.Errno(0)) {
		return err // ERROR_NOT_ALL_ASSIGNED too
	}
	return nil
}

// cpuOf — the CPU time a process used so far.
func cpuOf(h windows.Handle) time.Duration {
	var c, e, k, u windows.Filetime
	if windows.GetProcessTimes(h, &c, &e, &k, &u) != nil {
		return 0
	}
	v := func(f windows.Filetime) time.Duration {
		return time.Duration(uint64(f.HighDateTime)<<32|uint64(f.LowDateTime)) * 100
	}
	return v(k) + v(u)
}

func peakMemory() uint64 {
	var m [72]byte // PROCESS_MEMORY_COUNTERS
	binary.LittleEndian.PutUint32(m[:], 72)
	_, _, _ = procMemInfo.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&m[0])), 72)
	return binary.LittleEndian.Uint64(m[8:])
}

// stopper ends the session at the end of the window from a thread of its own
// that outranks every ordinary thread of the machine. The process itself
// stays at normal priority: the thread sleeps in Windows until its time and
// then makes one call, so its rank costs the profiled pool nothing. Without
// it a machine with every CPU busy let this program see the end of a window
// seconds late, and Windows went on sampling all that time (runs 51915035436
// and 51918182304).
type stopper struct {
	cancel windows.Handle
	once   sync.Once
	fired  atomic.Bool
	done   chan struct{}
	q      *properties
	code   syscall.Errno
	late   time.Duration // how long after its time the thread ran
	end    time.Time
	// after runs on the same thread right after the stop.
	after func()
}

const (
	threadTimeCritical = 15
	waitTimeout        = 258
)

func startStopper(at time.Time, after func()) (*stopper, error) {
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return nil, err
	}
	s := &stopper{cancel: ev, done: make(chan struct{}), after: after}
	ready := make(chan struct{})
	go func() {
		defer close(s.done)
		// Never unlocked: the thread ends with this function and its rank with it.
		runtime.LockOSThread()
		_, _, _ = procThreadPriority.Call(uintptr(windows.CurrentThread()), threadTimeCritical)
		close(ready)
		ms := max(time.Until(at).Milliseconds(), 0)
		if ev, _ := windows.WaitForSingleObject(s.cancel, uint32(ms)); ev != waitTimeout {
			return
		}
		s.fired.Store(true)
		s.late = time.Since(at)
		s.q, s.code = control(ctlStop)
		s.end = time.Now()
		s.after()
	}()
	<-ready
	return s, nil
}

// stop calls the thread off; it does nothing when the thread has done its work.
func (s *stopper) stop() {
	s.once.Do(func() {
		_ = windows.SetEvent(s.cancel)
		<-s.done
		_ = windows.CloseHandle(s.cancel)
	})
}

// filetime is t as Windows counts it: 100 ns since 1601.
func filetime(t time.Time) int64 { return t.UnixNano()/100 + 116444736000000000 }
