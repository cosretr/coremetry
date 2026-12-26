//go:build windows

package etwprof

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/cilcenk/coremetry/hostagent/internal/cpuprof"
)

// proc is one process of the window.
type proc struct {
	h windows.Handle
	// CPU time of the process when the session opened and when it was closed.
	cpu0, cpu1 time.Duration
	p          cpuprof.Process
}

// collector takes the events of one window. Only the thread of ProcessTrace
// writes to it until that thread is done.
type collector struct {
	procs    map[uint32]*proc
	counter  *cpuprof.Counter
	budget   *cpuprof.Budget
	deadline int64 // FILETIME after which a sample is not of this window
	others   int
	buf      []uint64
	// full — the limit of samples was reached: the window ends now.
	full atomic.Bool
}

func (c *collector) event(r *eventRecord) {
	if r.UserData == nil {
		return
	}
	d := unsafe.Slice((*byte)(r.UserData), int(r.UserDataLength))
	switch r.Provider {
	case guidStackWalk:
		// The stop can take long on a machine with no CPU to spare and
		// Windows goes on sampling until it is through. Those samples are
		// not of the window that was asked for.
		if r.Opcode != 32 || r.TimeStamp > c.deadline || c.full.Load() {
			return
		}
		pid, k, frames, ok := cpuprof.ParseStack(d, c.buf[:0])
		c.buf = frames[:0]
		if !ok {
			return
		}
		p := c.procs[pid]
		if p == nil {
			c.others++ // another process: never kept
			return
		}
		if !p.p.Stacks.Add(c.counter, k, frames) {
			c.full.Store(true)
		}
	case guidCLR, guidRundown:
		p := c.procs[r.ProcessID]
		// MethodLoadVerbose of the live provider, MethodDCStartVerbose of the list.
		if p == nil || !(r.ID == 143 || (r.Provider == guidRundown && r.ID == 144)) {
			return
		}
		if !c.budget.Take(int(r.Size)) {
			return
		}
		if m, ok := cpuprof.ParseMethod(d); ok {
			p.p.Sym.Methods = append(p.p.Sym.Methods, m)
		}
	}
}

// procMem reads the memory of a profiled process, a page at a time.
type procMem struct {
	h     windows.Handle
	pages map[uint64][]byte
}

// maxPages a process is read: 64 MB. Naming and repair look at the code
// around the addresses that were sampled, which is far less.
const maxPages = 16 << 10

func (m *procMem) Read(addr uint64, n int) []byte {
	out := make([]byte, 0, n)
	for n > 0 {
		pg := addr &^ 0xfff
		b, ok := m.pages[pg]
		if !ok {
			if len(m.pages) < maxPages {
				buf := make([]byte, 4096)
				var got uintptr
				if err := windows.ReadProcessMemory(m.h, uintptr(pg), &buf[0], 4096, &got); err == nil && got == 4096 {
					b = buf
				}
			}
			m.pages[pg] = b
		}
		if b == nil {
			return nil
		}
		off := int(addr - pg)
		k := min(n, 4096-off)
		out = append(out, b[off:off+k]...)
		addr += uint64(k)
		n -= k
	}
	return out
}

// generated — is a in memory the process made executable at run time?
func generated(h windows.Handle) func(a uint64) bool {
	pages := map[uint64]bool{}
	return func(a uint64) bool {
		pg := a &^ 0xfff
		if v, ok := pages[pg]; ok {
			return v
		}
		var mbi windows.MemoryBasicInformation
		const commit, private = 0x1000, 0x20000
		v := windows.VirtualQueryEx(h, uintptr(a), &mbi, unsafe.Sizeof(mbi)) == nil &&
			mbi.State == commit && mbi.Type == private && mbi.Protect&0xF0 != 0
		pages[pg] = v
		return v
	}
}

// modules lists the images of a process, of a 32-bit one too. Only the file
// name is kept: no folder gets into a profile.
func modules(h windows.Handle) []cpuprof.Module {
	buf := make([]windows.Handle, 4096)
	var need uint32
	size := uint32(len(buf)) * uint32(unsafe.Sizeof(buf[0]))
	if err := windows.EnumProcessModulesEx(h, &buf[0], size, &need, windows.LIST_MODULES_ALL); err != nil {
		return nil
	}
	n := min(int(need)/int(unsafe.Sizeof(buf[0])), len(buf))
	out := make([]cpuprof.Module, 0, n)
	path := make([]uint16, 1024)
	for _, m := range buf[:n] {
		var mi windows.ModuleInfo
		if windows.GetModuleInformation(h, m, &mi, uint32(unsafe.Sizeof(mi))) != nil || windows.GetModuleFileNameEx(h, m, &path[0], uint32(len(path))) != nil {
			continue
		}
		out = append(out, cpuprof.Module{Start: uint64(mi.BaseOfDll), End: uint64(mi.BaseOfDll) + uint64(mi.SizeOfImage),
			Name: strings.ToLower(filepath.Base(windows.UTF16ToString(path)))})
	}
	return out
}

// Check says whether this account may take a profile at all, before anything
// else is looked at: ErrPrivilege when not.
func Check() error {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		return ErrUnsupported
	}
	if err := privilege("SeSystemProfilePrivilege"); err != nil {
		return ErrPrivilege
	}
	return nil
}

// takeOver — how late the stop thread may be before Run ends the session
// itself. The independent stop follows at guardSlack.
const takeOver = 5 * time.Second

// Run takes one window of samples of the given processes and returns their
// profile. The session is closed when it returns, whatever it returns.
func Run(ctx context.Context, r Request) (*Result, error) {
	if err := r.check(); err != nil {
		return nil, err
	}
	if err := Check(); err != nil {
		return nil, err
	}
	began := time.Now()
	// Never below the pools it measures: a parent of lower priority hands
	// its class down, and with every CPU busy this program then waits
	// seconds for each step (run 51937300668).
	self := windows.CurrentProcess()
	class, _ := windows.GetPriorityClass(self)
	if class == windows.IDLE_PRIORITY_CLASS || class == windows.BELOW_NORMAL_PRIORITY_CLASS {
		_ = windows.SetPriorityClass(self, windows.NORMAL_PRIORITY_CLASS)
	}
	if class != 0 {
		defer func() { _ = windows.SetPriorityClass(self, class) }()
	}
	_ = privilege("SeDebugPrivilege") // an administrator has it and needs it to read a worker process
	owner, err := ownWait(3 * time.Second)
	if err != nil {
		return nil, err
	}
	defer func() { _ = windows.CloseHandle(owner) }()

	res := &Result{Period: samplePeriod()}
	if res.Period <= 0 {
		res.Period = cpuprof.DefaultPeriod
	}
	// The name is ours now: whatever is open under it has nobody.
	if s := sweep(true); !s.Nothing() {
		res.Before = s.String()
	}
	self0 := cpuOf(self)
	lim := r.Limits
	if lim == (cpuprof.Limits{}) {
		lim = Limits()
	}
	c := &collector{procs: map[uint32]*proc{}, counter: cpuprof.NewCounter(lim), budget: cpuprof.NewBudget(lim)}
	var pids []uint32
	var openErr error
	for _, pid := range r.PIDs {
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION|windows.PROCESS_VM_READ|windows.SYNCHRONIZE, false, pid)
		if err != nil {
			openErr = fmt.Errorf("süreç %d açılamadı: %w", pid, err)
			continue // gone since it was listed
		}
		defer func() { _ = windows.CloseHandle(h) }()
		p := &proc{h: h, p: cpuprof.Process{PID: pid, Generated: generated(h)}}
		p.p.Mem = &procMem{h: h, pages: map[uint64][]byte{}}
		var wow bool
		p.p.Bits32 = windows.IsWow64Process(h, &wow) == nil && wow
		p.p.Sym.Modules = modules(h)
		pids = append(pids, pid)
		c.procs[pid] = p
	}
	if len(pids) == 0 {
		return nil, openErr
	}

	// The independent stop comes first: a session is never open without it.
	g := newGuard()
	defer g.end()
	if err := g.start(guardSeconds(r.Window)); err != nil {
		return nil, fmt.Errorf("bağımsız durdurma kurulamadı, oturum açılmadı: %w", err)
	}
	least, most := cpuprof.Buffers(runtime.NumCPU())
	res.Start = time.Now()
	end := res.Start.Add(r.Window)
	c.deadline = filetime(end)
	current.Store(c)
	defer current.Store(nil)
	h, err := startSession(least, most)
	if err != nil {
		return nil, err
	}
	res.Setup = time.Since(began)
	for _, p := range c.procs {
		p.cpu0 = cpuOf(p.h)
	}
	// Read at once: on a full server this program gets on with the rest
	// seconds later, and the pools work on meanwhile.
	cpuNow := func() {
		for _, p := range c.procs {
			p.cpu1 = cpuOf(p.h)
		}
	}
	done := make(chan error, 1)
	if err := consume(done); err != nil {
		_, _ = control(ctlStop)
		return nil, err
	}
	// Without the CLR's events the samples have no names: no profile then.
	for _, e := range []struct {
		g  windows.GUID
		kw uint64
	}{{guidCLR, keywordsLive}, {guidRundown, keywordsRundown}} {
		if err := enable(h, e.g, e.kw, pids); err != nil {
			_, _ = control(ctlStop)
			<-done
			return nil, fmt.Errorf("CLR'ın metot adları açılamadı (EnableTraceEx2): %w", err)
		}
	}
	sp, err := startStopper(end, cpuNow)
	if err != nil {
		_, _ = control(ctlStop)
		<-done
		return nil, fmt.Errorf("durdurma iş parçacığı başlamadı: %w", err)
	}
	defer sp.stop()

	// The stop thread ends the session; this loop waits for that, and takes
	// over when the thread is late, the window is full or somebody says stop.
	var readErr error
	gone, interrupted := false, false
wait:
	for {
		select {
		case readErr = <-done:
			gone = true
			break wait
		case <-ctx.Done():
			interrupted = true
			break wait
		case <-time.After(20 * time.Millisecond):
		}
		if c.full.Load() || time.Since(end) > takeOver {
			break wait
		}
	}
	sp.stop()
	var q *properties
	var code syscall.Errno
	stopped := time.Now()
	if sp.fired.Load() {
		q, code, stopped, res.StopLate = sp.q, sp.code, sp.end, sp.late
	} else {
		q, code = control(ctlStop)
		cpuNow()
		if gone {
			q = nil // closed from outside: nothing to read from it
		}
	}
	if !gone {
		readErr = <-done
	}
	g.end()
	removeBackup()
	if interrupted {
		return nil, ErrInterrupted
	}
	if q != nil && code == 0 {
		res.EventsLost, res.BuffersLost = q.EventsLost, q.RTBuffersLost
	}
	if readErr != nil {
		return nil, fmt.Errorf("oturum okunamadı (ProcessTrace): %w", readErr)
	}
	res.Window = r.Window
	if open := stopped.Sub(res.Start); open < r.Window {
		res.Window = open
		switch {
		case c.full.Load():
			res.EndedEarly = fmt.Sprintf("örnek sınırı (%d) doldu, oturum %.1f sn sonra kapatıldı", lim.Samples, open.Seconds())
		default:
			res.EndedEarly = fmt.Sprintf("oturum %.1f sn sonra dışarıdan kapatıldı", open.Seconds())
		}
	}

	// The session is closed: what is left is naming and writing, and nobody
	// waits for it but the one who ran the command. It gives way to the pools.
	_ = windows.SetPriorityClass(self, windows.BELOW_NORMAL_PRIORITY_CLASS)
	var list []*cpuprof.Process
	for _, pid := range pids {
		p := c.procs[pid]
		if ev, _ := windows.WaitForSingleObject(p.h, 0); ev == windows.WAIT_OBJECT_0 {
			p.p.Exited, p.p.Mem = true, nil
		} else if m := modules(p.h); m != nil {
			p.p.Sym.Modules = m
		}
		bits := 64
		if p.p.Bits32 {
			bits = 32
		}
		res.Processes = append(res.Processes, ProcessStat{PID: pid, Bits: bits, Samples: p.p.Stacks.Len(), CPU: p.cpu1 - p.cpu0, Exited: p.p.Exited})
		list = append(list, &p.p)
	}
	sort.Slice(res.Processes, func(i, j int) bool { return res.Processes[i].PID < res.Processes[j].PID })
	res.Methods, res.OtherStacks = *c.budget, c.others
	res.Profile = cpuprof.Build(list, c.budget.Over())
	var notes []string
	if res.EndedEarly != "" {
		notes = append(notes, res.EndedEarly+": profil istenen süreden kısa")
	}
	if res.EventsLost > 0 || res.BuffersLost > 0 {
		notes = append(notes, fmt.Sprintf("Windows %d olayı ve %d tamponu yetiştiremedi: örneklerin bir bölümü eksik", res.EventsLost, res.BuffersLost))
	}
	if res.Period != cpuprof.DefaultPeriod {
		notes = append(notes, fmt.Sprintf("bu sunucuda örnekleme aralığı %s (Windows varsayılanı %s): başka bir araç değiştirmiş, ajan dokunmaz", res.Period, cpuprof.DefaultPeriod))
	}
	res.Profile.Notes = append(notes, res.Profile.Notes...)
	res.SelfCPU, res.PeakMemory = cpuOf(self)-self0, peakMemory()
	return res, nil
}

// Sweep closes a session of ours that nobody owns and deletes what it left.
// force: also when a profile is being taken right now ("disable" and
// "uninstall": nothing of ours stays).
func Sweep(force bool) Swept { return sweep(force) }
