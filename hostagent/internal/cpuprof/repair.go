package cpuprof

import (
	"encoding/binary"
	"strings"
)

// Why a repair. The kernel walks a 32-bit stack along the EBP chain: every
// frame gives the return address of the function that owns it. Code that runs
// without a frame of its own is seen with the frame of the function above it,
// so the walk goes from it straight to that function's caller: one method is
// missing. Such code is
//   - the CLR's assembly helpers (JIT_LMul, the 64-bit multiplication, hid the
//     direct caller in about half of the samples of the first proof),
//   - any function in its first two instructions or at its "ret",
//   - a small method the JIT made without a frame,
//   - a stub the CLR generates (interface call).
//
// What is missing is always the owner of the next frame, and the return
// address that IS there says which call was made to it. When that call names
// its target, the missing method is that target. When it goes through a
// register (virtual call, delegate, interface) the other samples of the same
// window say what that call calls; the method is put back only when exactly
// one of them is also seen to reach the code that follows. Otherwise the
// place gets the frame NoCallerName: the time stays right, and the reader
// sees that a caller is not known there. The frame stands for one caller or
// several: a method without a frame that was called by another such method
// hides both, up to the nearest method that has a frame.

// Memory reads the profiled process; nil when the bytes cannot be read.
type Memory interface {
	Read(addr uint64, n int) []byte
}

// What the call that ends at a return address is.
const (
	siteNone     = iota // not a call this code knows
	siteMethod          // names a method (directly or through a fixed cell)
	siteNative          // names code in a module (a runtime helper)
	siteStub            // names code that is neither: a generated stub (interface call)
	siteIndirect        // through a register: virtual call, delegate
	siteUnreadable
)

type site struct {
	kind   int
	target uint64 // where the call goes, unless it is through a register
}

// RepairStats counts adjacent frame pairs (callee, caller) of 32-bit stacks.
type RepairStats struct {
	Pairs   int `json:"pairs"`
	CallOK  int `json:"call_names_callee"`
	FrameOK int `json:"callee_owns_the_frame"`
	Native  int `json:"call_names_native_callee"`
	Assumed int `json:"native_not_checked"`
	// a method put back
	Inserted       int `json:"inserted_call_names_it"`
	InsertedNative int `json:"inserted_native"`
	Inferred       int `json:"inserted_from_other_samples"`
	Marked         int `json:"caller_not_known"`
	// why a caller stayed unknown
	MarkNoneSeen  int `json:"not_known_nothing_seen_at_the_call"`
	MarkNoneFits  int `json:"not_known_none_reaches_the_callee"`
	MarkManyFit   int `json:"not_known_several_reach_the_callee"`
	MarkedMidWalk int `json:"not_known_below_the_leaf"`
	// samples
	Samples         int `json:"samples"`
	SamplesInserted int `json:"samples_inserted"`
	SamplesInferred int `json:"samples_inserted_from_other_samples"`
	SamplesMarked   int `json:"samples_caller_not_known"`
}

type Repairer struct {
	sym    *Symbols
	mem    Memory
	sites  map[uint64]site
	framed map[uint64]bool
	calls  map[uint64]map[uint64]bool // start of a method → what its code calls by name
	// What the samples whose walk was right say: the methods a call was seen
	// to call, and the methods a method was seen called from.
	seenAt   map[uint64]map[uint64]bool // return address → starts of methods
	seenFrom map[uint64]map[uint64]bool // start of a method → starts of its callers
	st       RepairStats
	// Where a caller stayed unknown: "callee ← the caller the walk gave".
	// A frameless method that every request goes through (the six bytes of
	// an ASP.NET page's ProcessRequest) makes one such place for nearly
	// every sample; the profile names the places so that the reader sees it
	// is one known spot and not the stacks falling apart.
	spots map[string]int
	// How many samples the stack being fixed stands for: equal stacks are
	// fixed once.
	w int
}

// Stats — what was counted so far.
func (r *Repairer) Stats() RepairStats { return r.st }

// Places — where a caller stayed unknown, "callee ← caller the walk gave",
// with the number of samples.
func (r *Repairer) Places() map[string]int { return r.spots }

func NewRepairer(sym *Symbols, mem Memory) *Repairer {
	return &Repairer{sym: sym, mem: mem, sites: map[uint64]site{}, framed: map[uint64]bool{}, calls: map[uint64]map[uint64]bool{},
		seenAt: map[uint64]map[uint64]bool{}, seenFrom: map[uint64]map[uint64]bool{}, spots: map[string]int{}, w: 1}
}

func le32(b []byte) uint64 { return uint64(binary.LittleEndian.Uint32(b)) }

// follow goes through the jumps the CLR puts before a method (precode) to its code.
func (r *Repairer) follow(t uint64) uint64 {
	for range 4 {
		if r.sym.MethodAt(t) != nil {
			return t
		}
		b := r.mem.Read(t, 12)
		if b == nil {
			return t
		}
		switch {
		case b[0] == 0xE9: // jmp rel32
			t = (t + 5 + le32(b[1:])) & 0xffffffff
		case b[0] == 0xB8 && (b[5] == 0x89 || b[5] == 0x8B) && b[7] == 0xE9: // mov eax,imm; mov r,r; jmp
			t = (t + 12 + le32(b[8:])) & 0xffffffff
		case b[0] == 0xB8 && b[5] == 0x90 && b[6] == 0xE9: // mov eax,imm; nop; jmp
			t = (t + 11 + le32(b[7:])) & 0xffffffff
		case b[0] == 0xB8 && b[5] == 0xE9: // mov eax,imm; jmp
			t = (t + 10 + le32(b[6:])) & 0xffffffff
		case b[0] == 0xFF && b[1] == 0x25: // jmp [mem]
			p := r.mem.Read(le32(b[2:]), 4)
			if p == nil {
				return t
			}
			t = le32(p)
		default:
			return t
		}
	}
	return t
}

// Dispatch32 — t is the stub of an interface call that has seen one type so
// far ("cmp [ecx], type; jne; jmp method"): the method it jumps to.
func (r *Repairer) Dispatch32(t uint64) (uint64, bool) {
	b := r.mem.Read(t, 17)
	if b == nil || b[0] != 0x81 || b[1] != 0x39 || b[6] != 0x0F || b[7] != 0x85 || b[12] != 0xE9 {
		return 0, false
	}
	to := r.follow((t + 17 + le32(b[13:])) & 0xffffffff)
	return to, r.sym.MethodAt(to) != nil
}

// Dispatch64 — a is inside such a stub of a 64-bit process ("mov rax, type;
// cmp [rcx], rax; jne; mov rax, method; jmp rax"): the method it jumps to.
func Dispatch64(sym *Symbols, mem Memory, a uint64) (uint64, bool) {
	for _, off := range []uint64{0, 10, 13, 19, 23, 25, 29} {
		b := mem.Read(a-off, 31)
		if b == nil || b[0] != 0x48 || b[1] != 0xB8 || b[10] != 0x48 || b[11] != 0x39 || b[12] != 0x01 {
			continue
		}
		var to uint64
		switch {
		case b[13] == 0x0F && b[14] == 0x85 && b[19] == 0x48 && b[20] == 0xB8 && b[29] == 0xFF && b[30] == 0xE0:
			to = binary.LittleEndian.Uint64(b[21:])
		case b[13] == 0x48 && b[14] == 0xB8 && b[23] == 0x75 && b[25] == 0xFF && b[26] == 0xE0:
			to = binary.LittleEndian.Uint64(b[15:])
		default:
			continue
		}
		for range 4 { // the jumps before the method's code
			if sym.MethodAt(to) != nil {
				return to, true
			}
			p := mem.Read(to, 22)
			switch {
			case p == nil:
				return 0, false
			case p[0] == 0xE9:
				to = uint64(int64(to) + 5 + int64(int32(binary.LittleEndian.Uint32(p[1:]))))
			case p[0] == 0x49 && p[1] == 0xBA && p[10] == 0x48 && p[11] == 0xB8 && p[20] == 0xFF && p[21] == 0xE0:
				to = binary.LittleEndian.Uint64(p[12:])
			default:
				return 0, false
			}
		}
		return 0, false
	}
	return 0, false
}

func (r *Repairer) classify(t uint64) site {
	t = r.follow(t)
	switch {
	case r.sym.MethodAt(t) != nil:
		return site{siteMethod, t}
	case r.sym.ModuleOf(t) != nil:
		return site{siteNative, t}
	}
	return site{siteStub, t}
}

// modrm of an FF /2 (call) instruction: what kind of operand follows.
func callModRM(b byte) (mod, rm byte, ok bool) {
	return b >> 6, b & 7, (b>>3)&7 == 2
}

// siteOf decodes the call instruction that ends at ret (32-bit code).
func (r *Repairer) siteOf(ret uint64) site {
	if s, ok := r.sites[ret]; ok {
		return s
	}
	s := r.decode(ret)
	r.sites[ret] = s
	return s
}

func (r *Repairer) decode(ret uint64) site {
	if ret < 7 {
		return site{kind: siteNone}
	}
	b := r.mem.Read(ret-7, 7)
	if b == nil {
		return site{kind: siteUnreadable}
	}
	var guess *site
	if b[1] == 0xFF && b[2] == 0x15 { // call [abs32]
		if p := r.mem.Read(le32(b[3:]), 4); p != nil {
			s := r.classify(le32(p))
			if s.kind != siteStub {
				return s
			}
			guess = &s
		}
	}
	if b[2] == 0xE8 { // call rel32
		s := r.classify((ret + le32(b[3:])) & 0xffffffff)
		if s.kind != siteStub {
			return s
		}
		if guess == nil {
			guess = &s
		}
	}
	// call through a register or a register-based address
	if mod, rm, ok := callModRM(b[6]); ok && b[5] == 0xFF && (mod == 3 || (mod == 0 && rm != 4 && rm != 5)) {
		return site{kind: siteIndirect}
	}
	if mod, rm, ok := callModRM(b[5]); ok && b[4] == 0xFF && mod == 1 && rm != 4 {
		return site{kind: siteIndirect}
	}
	if mod, rm, ok := callModRM(b[2]); ok && b[1] == 0xFF && mod == 2 && rm != 4 {
		return site{kind: siteIndirect}
	}
	if mod, rm, ok := callModRM(b[4]); ok && b[3] == 0xFF && mod == 1 && rm == 4 { // [sib+d8]
		return site{kind: siteIndirect}
	}
	if mod, rm, ok := callModRM(b[5]); ok && b[4] == 0xFF && mod == 0 && rm == 4 { // [sib]
		return site{kind: siteIndirect}
	}
	if mod, rm, ok := callModRM(b[1]); ok && b[0] == 0xFF && mod == 2 && rm == 4 { // [sib+d32]
		return site{kind: siteIndirect}
	}
	if guess != nil {
		return *guess
	}
	return site{kind: siteNone}
}

// hasFrame — the method starts with "push ebp; mov ebp, esp".
func (r *Repairer) hasFrame(m *Method) bool {
	if v, ok := r.framed[m.Start]; ok {
		return v
	}
	b := r.mem.Read(m.Start, 3)
	v := b != nil && b[0] == 0x55 && b[1] == 0x8B && b[2] == 0xEC
	r.framed[m.Start] = v
	return v
}

// owns — did the code at stack[i] run on a frame of its own when the sample
// was taken, so that the next address is its caller? known is false where it
// cannot be told (native code, whose functions this code does not know).
func (r *Repairer) owns(stack []uint64, i int) (yes, known bool) {
	a := stack[i]
	if a >= KernelSpace {
		return false, false
	}
	leaf := i == userLeaf(stack)
	if m := r.sym.MethodOf(a); m != nil {
		if !r.hasFrame(m) {
			return false, true
		}
		if !leaf {
			return true, true // it called on: past its first instructions
		}
		if a-m.Start < 3 {
			return false, true // "push ebp" or "mov ebp, esp" not done yet
		}
		b := r.mem.Read(a, 1)
		return b != nil && b[0] != 0xC3 && b[0] != 0xC2, true // at "ret" the frame is gone
	}
	if r.sym.ModuleOf(a) != nil {
		return false, false
	}
	// Generated code that is no method: a stub. As the leaf it has no frame;
	// below the leaf it is the CLR's own transition, with a frame it builds.
	return false, leaf
}

// userLeaf — where the code of the process starts in a stack: an interrupt
// puts frames of the kernel above it.
func userLeaf(stack []uint64) int {
	for i, a := range stack {
		if a < KernelSpace {
			return i
		}
	}
	return len(stack)
}

func add(m map[uint64]map[uint64]bool, k, v uint64) {
	if m[k] == nil {
		m[k] = map[uint64]bool{}
	}
	m[k][v] = true
}

// Learn takes from one stack what is certain: where the walk was right, the
// call at the return address called that method.
func (r *Repairer) Learn(stack []uint64) {
	for i := 0; i+1 < len(stack); i++ {
		a, ret := stack[i], stack[i+1]
		if a >= KernelSpace || ret >= KernelSpace {
			continue
		}
		cm := r.sym.MethodOf(ret)
		if s := r.siteOf(ret); s.kind == siteMethod && cm != nil {
			add(r.seenFrom, s.target, cm.Start)
		}
		callee := r.sym.MethodOf(a)
		if callee == nil {
			continue
		}
		if yes, known := r.owns(stack, i); !yes || !known {
			continue
		}
		add(r.seenAt, ret, callee.Start)
		if cm != nil {
			add(r.seenFrom, callee.Start, cm.Start)
		}
	}
}

// callsOf — what the code of a method calls by name: methods, runtime helpers
// and stubs; through the stub of an interface call also the method behind it.
// The bytes are searched for the two call instructions the JIT writes; a
// chance match gives an address nobody asks for.
func (r *Repairer) callsOf(start uint64) map[uint64]bool {
	if c, ok := r.calls[start]; ok {
		return c
	}
	c := map[uint64]bool{}
	r.calls[start] = c
	m := r.sym.MethodAt(start)
	if m == nil {
		return c
	}
	b := r.mem.Read(start, int(min(m.Size, 64<<10)))
	note := func(t uint64) {
		t = r.follow(t)
		c[t] = true
		if to, ok := r.Dispatch32(t); ok {
			c[to] = true
		}
	}
	for i := 0; i+5 <= len(b); i++ {
		switch {
		case b[i] == 0xE8:
			note((start + uint64(i) + 5 + le32(b[i+1:])) & 0xffffffff)
		case b[i] == 0xFF && b[i+1] == 0x15 && i+6 <= len(b):
			if p := r.mem.Read(le32(b[i+2:]), 4); p != nil {
				note(le32(p))
			}
		}
	}
	return c
}

// near — t is the start of the code that holds a: the same module, or the
// same stub.
func (r *Repairer) near(t, a uint64) bool {
	if t > a {
		return false
	}
	if m := r.sym.ModuleOf(a); m != nil {
		return t >= m.Start && a-t < 0x400
	}
	return r.sym.ModuleOf(t) == nil && r.sym.MethodOf(t) == nil && a-t < 0x40
}

// infer names the method missing between stack[i] and the call at ret, from
// what the other samples saw that call call. 0 = not known.
func (r *Repairer) infer(a uint64, callee *Method, ret uint64, s site) uint64 {
	cand := map[uint64]bool{}
	for m := range r.seenAt[ret] {
		cand[m] = true
	}
	if s.kind == siteStub {
		if to, ok := r.Dispatch32(s.target); ok {
			cand[to] = true
		}
	}
	if len(cand) == 0 {
		r.st.MarkNoneSeen += r.w
		return 0
	}
	// The start of the code a is in, when it is no method: the nearest
	// address at or below it that one of the candidates calls.
	var entry uint64
	if callee == nil {
		for m := range cand {
			for t := range r.callsOf(m) {
				if t > entry && r.near(t, a) {
					entry = t
				}
			}
		}
	}
	var pick uint64
	n := 0
	for m := range cand {
		ok := false
		switch {
		case callee != nil:
			ok = r.seenFrom[callee.Start][m] || r.callsOf(m)[callee.Start]
		case entry != 0:
			ok = r.callsOf(m)[entry]
		}
		if ok {
			pick = m
			n++
		}
	}
	switch n {
	case 1:
		return pick
	case 0:
		r.st.MarkNoneFits += r.w
	default:
		r.st.MarkManyFit += r.w
	}
	return 0
}

// Fix returns the stack (leaf first) with the methods the walk skipped put
// back. An inserted frame is the start address of its method, or the address
// Symbols.Name gives NoCallerName for. weight is the number of samples that
// had this stack. Learn must have seen every stack of the window before.
func (r *Repairer) Fix(stack []uint64, weight int) []uint64 {
	r.w = weight
	out := make([]uint64, 0, len(stack)+2)
	inserted, inferred, marked := false, false, false
	r.st.Samples += r.w
	leaf := userLeaf(stack)
	for i, a := range stack {
		out = append(out, a)
		if i+1 == len(stack) {
			break
		}
		ret := stack[i+1]
		if a >= KernelSpace || ret >= KernelSpace {
			continue
		}
		r.st.Pairs += r.w
		callee, cm := r.sym.MethodOf(a), r.sym.MethodOf(ret)
		s := r.siteOf(ret)
		if callee == nil && cm != nil && strings.Contains(cm.Name, "IL_STUB") {
			s.kind = siteNative // the stub the CLR makes to call native code: through a register, and right
		}
		yes, known := r.owns(stack, i)
		switch {
		case s.kind == siteMethod && callee != nil && callee.Start == s.target:
			r.st.CallOK += r.w
			continue
		case s.kind == siteMethod:
			out = append(out, s.target)
			r.st.Inserted += r.w
			inserted = true
			continue
		case s.kind == siteNative && callee == nil:
			// A helper was called and native code is what follows. Another
			// module: the helper itself is the one that is missing.
			if ma, mt := r.sym.ModuleOf(a), r.sym.ModuleOf(s.target); ma != nil && mt != nil && ma != mt && cm != nil {
				out = append(out, s.target)
				r.st.InsertedNative += r.w
				inserted = true
				continue
			}
			r.st.Native += r.w
			continue
		case known && yes:
			r.st.FrameOK += r.w
			continue
		case !known && (i > leaf || cm == nil):
			// Native code that called on has a frame of its own (Windows and
			// the CLR are built so; only their small assembly helpers are
			// not, and those do not call on). Native code under native code
			// cannot be checked at all.
			r.st.Assumed += r.w
			continue
		}
		// The code at a ran on the frame of a function that is not in the
		// stack: a method is missing here.
		if m := r.infer(a, callee, ret, s); m != 0 {
			out = append(out, m)
			r.st.Inferred += r.w
			inferred = true
			continue
		}
		out = append(out, noCaller)
		r.st.Marked += r.w
		marked = true
		r.spots[r.sym.Name(a)+" ← "+r.sym.Name(ret)] += r.w
		if i > leaf {
			r.st.MarkedMidWalk += r.w
		}
	}
	if inserted || inferred {
		r.st.SamplesInserted += r.w
	}
	if inferred {
		r.st.SamplesInferred += r.w
	}
	if marked {
		r.st.SamplesMarked += r.w
	}
	return out
}
