package cpuprof

import (
	"encoding/binary"
	"fmt"
	"time"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

// The window: how long one profile samples.
const (
	DefaultWindow = 10 * time.Second
	MinWindow     = time.Second
	MaxWindow     = 60 * time.Second
	// MaxProcesses of one window: Windows filters the CLR's events for at
	// most eight process IDs.
	MaxProcesses = 8
	// DefaultPeriod is Windows' own time between two samples of a CPU. It is
	// a setting of the whole machine and is never changed here.
	DefaultPeriod = time.Millisecond
)

// CheckWindow says why d cannot be the length of a window.
func CheckWindow(d time.Duration) error {
	if d < MinWindow || d > MaxWindow {
		return fmt.Errorf("süre %d ile %d saniye arasında olmalı (istenen: %s)", MinWindow/time.Second, MaxWindow/time.Second, d)
	}
	return nil
}

// Buffers — the least and the most 64 KB buffers the session may use on a
// machine with that many CPUs. Windows wants two for each CPU; twice that is
// room for a burst. 64 CPUs: at most 256 buffers, 16 MB of kernel memory;
// never more than 64 MB.
func Buffers(cpus int) (least, most uint32) {
	n := uint32(max(cpus, 1))
	most = min(max(64, 4*n), 1024)
	return min(max(16, 2*n), most), most
}

// Limits of what one window keeps in memory. What is over is counted, never
// kept: a busy server with many CPUs or an application with very many
// methods must not make the profiler large.
type Limits struct {
	Samples     int // stacks
	Frames      int // addresses of all stacks together
	Methods     int // names of methods
	MethodBytes int // bytes of the events that brought them
}

// DefaultLimits — 400,000 samples are 10 s of 40 busy CPUs; their addresses
// at most 64 MB. 250,000 methods and 64 MB of their events were about 2.5
// times the largest list that was measured (docs/agent/iis-profiling-plan.md).
func DefaultLimits() Limits {
	return Limits{Samples: 400_000, Frames: 8 << 20, Methods: 250_000, MethodBytes: 64 << 20}
}

// SampleKey is what the parts of one sample share: Windows sends the kernel
// part and the user part of a stack as two events.
type SampleKey struct {
	Time   uint64
	Thread uint32
}

// Stacks keeps the samples of one process, leaf first.
type Stacks struct {
	m      map[SampleKey][]uint64
	frames int
}

// Counter is the part of Limits the stacks of all processes of a window
// share.
type Counter struct {
	lim             Limits
	samples, frames int
}

// NewCounter starts a window.
func NewCounter(l Limits) *Counter { return &Counter{lim: l} }

// Samples kept so far.
func (c *Counter) Samples() int { return c.samples }

// Add keeps one event of a stack. false: the window is full and this sample
// was not kept; whoever samples must end the window now.
func (s *Stacks) Add(c *Counter, k SampleKey, frames []uint64) bool {
	if s.m == nil {
		s.m = map[SampleKey][]uint64{}
	}
	old, seen := s.m[k]
	if !seen && (c.samples >= c.lim.Samples || c.frames+len(frames) > c.lim.Frames) {
		return false
	}
	if !seen {
		c.samples++
	}
	c.frames += len(frames)
	s.frames += len(frames)
	s.m[k] = append(old, frames...)
	return true
}

// Len is the number of samples.
func (s *Stacks) Len() int { return len(s.m) }

// Group is one stack of addresses and how many samples had it.
type Group struct {
	Stack []uint64
	N     int
}

// Groups puts equal stacks together. A page that burns CPU gives ten
// thousand samples and about a hundred different stacks; naming every sample
// cost a second of CPU after the window (run 51942365427).
func (s *Stacks) Groups() []*Group {
	by := map[string]*Group{}
	out := make([]*Group, 0, 64)
	for _, st := range s.m {
		// The key shares the memory of the stack; nothing changes it later.
		k := unsafe.String((*byte)(unsafe.Pointer(unsafe.SliceData(st))), 8*len(st))
		if g := by[k]; g != nil {
			g.N++
			continue
		}
		g := &Group{Stack: st, N: 1}
		by[k] = g
		out = append(out, g)
	}
	return out
}

// ParseStack reads a stack event of the kernel (StackWalk, opcode 32): the
// process, the key of its sample and the addresses, leaf first, appended to
// buf.
func ParseStack(d []byte, buf []uint64) (pid uint32, k SampleKey, frames []uint64, ok bool) {
	if len(d) < 16 {
		return 0, k, buf, false
	}
	k = SampleKey{Time: binary.LittleEndian.Uint64(d), Thread: binary.LittleEndian.Uint32(d[12:])}
	for i := 16; i+8 <= len(d); i += 8 {
		buf = append(buf, binary.LittleEndian.Uint64(d[i:]))
	}
	return binary.LittleEndian.Uint32(d[8:]), k, buf, true
}

// Budget bounds the list of methods of one window.
type Budget struct {
	lim                    Limits
	Events, Bytes, Dropped int
}

// NewBudget starts a window.
func NewBudget(l Limits) *Budget { return &Budget{lim: l} }

// Take counts one event that carries a method. false: over the limit, the
// name is not kept.
func (b *Budget) Take(size int) bool {
	b.Events++
	b.Bytes += size
	if b.Events > b.lim.Methods || b.Bytes > b.lim.MethodBytes {
		b.Dropped++
		return false
	}
	return true
}

// Over — at least one name was not kept.
func (b *Budget) Over() bool { return b.Dropped > 0 }

// maxName — a longer name of a method is cut.
const maxName = 1024

// ParseMethod reads the event with which the CLR announces compiled code
// (MethodLoadVerbose and MethodDCStartVerbose): start, size and name.
func ParseMethod(d []byte) (Method, bool) {
	// MethodID, ModuleID, start (8 bytes each), size, token, flags (4 each),
	// then the name of the type and of the method, UTF-16 with a zero.
	if len(d) <= 36 {
		return Method{}, false
	}
	ns, rest := wstr(d[36:])
	n, _ := wstr(rest)
	name := n
	switch {
	case n == "":
		name = ns
	case ns != "":
		name = ns + "." + n
	}
	if name == "" {
		return Method{}, false
	}
	if len(name) > maxName {
		cut := maxName
		for cut > 0 && !utf8.RuneStart(name[cut]) {
			cut--
		}
		name = name[:cut] + "…"
	}
	return Method{Start: binary.LittleEndian.Uint64(d[16:]), Size: binary.LittleEndian.Uint32(d[24:]), Name: name}, true
}

// wstr reads a UTF-16 text that ends with a zero, and what follows it.
func wstr(b []byte) (string, []byte) {
	var u []uint16
	for i := 0; i+1 < len(b); i += 2 {
		c := binary.LittleEndian.Uint16(b[i:])
		if c == 0 {
			return string(utf16.Decode(u)), b[i+2:]
		}
		u = append(u, c)
	}
	return string(utf16.Decode(u)), nil
}
