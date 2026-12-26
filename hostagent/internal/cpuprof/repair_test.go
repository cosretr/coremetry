package cpuprof

import (
	"encoding/binary"
	"reflect"
	"testing"
)

type fakeMem map[uint64]byte

func (m fakeMem) Read(a uint64, n int) []byte {
	out := make([]byte, n)
	for i := range out {
		b, ok := m[a+uint64(i)]
		if !ok && i < 3 {
			// unmapped where it matters; the tail of a read may be padding
			if _, any := m[a]; !any {
				return nil
			}
		}
		out[i] = b
	}
	return out
}

func (m fakeMem) put(a uint64, b ...byte) {
	for i, v := range b {
		m[a+uint64(i)] = v
	}
}

func (m fakeMem) fill(a uint64, n int) {
	for i := range n {
		m[a+uint64(i)] = 0x90
	}
}

func rel(from, to uint64) []byte {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], uint32(to-from))
	return b[:]
}

func abs(a uint64) []byte { return rel(0, a) }

// The process of the tests: a page that calls Totals by name and Add through
// a register; Totals calls Spin through a cell, Spin and Div call helpers of
// the CLR; Line and Lambda have no frame. web is code of a library that came
// compiled, it calls the page through a register.
const (
	tPage, tTotals, tSpin, tAdd, tTax, tLine, tLambda = 0x1000, 0x2000, 0x3000, 0x4000, 0x5000, 0x6000, 0x6800
	tCLR, tWeb                                        = 0x70000000, 0x60000000
	tMul, tDiv, tMod                                  = tCLR + 0x1230, tCLR + 0x2000, tCLR + 0x2100
	tStub                                             = 0xA000
	tVirtual, tDirect, tIface, tLineCall              = tPage + 0x63, tPage + 0x55, tPage + 0x76, tPage + 0x85
	tWebCall                                          = tWeb + 0x103
)

func testProcess() (*Symbols, fakeMem) {
	sym := &Symbols{
		Methods: []Method{{tSpin, 0x80, "Sample.Spin"}, {tPage, 0x100, "ASP.page"}, {tTotals, 0x40, "Sample.Totals"}, {tAdd, 0x40, "Sample.Basket.Add"},
			{tTax, 0x40, "Sample.TaxBasket.Add"}, {tLine, 0x20, "Sample.Line"}, {tLambda, 0x20, "Sample.Lambda"}},
		Modules: []Module{{Start: tCLR, End: tCLR + 0x800000, Name: "clr.dll"}, {Start: tWeb, End: tWeb + 0x10000, Name: "system.web.ni.dll"}},
	}
	sym.Sort()
	mem := fakeMem{}
	for _, m := range sym.Methods {
		mem.fill(m.Start, int(m.Size))
	}
	mem.fill(tWeb, 0x200)
	mem.fill(tMul, 0x40)
	mem.fill(tDiv, 0x200)
	for _, framed := range []uint64{tPage, tTotals, tSpin, tAdd, tTax} {
		mem.put(framed, 0x55, 0x8B, 0xEC)
	}
	mem.put(tSpin+0x7f, 0xC3)
	mem.put(tPage+0x50, append([]byte{0xE8}, rel(tPage+0x55, tTotals)...)...)     // call Totals
	mem.put(tPage+0x60, 0xFF, 0x50, 0x10)                                         // call [eax+16]: Add of some basket
	mem.put(tPage+0x70, append([]byte{0xFF, 0x15}, abs(0x9100)...)...)            // call [cell]: an interface
	mem.put(0x9100, abs(tStub)...)                                                //
	mem.put(tStub, 0x81, 0x39, 1, 2, 3, 4, 0x0F, 0x85, 0, 0, 0, 0, 0xE9)          // cmp [ecx], type; jne; jmp Lambda
	mem.put(tStub+13, rel(tStub+17, tLambda)...)                                  //
	mem.put(tPage+0x80, append([]byte{0xE8}, rel(tPage+0x85, tLine)...)...)       // call Line
	mem.put(tTotals+0x10, append([]byte{0xFF, 0x15}, abs(0x9000)...)...)          // call [cell]
	mem.put(0x9000, abs(0x8000)...)                                               // cell → precode
	mem.put(0x8000, append([]byte{0xE9}, rel(0x8005, tSpin)...)...)               // precode: jmp Spin
	mem.put(0x8005, 0, 0, 0, 0, 0, 0, 0)                                          //
	mem.put(tSpin+0x20, append([]byte{0xE8}, rel(tSpin+0x25, tMul)...)...)        // call JIT_LMul
	mem.put(tAdd+0x20, append([]byte{0xE8}, rel(tAdd+0x25, tMod)...)...)          // call JIT_LMod
	mem.put(tTax+0x20, append([]byte{0xE8}, rel(tTax+0x25, tDiv)...)...)          // call JIT_LDiv
	mem.put(tLambda+0x10, append([]byte{0xE8}, rel(tLambda+0x15, tTotals)...)...) // call Totals
	mem.put(tWeb+0x100, 0xFF, 0x50, 0x0C)                                         // call [eax+12]: the page
	return sym, mem
}

func TestRepair(t *testing.T) {
	const root = tCLR + 0x500000
	// What the window saw besides the stack under test.
	whole := [][]uint64{
		{tSpin + 0x10, tTotals + 0x16, tDirect, tWebCall, root}, // the page under the library
		{tAdd + 0x30, tVirtual, tWebCall, root},                 // both baskets under the virtual call
		{tTax + 0x30, tVirtual, tWebCall, root},
		{tLine + 0x8, tLineCall, tWebCall, root},
	}
	for _, c := range []struct {
		name     string
		in, want []uint64
		check    func(RepairStats) bool
	}{
		{"helper without a frame hides Spin", []uint64{tMul + 4, tTotals + 0x16, tDirect, tWebCall, root}, []uint64{tMul + 4, tSpin, tTotals + 0x16, tDirect, tWebCall, root},
			func(s RepairStats) bool { return s.Inserted == 1 && s.Marked == 0 }},
		{"whole", []uint64{tSpin + 0x10, tTotals + 0x16, tDirect, tWebCall, root}, nil,
			func(s RepairStats) bool {
				return s.CallOK == 2 && s.FrameOK == 1 && s.Inserted+s.Inferred+s.Marked == 0
			}},
		{"first instruction of Spin hides Totals", []uint64{tSpin, tDirect, tWebCall, root}, []uint64{tSpin, tTotals, tDirect, tWebCall, root}, nil},
		{"virtual call into a method with a frame", []uint64{tAdd + 0x10, tVirtual, tWebCall, root}, nil,
			func(s RepairStats) bool { return s.FrameOK == 2 && s.Marked == 0 }},
		// The call does not say which Add; only TaxBasket.Add calls the helper the sample is in.
		{"first instruction of a helper under a virtual call", []uint64{tDiv + 1, tVirtual, tWebCall, root}, []uint64{tDiv + 1, tTax, tVirtual, tWebCall, root},
			func(s RepairStats) bool { return s.Inferred == 1 && s.SamplesInferred == 1 }},
		{"the end of a helper under a virtual call", []uint64{tMod + 0x69, tVirtual, tWebCall, root}, []uint64{tMod + 0x69, tAdd, tVirtual, tWebCall, root}, nil},
		// A method in its first instruction under the library: the page is missing, and the page calls Line by name.
		{"first instruction of a method under the library", []uint64{tLine, tWebCall, root}, []uint64{tLine, tPage, tWebCall, root},
			func(s RepairStats) bool { return s.Inferred == 1 }},
		{"at the ret of a method under the library", []uint64{tSpin + 0x7f, tWebCall, root}, []uint64{tSpin + 0x7f, noCaller, tWebCall, root},
			func(s RepairStats) bool { return s.Marked == 1 && s.MarkNoneFits == 1 && s.SamplesMarked == 1 }},
		// Add was seen called by the page, so the page is what is missing.
		{"first instruction of a virtual method under the library", []uint64{tAdd + 1, tWebCall, root}, []uint64{tAdd + 1, tPage, tWebCall, root}, nil},
		// The stub of the interface call is the leaf; the page calls that stub.
		{"stub of an interface call under the library", []uint64{tStub + 6, tWebCall, root}, []uint64{tStub + 6, tPage, tWebCall, root}, nil},
		// Lambda has no frame and called on: the page is missing above it, and the stub at the page's call goes to Lambda.
		{"a method without a frame that called on", []uint64{tSpin + 0x10, tTotals + 0x16, tLambda + 0x15, tWebCall, root},
			[]uint64{tSpin + 0x10, tTotals + 0x16, tLambda + 0x15, tPage, tWebCall, root}, nil},
		// Nothing was seen at this call of the library.
		{"nothing known about the call", []uint64{tLine, tWeb + 0x83, root}, []uint64{tLine, noCaller, tWeb + 0x83, root},
			func(s RepairStats) bool { return s.Marked == 1 && s.MarkNoneSeen == 1 }},
		{"native code under native code is left alone", []uint64{tMul + 4, tWebCall, root}, nil,
			func(s RepairStats) bool { return s.Assumed == 2 && s.Marked == 0 }},
		{"an interrupt above the helper", []uint64{KernelSpace + 5, tMul + 4, tTotals + 0x16, tDirect, tWebCall, root},
			[]uint64{KernelSpace + 5, tMul + 4, tSpin, tTotals + 0x16, tDirect, tWebCall, root}, nil},
	} {
		sym, mem := testProcess()
		mem.put(tWeb+0x80, 0xFF, 0x50, 0x0C)
		r := NewRepairer(sym, mem)
		for _, s := range whole {
			r.Learn(s)
		}
		r.Learn(c.in)
		want := c.want
		if want == nil {
			want = c.in
		}
		if got := r.Fix(c.in, 1); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %x, want %x (%+v)", c.name, got, want, r.st)
		}
		if c.check != nil && !c.check(r.st) {
			t.Errorf("%s: %+v", c.name, r.st)
		}
	}
}

// Two methods are seen at one call and both reach the code that follows: no guess.
func TestRepairDoesNotGuess(t *testing.T) {
	sym, mem := testProcess()
	mem.put(tAdd+0x30, append([]byte{0xE8}, rel(tAdd+0x35, tDiv)...)...) // Basket.Add calls JIT_LDiv too
	r := NewRepairer(sym, mem)
	for _, s := range [][]uint64{{tAdd + 0x38, tVirtual, tWebCall}, {tTax + 0x30, tVirtual, tWebCall}} {
		r.Learn(s)
	}
	in := []uint64{tDiv + 1, tVirtual, tWebCall}
	if got, want := r.Fix(in, 1), []uint64{tDiv + 1, noCaller, tVirtual, tWebCall}; !reflect.DeepEqual(got, want) || r.st.MarkManyFit != 1 {
		t.Errorf("%x, want %x (%+v)", got, want, r.st)
	}
	if n := sym.Name(noCaller); n != NoCallerName {
		t.Errorf("%q", n)
	}
}

func TestDispatch64(t *testing.T) {
	const stub, m = 0x7ffb2e196060, 0x7ffb2e212bb0
	sym := &Symbols{Methods: []Method{{m, 0x40, "Sample.FlatPricer.Price"}}}
	mem := fakeMem{}
	// mov rax, type; cmp [rcx], rax; jne; mov rax, method; jmp rax
	b := []byte{0x48, 0xB8, 0xd0, 0xcf, 0x1c, 0x2e, 0xfb, 0x7f, 0, 0, 0x48, 0x39, 0x01, 0x0F, 0x85, 0xd2, 0x20, 0, 0, 0x48, 0xB8}
	b = binary.LittleEndian.AppendUint64(b, m)
	mem.put(stub, append(b, 0xFF, 0xE0)...)
	for _, off := range []uint64{0, 10, 13} {
		if to, ok := Dispatch64(sym, mem, stub+off); !ok || to != m {
			t.Errorf("+%d: %x %v", off, to, ok)
		}
	}
	if _, ok := Dispatch64(sym, mem, stub+3); ok {
		t.Error("an address that is no instruction of the stub")
	}
}
