package svctrace

import (
	"bytes"
	"encoding/binary"
	"errors"
	"slices"
	"strings"
	"unicode/utf16"
)

// Value is the registry value "Environment" of a service as it is there, byte
// for byte. The zero Value: the service has none.
type Value struct {
	Exists bool   `json:"exists"`
	Type   uint32 `json:"type,omitempty"`
	Data   []byte `json:"data,omitempty"`
}

// regMultiSZ is the type Windows wants: texts, each ended by a NUL.
const regMultiSZ = 7

func (v Value) equal(o Value) bool {
	return v.Exists == o.Exists && v.Type == o.Type && bytes.Equal(v.Data, o.Data)
}

// errForm — a value this program could not write back the same.
var errForm = errors.New("servisin Environment değeri beklenen biçimde (REG_MULTI_SZ) değil")

// entries — the texts, NAME=value. Anything that would not come out the same
// when written again is an error.
func (v Value) entries() ([]string, error) {
	if !v.Exists {
		return nil, nil
	}
	if v.Type != regMultiSZ || len(v.Data)%2 != 0 {
		return nil, errForm
	}
	u := make([]uint16, len(v.Data)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(v.Data[2*i:])
	}
	for len(u) > 0 && u[len(u)-1] == 0 {
		u = u[:len(u)-1]
	}
	if len(u) == 0 {
		return nil, nil
	}
	var out []string
	for len(u) > 0 {
		n := slices.Index(u, 0)
		if n < 0 {
			n = len(u)
		}
		if n == 0 {
			return nil, errForm // Windows stops here, whatever comes next
		}
		s := string(utf16.Decode(u[:n]))
		if !slices.Equal(utf16.Encode([]rune(s)), u[:n]) {
			return nil, errForm
		}
		out = append(out, s)
		u = u[min(n+1, len(u)):]
	}
	return out, nil
}

func encode(entries []string) Value {
	var b []byte
	for _, e := range entries {
		for _, c := range utf16.Encode([]rune(e)) {
			b = binary.LittleEndian.AppendUint16(b, c)
		}
		b = append(b, 0, 0)
	}
	return Value{Exists: true, Type: regMultiSZ, Data: append(b, 0, 0)}
}

// split — "=C:=C:\x" is a name too, so the first character does not count.
func split(entry string) (name, value string) {
	if len(entry) > 1 {
		if i := strings.IndexByte(entry[1:], '='); i >= 0 {
			return entry[:i+1], entry[i+2:]
		}
	}
	return entry, ""
}

// find — the last entry of that name; case does not matter to Windows.
func find(entries []string, name string) (value string, ok bool) {
	for _, e := range entries {
		if n, v := split(e); strings.EqualFold(n, name) {
			value, ok = v, true
		}
	}
	return value, ok
}

// Var is one variable the agent adds.
type Var struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Change is what the agent wrote into one service, and how to take it back.
type Change struct {
	// Kind says whose rules it follows; a record without one is Java's.
	Kind   Kind  `json:"kind,omitempty"`
	Before Value `json:"before"`
	After  Value `json:"after"`
	// Option is ours in a variable that may hold theirs too, which only Java
	// has: JAVA_TOOL_OPTIONS.
	Option string `json:"option"`
	Vars   []Var  `json:"vars,omitempty"`
	// Own — the service had that variable before. Else Base is what was taken
	// along from the variables of the whole server, which the entry hides.
	Own  bool   `json:"own,omitempty"`
	Base string `json:"base,omitempty"`
}

func (c Change) value(name string) string {
	for _, v := range c.Vars {
		if v.Name == name {
			return v.Value
		}
	}
	return ""
}

// nothing — c takes everything back, see record.Next.
func (c Change) nothing() bool { return c.Option == "" && len(c.Vars) == 0 }

// errKind — an agent that knows more than this one wrote it.
var errKind = errors.New("izleme ayarını daha yeni bir ajan yazmış; bu sürüm onu tanımıyor")

// remove takes c out of now: byte for byte what was there before, or, when
// somebody else has changed the value since, their version without our part.
func remove(now Value, c Change) (Value, error) {
	if now.equal(c.After) {
		return c.Before, nil
	}
	l := languageOf(c.Kind)
	if l == nil {
		return now, errKind
	}
	es, err := now.entries()
	if err != nil {
		return now, err
	}
	var out []string
	mine := l.removable(es, c)
	for _, e := range es {
		n, v := split(e)
		if slices.Contains(mine, Var{n, v}) {
			continue
		}
		e, ok := l.strip(e, c)
		if !ok {
			continue
		}
		out = append(out, e)
	}
	if was, err := c.Before.entries(); err == nil && slices.Equal(was, out) {
		return c.Before, nil
	}
	if len(out) == 0 && !c.Before.Exists {
		return Value{}, nil
	}
	return encode(out), nil
}

// alike — do both say the same with our part in them? The order of the
// entries, and what stands around an option of ours, does not matter to
// anybody.
func alike(l language, a, b Value, c Change) bool {
	norm := func(v Value) []string {
		es, err := v.entries()
		if err != nil || !l.holds(es, c) {
			return nil
		}
		out := make([]string, len(es))
		for i, e := range es {
			out[i] = l.mask(e, c)
		}
		slices.Sort(out)
		return out
	}
	x := norm(a)
	return x != nil && slices.Equal(x, norm(b))
}
