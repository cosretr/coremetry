package cpuprof

import (
	"encoding/binary"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

func TestSymbols(t *testing.T) {
	sym := &Symbols{
		Methods: []Method{{0x3000, 0x20, "Shop.Late"}, {0x1000, 0x10, "Shop.Cart.Add"}, {0x1010, 0x30, "Shop.Cart.Total"}},
		Modules: []Module{{Start: 0x70000000, End: 0x70100000, Name: "clr.dll"}, {Start: 0x7ff800000000, End: 0x7ff800200000, Name: "ntdll.dll"}},
	}
	sym.Sort()
	for _, c := range []struct {
		what string
		a    uint64
		want string
		at   bool // a method starts exactly here
	}{
		{"first byte of a method", 0x1000, "Shop.Cart.Add", true},
		{"last byte of a method", 0x100f, "Shop.Cart.Add", false},
		{"the next method starts where the first ends", 0x1010, "Shop.Cart.Total", true},
		{"inside the second", 0x103f, "Shop.Cart.Total", false},
		{"one past its end", 0x1040, UnknownName, false},
		{"between two methods", 0x2fff, UnknownName, false},
		{"the method that was listed first", 0x3001, "Shop.Late", false},
		{"below every method", 0xfff, UnknownName, false},
		{"a module", 0x70000001, "[clr.dll]", false},
		{"end of a module is outside", 0x70100000, UnknownName, false},
		{"64-bit module", 0x7ff8000fffff, "[ntdll.dll]", false},
		{"the kernel", KernelSpace + 0x10, KernelName, false},
		{"a caller that could not be read", noCaller, NoCallerName, false},
	} {
		if got := sym.Name(c.a); got != c.want {
			t.Errorf("%s: Name(%#x) = %q, want %q", c.what, c.a, got, c.want)
		}
		if got := sym.MethodAt(c.a) != nil; got != c.at {
			t.Errorf("%s: MethodAt(%#x) = %v", c.what, c.a, got)
		}
	}
	sym.Other = func(a uint64) string { return StubName }
	if got := sym.Name(0x9999); got != StubName {
		t.Errorf("Other is not asked: %q", got)
	}
	if got := sym.Name(0x1001); got != "Shop.Cart.Add" {
		t.Errorf("Other is asked for a method: %q", got)
	}
}

func TestFold(t *testing.T) {
	sym := &Symbols{
		Methods: []Method{{0x1000, 0x10, "A.B"}, {0x2000, 0x10, "A.C"}, {0x3000, 0x10, "Odd;Name"}},
		Modules: []Module{{Start: 0x5000, End: 0x6000, Name: "x.dll"}, {Start: 0x6000, End: 0x7000, Name: "y.dll"}},
	}
	sym.Sort()
	for _, c := range []struct {
		what    string
		stack   []uint64 // leaf first
		want    string   // root first
		unknown int
	}{
		{"nothing", nil, "", 0},
		{"leaf first becomes root first", []uint64{0x1001, 0x2001}, "A.C;A.B", 0},
		{"frames of one module in a row are one", []uint64{0x1001, 0x5001, 0x5002, 0x9000, KernelSpace + 1}, "[kernel];[unknown];[x.dll];A.B", 1},
		{"two modules stay two", []uint64{0x5001, 0x6001, 0x5002}, "[x.dll];[y.dll];[x.dll]", 0},
		{"the same method twice is recursion and stays", []uint64{0x1001, 0x1002}, "A.B;A.B", 0},
		{"unknown frames in a row are one frame but all counted", []uint64{0x9000, 0x9001, 0x1000}, "A.B;[unknown]", 2},
		{"the separator cannot be part of a name", []uint64{0x3001, 0x1001}, "A.B;Odd:Name", 0},
		{"a caller that could not be read", []uint64{0x1001, noCaller, 0x2001}, "A.C;" + NoCallerName + ";A.B", 0},
	} {
		unknown := 0
		if got := Fold(sym, c.stack, &unknown); got != c.want || unknown != c.unknown {
			t.Errorf("%s: %q with %d unknown, want %q with %d", c.what, got, unknown, c.want, c.unknown)
		}
	}
	if got := Fold(sym, []uint64{0x9000}, nil); got != UnknownName {
		t.Errorf("without a counter: %q", got)
	}
}

func TestFoldedTextAndTop(t *testing.T) {
	f := Folded{"root;A;B": 3, "root;A": 2, "root;C;B": 4, "root;D": 2}
	if got, want := string(f.Text()), "root;A 2\nroot;A;B 3\nroot;C;B 4\nroot;D 2\n"; got != want {
		t.Errorf("Text:\n%s", got)
	}
	if f.Samples() != 11 {
		t.Errorf("Samples = %d", f.Samples())
	}
	if got, want := f.Top(2), []Share{{"B", 7}, {"A", 2}}; !reflect.DeepEqual(got, want) {
		t.Errorf("Top(2) = %v, want %v", got, want)
	}
	if got := f.Top(10); len(got) != 3 || got[2].Name != "D" {
		t.Errorf("Top(10) = %v", got)
	}
}

func TestPprof(t *testing.T) {
	start := time.Unix(1700000000, 123)
	for _, c := range []struct {
		what     string
		in       Folded
		period   time.Duration
		comments []string
	}{
		{"nothing sampled", Folded{}, time.Millisecond, []string{"boş"}},
		{"one stack", Folded{"[ntdll.dll];Shop.Page;Shop.Cart.Total": 7}, time.Millisecond, nil},
		{"shared frames, Turkish notes, another period", Folded{
			"[ntdll.dll];Shop.Page;Shop.Cart.Total":                           9000,
			"[ntdll.dll];Shop.Page;Shop.Cart.Total;[clr.dll]":                 1,
			"[yığın kesik];Shop.Page;[çağıran okunamadı];Shop.Cart.Total":     12,
			"[ntdll.dll];Shop.Page;Shop.Page;[arayüz çağrısı: Shop.Tax.Rate]": 3,
		}, 2 * time.Millisecond, []string{"32 bit: 4 örnekte eksik çağıran yerine kondu", "havuzun 2 süreci tek profilde birleşti"}},
	} {
		b := c.in.Pprof(start, 10*time.Second, c.period, c.comments)
		got, err := Parse(b)
		if err != nil {
			t.Errorf("%s: %v", c.what, err)
			continue
		}
		if !reflect.DeepEqual(got.Stacks, c.in) {
			t.Errorf("%s: stacks %v, want %v", c.what, got.Stacks, c.in)
		}
		if want := time.Duration(c.in.Samples()) * c.period; got.CPU != want {
			t.Errorf("%s: CPU %s, want %s", c.what, got.CPU, want)
		}
		if !got.Start.Equal(start) || got.Duration != 10*time.Second || got.Period != c.period {
			t.Errorf("%s: start %s, duration %s, period %s", c.what, got.Start, got.Duration, got.Period)
		}
		if !reflect.DeepEqual(got.Comments, c.comments) {
			t.Errorf("%s: comments %q", c.what, got.Comments)
		}
		if got.Strings[0] != "" {
			t.Errorf("%s: the first text of a profile must be empty: %q", c.what, got.Strings[0])
		}
		if again := c.in.Pprof(start, 10*time.Second, c.period, c.comments); string(again) != string(b) {
			t.Errorf("%s: the same samples give other bytes", c.what)
		}
	}
	if _, err := Parse([]byte("not gzip")); err == nil {
		t.Error("Parse took what is no profile")
	}
}

func TestCheckWindow(t *testing.T) {
	for _, c := range []struct {
		d  time.Duration
		ok bool
	}{
		{DefaultWindow, true}, {time.Second, true}, {MaxWindow, true}, {30 * time.Second, true},
		{0, false}, {-time.Second, false}, {999 * time.Millisecond, false}, {MaxWindow + time.Millisecond, false}, {time.Hour, false},
	} {
		if err := CheckWindow(c.d); (err == nil) != c.ok {
			t.Errorf("CheckWindow(%s) = %v", c.d, err)
		}
	}
	if DefaultWindow != 10*time.Second || MaxWindow != time.Minute {
		t.Errorf("the window is 10 s, at most 60 s: %s, %s", DefaultWindow, MaxWindow)
	}
}

func TestBuffers(t *testing.T) {
	for _, c := range []struct {
		cpus        int
		least, most uint32
	}{
		{0, 16, 64}, {1, 16, 64}, {4, 16, 64}, {8, 16, 64}, {16, 32, 64}, {64, 128, 256}, {256, 512, 1024}, {1024, 1024, 1024},
	} {
		if a, b := Buffers(c.cpus); a != c.least || b != c.most {
			t.Errorf("Buffers(%d) = %d, %d, want %d, %d", c.cpus, a, b, c.least, c.most)
		}
	}
}

func TestStacksAreBounded(t *testing.T) {
	for _, c := range []struct {
		what   string
		lim    Limits
		events [][2]int // sample, frames
		kept   []bool
	}{
		{"under the limits", Limits{Samples: 3, Frames: 100}, [][2]int{{1, 10}, {2, 10}, {3, 10}}, []bool{true, true, true}},
		{"the second part of a sample is no new sample", Limits{Samples: 2, Frames: 100}, [][2]int{{1, 10}, {2, 10}, {1, 10}, {2, 10}}, []bool{true, true, true, true}},
		{"one sample too many", Limits{Samples: 2, Frames: 100}, [][2]int{{1, 10}, {2, 10}, {3, 10}, {1, 5}}, []bool{true, true, false, true}},
		{"too many addresses", Limits{Samples: 10, Frames: 25}, [][2]int{{1, 10}, {2, 10}, {3, 10}, {4, 5}}, []bool{true, true, false, true}},
	} {
		var a, b Stacks // two processes share one window
		n := NewCounter(c.lim)
		for i, e := range c.events {
			s := &a
			if e[0]%2 == 0 {
				s = &b
			}
			if got := s.Add(n, SampleKey{Time: uint64(e[0]), Thread: 7}, make([]uint64, e[1])); got != c.kept[i] {
				t.Errorf("%s: event %d kept %v", c.what, i, got)
			}
		}
		if n.Samples() != a.Len()+b.Len() || n.Samples() > c.lim.Samples {
			t.Errorf("%s: %d samples counted, %d and %d kept", c.what, n.Samples(), a.Len(), b.Len())
		}
	}
	d := DefaultLimits()
	if d.Samples <= 0 || d.Frames <= 0 || d.Methods != 250_000 || d.MethodBytes != 64<<20 {
		t.Errorf("default limits: %+v", d)
	}
}

func TestGroups(t *testing.T) {
	var s Stacks
	n := NewCounter(DefaultLimits())
	for i, st := range [][]uint64{{1, 2, 3}, {1, 2, 3}, {1, 2}, {1, 2, 3}, {3, 2, 1}, nil, nil} {
		s.Add(n, SampleKey{Time: uint64(i)}, st)
	}
	total, sizes := 0, map[string]int{}
	for _, g := range s.Groups() {
		total += g.N
		sizes[lenKey(g.Stack)] = g.N
	}
	if total != 7 || len(s.Groups()) != 4 || sizes["1,2,3"] != 3 || sizes["3,2,1"] != 1 || sizes["1,2"] != 1 || sizes[""] != 2 {
		t.Errorf("groups: %v", sizes)
	}
}

func lenKey(st []uint64) string {
	var p []string
	for _, a := range st {
		p = append(p, string(rune('0'+a)))
	}
	return strings.Join(p, ",")
}

func TestBudget(t *testing.T) {
	for _, c := range []struct {
		what    string
		lim     Limits
		sizes   []int
		kept    []bool
		dropped int
	}{
		{"under both limits", Limits{Methods: 3, MethodBytes: 1000}, []int{100, 100, 100}, []bool{true, true, true}, 0},
		{"too many names", Limits{Methods: 2, MethodBytes: 1000}, []int{100, 100, 100, 100}, []bool{true, true, false, false}, 2},
		{"too many bytes", Limits{Methods: 10, MethodBytes: 250}, []int{100, 100, 100, 10}, []bool{true, true, false, false}, 2},
	} {
		b := NewBudget(c.lim)
		for i, s := range c.sizes {
			if got := b.Take(s); got != c.kept[i] {
				t.Errorf("%s: event %d kept %v", c.what, i, got)
			}
		}
		if b.Dropped != c.dropped || b.Over() != (c.dropped > 0) || b.Events != len(c.sizes) {
			t.Errorf("%s: %+v", c.what, b)
		}
	}
}

// methodEvent is MethodLoadVerbose as the CLR writes it.
func methodEvent(start uint64, size uint32, ns, name string) []byte {
	b := make([]byte, 36)
	binary.LittleEndian.PutUint64(b[16:], start)
	binary.LittleEndian.PutUint32(b[24:], size)
	for _, s := range []string{ns, name, "void ()"} {
		for _, u := range utf16.Encode([]rune(s)) {
			b = binary.LittleEndian.AppendUint16(b, u)
		}
		b = append(b, 0, 0)
	}
	return append(b, 9, 0) // ClrInstanceID
}

func TestParseMethod(t *testing.T) {
	long := strings.Repeat("ş", 2000)
	for _, c := range []struct {
		what string
		d    []byte
		want Method
		ok   bool
	}{
		{"type and method", methodEvent(0x7ff812340000, 0x1f0, "Shop.Checkout", "Total"), Method{0x7ff812340000, 0x1f0, "Shop.Checkout.Total"}, true},
		{"Turkish letters", methodEvent(0x1000, 8, "Mağaza.Sipariş", "Öde"), Method{0x1000, 8, "Mağaza.Sipariş.Öde"}, true},
		{"a method without a type (dynamic)", methodEvent(0x2000, 16, "", "lambda_method"), Method{0x2000, 16, "lambda_method"}, true},
		{"no names at all", methodEvent(0x2000, 16, "", ""), Method{}, false},
		{"too short", make([]byte, 36), Method{}, false},
		{"empty", nil, Method{}, false},
		{"the text ends without its zero", methodEvent(0x3000, 4, "A", "B")[:36+2], Method{0x3000, 4, "A"}, true},
	} {
		got, ok := ParseMethod(c.d)
		if ok != c.ok || got != c.want {
			t.Errorf("%s: %+v %v, want %+v %v", c.what, got, ok, c.want, c.ok)
		}
	}
	got, ok := ParseMethod(methodEvent(1, 1, long, "M"))
	if !ok || len(got.Name) > maxName+len("…") || !strings.HasSuffix(got.Name, "…") || strings.ContainsRune(got.Name, '\uFFFD') {
		t.Errorf("a long name is cut at a letter: %d bytes, %v", len(got.Name), ok)
	}
}

func TestParseStack(t *testing.T) {
	ev := func(ts uint64, pid, tid uint32, frames ...uint64) []byte {
		b := binary.LittleEndian.AppendUint64(nil, ts)
		b = binary.LittleEndian.AppendUint32(b, pid)
		b = binary.LittleEndian.AppendUint32(b, tid)
		for _, f := range frames {
			b = binary.LittleEndian.AppendUint64(b, f)
		}
		return b
	}
	pid, k, frames, ok := ParseStack(ev(77, 4242, 9, 0x10, 0x20, 0x30), nil)
	if !ok || pid != 4242 || k != (SampleKey{77, 9}) || !reflect.DeepEqual(frames, []uint64{0x10, 0x20, 0x30}) {
		t.Errorf("%d %+v %x %v", pid, k, frames, ok)
	}
	// What is left of a cut event is no address.
	if _, _, frames, ok = ParseStack(append(ev(1, 2, 3, 0x10), 1, 2, 3), nil); !ok || len(frames) != 1 {
		t.Errorf("%x %v", frames, ok)
	}
	if _, _, frames, ok = ParseStack(ev(1, 2, 3), []uint64{5}); !ok || len(frames) != 1 {
		t.Errorf("an event without addresses: %x %v", frames, ok)
	}
	if _, _, _, ok = ParseStack(make([]byte, 15), nil); ok {
		t.Error("an event without its header")
	}
}

func TestBuild(t *testing.T) {
	const ntdll, clr = 0x7ff800000000, 0x7ff700000000
	proc := func(pid uint32, stacks ...[]uint64) *Process {
		p := &Process{PID: pid, Sym: Symbols{
			Methods: []Method{{0x2000, 0x100, "Shop.Cart.Total"}, {0x1000, 0x100, "Shop.Page.Render"}},
			Modules: []Module{{Start: ntdll, End: ntdll + 0x1000, Name: "ntdll.dll"}, {Start: clr, End: clr + 0x1000, Name: "clr.dll"}},
		}}
		n := NewCounter(DefaultLimits())
		for i, s := range stacks {
			p.Stacks.Add(n, SampleKey{Time: uint64(i), Thread: pid}, s)
		}
		return p
	}
	whole := []uint64{0x2010, 0x1010, clr + 1, ntdll + 1}
	cut := []uint64{0x2010, 0x1010}

	t.Run("one process, whole stacks", func(t *testing.T) {
		got := Build([]*Process{proc(1, whole, whole, whole)}, false)
		if want := (Folded{"[ntdll.dll];[clr.dll];Shop.Page.Render;Shop.Cart.Total": 3}); !reflect.DeepEqual(got.Stacks, want) {
			t.Errorf("%v", got.Stacks)
		}
		if got.Samples != 3 || got.Frames != 12 || got.Distinct != 1 || got.Cut != 0 || got.Repair != nil || len(got.Notes) != 0 {
			t.Errorf("%+v", got)
		}
	})
	t.Run("a stack that does not reach the start of its thread", func(t *testing.T) {
		got := Build([]*Process{proc(1, whole, cut, nil)}, false)
		if got.Stacks[CutName+";Shop.Page.Render;Shop.Cart.Total"] != 1 || got.Stacks[CutName+";"] != 1 || got.Cut != 2 {
			t.Errorf("%v cut %d", got.Stacks, got.Cut)
		}
		if len(got.Notes) != 1 || !strings.Contains(got.Notes[0], "2 örnekte (%66.7)") {
			t.Errorf("notes %q", got.Notes)
		}
	})
	t.Run("two processes of a web garden are one profile", func(t *testing.T) {
		got := Build([]*Process{proc(1, whole, whole), proc(2, whole)}, false)
		if got.Samples != 3 || got.Stacks.Samples() != 3 || len(got.Stacks) != 1 || got.Distinct != 2 {
			t.Errorf("%+v", got)
		}
		if len(got.Notes) != 1 || !strings.Contains(got.Notes[0], "2 süreci tek profilde") {
			t.Errorf("notes %q", got.Notes)
		}
	})
	t.Run("a process that ended in the window", func(t *testing.T) {
		p := proc(1, whole)
		p.Exited, p.Bits32 = true, true
		got := Build([]*Process{p}, false)
		if got.Repair != nil || len(got.Notes) != 2 || !strings.Contains(got.Notes[0], "pencere içinde bitti") || !strings.Contains(got.Notes[1], "onarılamadı") {
			t.Errorf("%+v", got)
		}
	})
	t.Run("generated code: a stub, or a method over the limit", func(t *testing.T) {
		for partial, want := range map[bool]string{false: StubName, true: UnnamedName} {
			p := proc(1, []uint64{0x9000, 0x1010, ntdll + 1}, []uint64{0x8000, 0x1010, ntdll + 1})
			p.Generated = func(a uint64) bool { return a == 0x9000 }
			got := Build([]*Process{p}, partial)
			if got.Stacks["[ntdll.dll];Shop.Page.Render;"+want] != 1 || got.Stacks["[ntdll.dll];Shop.Page.Render;"+UnknownName] != 1 || got.Unknown != 1 {
				t.Errorf("partial %v: %v, unknown %d", partial, got.Stacks, got.Unknown)
			}
			if has := len(got.Notes) == 1 && strings.Contains(got.Notes[0], "metot listesi sınırı aştı"); has != partial {
				t.Errorf("partial %v: notes %q", partial, got.Notes)
			}
		}
	})
	t.Run("32 bit is repaired and says so", func(t *testing.T) {
		sym, mem := testProcess()
		p := &Process{PID: 1, Sym: *sym, Mem: mem, Bits32: true}
		p.Sym.Modules = append(p.Sym.Modules, Module{Start: tCLR + 0x900000, End: tCLR + 0x901000, Name: "ntdll.dll"})
		const root = tCLR + 0x900010
		n := NewCounter(DefaultLimits())
		for i, s := range [][]uint64{
			{tSpin + 0x10, tTotals + 0x16, tDirect, tWebCall, root},
			{tMul + 4, tTotals + 0x16, tDirect, tWebCall, root}, // the helper hides Spin
			{tMul + 4, tTotals + 0x16, tDirect, tWebCall, root},
			{tSpin + 0x7f, tWebCall, root}, // at the ret: the caller cannot be read
		} {
			p.Stacks.Add(n, SampleKey{Time: uint64(i)}, s)
		}
		got := Build([]*Process{p}, false)
		const chain = "[ntdll.dll];[system.web.ni.dll];ASP.page;Sample.Totals;Sample.Spin"
		if got.Stacks[chain] != 1 || got.Stacks[chain+";[clr.dll]"] != 2 || got.Stacks["[ntdll.dll];[system.web.ni.dll];"+NoCallerName+";Sample.Spin"] != 1 {
			t.Errorf("%v", got.Stacks)
		}
		if got.Repair == nil || got.Repair.Samples != 4 || got.Repair.SamplesInserted != 2 || got.Repair.SamplesMarked != 1 || got.Distinct != 3 {
			t.Errorf("%+v distinct %d", got.Repair, got.Distinct)
		}
		if len(got.Notes) != 2 || !strings.Contains(got.Notes[0], "2 örnekte eksik çağıran yerine kondu") || !strings.Contains(got.Notes[0], "1 örnekte (%25.0)") ||
			!strings.Contains(got.Notes[1], "Sample.Spin ← [system.web.ni.dll] (1)") {
			t.Errorf("notes %q", got.Notes)
		}
	})
}
