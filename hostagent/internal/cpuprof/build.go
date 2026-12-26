package cpuprof

import (
	"fmt"
	"sort"
	"strings"
)

// Process is what one window saw of one process of a pool.
type Process struct {
	PID    uint32
	Sym    Symbols
	Stacks Stacks
	// Mem reads its memory; nil when the process is gone.
	Mem    Memory
	Bits32 bool
	// Exited — it ended inside the window (a recycle).
	Exited bool
	// Generated — is the address in memory the process made executable at
	// run time: a stub of the CLR, or a method? May be nil.
	Generated func(a uint64) bool
}

// Profile is the processes of one pool as one profile.
type Profile struct {
	Stacks   Folded
	Samples  int
	Frames   int // addresses of all samples
	Unknown  int // frames nothing is known about
	Distinct int // different stacks of addresses
	// Cut — samples whose stack does not reach the start of its thread;
	// CutNamed of them end in an interface call that could be named.
	Cut, CutNamed int
	// Repair — what the repair of 32-bit stacks did; nil when there was none.
	Repair *RepairStats
	// Notes are what the reader of the profile must know, in Turkish.
	Notes []string
}

// Build names, repairs and folds the samples. partial: the list of methods
// was over its limit, so generated code without a name may be a method.
func Build(procs []*Process, partial bool) Profile {
	out := Profile{Stacks: Folded{}}
	places := map[string]int{}
	repaired, any32, exited := false, false, false
	for _, p := range procs {
		p.Sym.Sort()
		var rep *Repairer
		if p.Bits32 && p.Mem != nil && !p.Exited {
			rep = NewRepairer(&p.Sym, p.Mem)
		}
		any32, exited = any32 || p.Bits32, exited || p.Exited
		p.Sym.Other = p.other(rep, partial)
		groups := p.Stacks.Groups()
		if rep != nil {
			for _, g := range groups {
				rep.Learn(g.Stack)
			}
		}
		for _, g := range groups {
			st := g.Stack
			out.Samples += g.N
			out.Frames += len(st) * g.N
			pre := ""
			if !p.whole(st) {
				pre = CutName + ";"
				out.Cut += g.N
				if len(st) > 0 && strings.HasPrefix(p.Sym.Name(st[0]), interfaceCall) {
					out.CutNamed += g.N
				}
			}
			if rep != nil {
				st = rep.Fix(st, g.N)
			}
			unknown := 0
			out.Stacks[pre+Fold(&p.Sym, st, &unknown)] += int64(g.N)
			out.Unknown += unknown * g.N
		}
		out.Distinct += len(groups)
		if rep != nil {
			repaired = true
			if out.Repair == nil {
				out.Repair = &RepairStats{}
			}
			out.Repair.add(rep.Stats())
			for k, v := range rep.Places() {
				places[k] += v
			}
		}
	}
	if len(procs) > 1 {
		out.Notes = append(out.Notes, fmt.Sprintf("havuzun %d süreci tek profilde birleşti", len(procs)))
	}
	if out.Cut > 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("%d örnekte (%%%.1f) yığın iş parçacığının başına kadar okunamadı; bunlar %s altında",
			out.Cut, 100*float64(out.Cut)/float64(max(out.Samples, 1)), CutName))
	}
	if exited {
		out.Notes = append(out.Notes, "süreç pencere içinde bitti (havuz yeniden başladı): profil yalnız biten sürecin örneklerini taşır, modül adları pencere başındaki listeden")
	}
	if partial {
		out.Notes = append(out.Notes, "metot listesi sınırı aştı: bazı metotlar "+UnnamedName+" olarak görünür")
	}
	switch {
	case repaired:
		r := out.Repair
		out.Notes = append(out.Notes, fmt.Sprintf("32 bit: %d örnekte eksik çağıran yerine kondu (%d'inde aynı çağrının öteki örneklerinden çıkarıldı); %d örnekte (%%%.1f) en az bir çağıran okunamadı, yeri %s olarak görünür",
			r.SamplesInserted, r.SamplesInferred, r.SamplesMarked, 100*float64(r.SamplesMarked)/float64(max(r.Samples, 1)), NoCallerName))
		if top := topOf(places, 3); len(top) > 0 {
			out.Notes = append(out.Notes, "32 bit: çağıranı okunamayan yerler (metot ← yığının verdiği çağıran, kaç örnek): "+strings.Join(top, "; ")+
				". Çerçeve kurmayan bir metodu çağıranın yığında izi kalmaz: o noktada bir ya da art arda birkaç çağıran eksiktir, altındaki çağıranlar doğrudur")
		}
	case any32:
		out.Notes = append(out.Notes, "32 bit: çağıranlar onarılamadı (süreç bitmişti), bazı örneklerde bir çağıran eksik olabilir")
	}
	return out
}

const interfaceCall = "[arayüz çağrısı"

// whole — a stack is whole when it goes down to where Windows starts a thread.
func (p *Process) whole(st []uint64) bool {
	if len(st) == 0 {
		return false
	}
	m := p.Sym.ModuleOf(st[len(st)-1])
	return m != nil && m.Name == "ntdll.dll"
}

// other names code that is neither a method nor in a module.
func (p *Process) other(rep *Repairer, partial bool) func(uint64) string {
	named := map[uint64]string{}
	return func(a uint64) string {
		if n, ok := named[a]; ok {
			return n
		}
		n := UnknownName
		if p.Generated != nil && p.Generated(a) {
			// Code the CLR made at run time that is no method: a stub. The
			// stub of an interface call says which method it goes to.
			n = StubName
			if partial {
				n = UnnamedName // may be a method whose name was over the limit
			}
			var to uint64
			var found bool
			switch {
			case p.Mem == nil:
			case !p.Bits32:
				to, found = Dispatch64(&p.Sym, p.Mem, a)
			case rep != nil:
				for _, off := range []uint64{0, 6, 12} {
					if to, found = rep.Dispatch32(a - off); found {
						break
					}
				}
			}
			if found {
				n = interfaceCall + ": " + p.Sym.Name(to) + "]"
			}
		}
		named[a] = n
		return n
	}
}

// add sums the counters of another process of the pool.
func (r *RepairStats) add(s RepairStats) {
	r.Pairs += s.Pairs
	r.CallOK += s.CallOK
	r.FrameOK += s.FrameOK
	r.Native += s.Native
	r.Assumed += s.Assumed
	r.Inserted += s.Inserted
	r.InsertedNative += s.InsertedNative
	r.Inferred += s.Inferred
	r.Marked += s.Marked
	r.MarkNoneSeen += s.MarkNoneSeen
	r.MarkNoneFits += s.MarkNoneFits
	r.MarkManyFit += s.MarkManyFit
	r.MarkedMidWalk += s.MarkedMidWalk
	r.Samples += s.Samples
	r.SamplesInserted += s.SamplesInserted
	r.SamplesInferred += s.SamplesInferred
	r.SamplesMarked += s.SamplesMarked
}

// topOf gives the n largest entries of m as "name (count)".
func topOf(m map[string]int, n int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]] != m[keys[j]] {
			return m[keys[i]] > m[keys[j]]
		}
		return keys[i] < keys[j]
	})
	if len(keys) > n {
		keys = keys[:n]
	}
	for i, k := range keys {
		keys[i] = fmt.Sprintf("%s (%d)", k, m[k])
	}
	return keys
}
