package cpuprof

import (
	"bytes"
	"sort"
	"strconv"
	"strings"
)

// Folded — stacks as names, root first and joined by ";", with the number of
// samples that had them.
type Folded map[string]int64

// Fold names the frames of one stack (leaf first) and returns it root first.
// Neighbouring frames of the same module become one. unknown, when not nil,
// counts the frames nothing is known about.
func Fold(sym *Symbols, stack []uint64, unknown *int) string {
	names := make([]string, 0, len(stack))
	last := ""
	for i := len(stack) - 1; i >= 0; i-- {
		n := sym.Name(stack[i])
		if n == "" {
			n = UnknownName
		}
		if n == UnknownName && unknown != nil {
			*unknown++
		}
		if n == last && n[0] == '[' {
			continue
		}
		last = n
		if strings.Contains(n, ";") { // the separator of the folded form
			n = strings.ReplaceAll(n, ";", ":")
		}
		names = append(names, n)
	}
	return strings.Join(names, ";")
}

// Samples is the number of samples in all stacks.
func (f Folded) Samples() int64 {
	var n int64
	for _, v := range f {
		n += v
	}
	return n
}

// keys in a fixed order: the same samples give the same bytes.
func (f Folded) keys() []string {
	keys := make([]string, 0, len(f))
	for k := range f {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Text is the "folded" form flame graph tools read: one stack a line, then
// its count.
func (f Folded) Text() []byte {
	var b bytes.Buffer
	for _, k := range f.keys() {
		b.WriteString(k)
		b.WriteByte(' ')
		b.WriteString(strconv.FormatInt(f[k], 10))
		b.WriteByte('\n')
	}
	return b.Bytes()
}

// Top lists the n frames that are the leaf of most samples: where the CPU
// was. Ties go by name.
func (f Folded) Top(n int) []Share {
	self := map[string]int64{}
	for k, v := range f {
		self[k[strings.LastIndexByte(k, ';')+1:]] += v
	}
	out := make([]Share, 0, len(self))
	for k, v := range self {
		out = append(out, Share{Name: k, Samples: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Samples != out[j].Samples {
			return out[i].Samples > out[j].Samples
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// Share is one frame and the samples it has.
type Share struct {
	Name    string
	Samples int64
}
