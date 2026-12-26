// Package cpuprof turns CPU samples of a .NET Framework process into a
// profile: names for addresses, the repair of 32-bit stacks, folding and
// pprof (docs/agent/iis-profiling-plan.md, slice 1). It is pure: addresses
// and bytes in, a profile out. Who takes the samples is internal/etwprof.
package cpuprof

import (
	"sort"
)

// Method is JIT-compiled code as the CLR announced it.
type Method struct {
	Start uint64
	Size  uint32
	Name  string // type and method, "Shop.Checkout.Total"
}

// Module is a loaded image; Name is its file name in lower case, no folder.
type Module struct {
	Start, End uint64
	Name       string
}

// Frames that stand for something that has no name of its own.
const (
	// NoCallerName — a 32-bit stack where a caller could not be read: one
	// caller or several in a row are missing there, see Repairer.
	NoCallerName = "[çağıran okunamadı]"
	// CutName is the root of a stack that does not reach the start of its thread.
	CutName = "[yığın kesik]"
	// UnnamedName — generated code whose name was over the limit of the list
	// of methods.
	UnnamedName = "[adı alınmadı]"
	KernelName  = "[kernel]"
	UnknownName = "[unknown]"
	StubName    = "[stub]"
)

const (
	// KernelSpace — addresses from here on belong to the kernel.
	KernelSpace = 0xffff000000000000
	// noCaller stands in a repaired stack where a caller could not be read.
	// No code lives at address 1.
	noCaller = 1
)

// Symbols names the addresses of one process.
type Symbols struct {
	Methods []Method // sorted by Start once Sort ran
	Modules []Module
	// Other names what is neither a method nor in a module; may be nil.
	Other func(a uint64) string
}

// Sort puts the methods in order; MethodOf needs it.
func (s *Symbols) Sort() {
	sort.SliceStable(s.Methods, func(i, j int) bool { return s.Methods[i].Start < s.Methods[j].Start })
}

// MethodOf — the method whose code holds a.
func (s *Symbols) MethodOf(a uint64) *Method {
	i := sort.Search(len(s.Methods), func(i int) bool { return s.Methods[i].Start > a })
	if i > 0 && a < s.Methods[i-1].Start+uint64(s.Methods[i-1].Size) {
		return &s.Methods[i-1]
	}
	return nil
}

// MethodAt — the method that starts exactly at a.
func (s *Symbols) MethodAt(a uint64) *Method {
	if m := s.MethodOf(a); m != nil && m.Start == a {
		return m
	}
	return nil
}

// ModuleOf — the image that holds a.
func (s *Symbols) ModuleOf(a uint64) *Module {
	for i := range s.Modules {
		if a >= s.Modules[i].Start && a < s.Modules[i].End {
			return &s.Modules[i]
		}
	}
	return nil
}

// Name is the frame an address becomes: the method, else "[module]".
func (s *Symbols) Name(a uint64) string {
	if a == noCaller {
		return NoCallerName
	}
	if m := s.MethodOf(a); m != nil {
		return m.Name
	}
	if a >= KernelSpace {
		return KernelName
	}
	if m := s.ModuleOf(a); m != nil {
		return "[" + m.Name + "]"
	}
	if s.Other != nil {
		return s.Other(a)
	}
	return UnknownName
}
