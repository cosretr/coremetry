package svctrace

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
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
	Before Value  `json:"before"`
	After  Value  `json:"after"`
	Option string `json:"option"` // ours in JAVA_TOOL_OPTIONS
	Vars   []Var  `json:"vars,omitempty"`
	// Own — the service had a JAVA_TOOL_OPTIONS before. Else Base is what was
	// taken along from the variables of the whole server, which the entry hides.
	Own  bool   `json:"own,omitempty"`
	Base string `json:"base,omitempty"`
}

const varJava = "JAVA_TOOL_OPTIONS"

// add puts option at the end of JAVA_TOOL_OPTIONS and vars behind the other
// entries. Everything that is there stays, in its place. machine is the
// server's own JAVA_TOOL_OPTIONS.
func add(before Value, option, machine string, vars []Var) (Change, error) {
	c := Change{Before: before, Option: option, Vars: vars}
	es, err := before.entries()
	if err != nil {
		return c, err
	}
	es = slices.Clone(es)
	at := -1
	for i, e := range es {
		if n, _ := split(e); strings.EqualFold(n, varJava) {
			if at >= 0 {
				return c, fmt.Errorf("serviste %s iki kez tanımlı", varJava)
			}
			at = i
		}
	}
	if c.Own = at >= 0; c.Own {
		n, v := split(es[at])
		es[at] = n + "=" + join(v, option)
	} else {
		c.Base = machine
		es = append(es, varJava+"="+join(machine, option))
	}
	for _, v := range vars {
		es = append(es, v.Name+"="+v.Value)
	}
	c.After = encode(es)
	return c, nil
}

func join(was, option string) string {
	if was == "" {
		return option
	}
	return was + " " + option
}

// remove takes c out of now: byte for byte what was there before, or, when
// somebody else has changed the value since, their version without our part.
func remove(now Value, c Change) (Value, error) {
	if now.equal(c.After) {
		return c.Before, nil
	}
	es, err := now.entries()
	if err != nil {
		return now, err
	}
	var out []string
	for _, e := range es {
		n, v := split(e)
		if strings.EqualFold(n, varJava) && c.Option != "" {
			rest, ok := without(v, c.Option)
			if ok && !c.Own && (rest == "" || rest == c.Base) {
				continue // the entry itself was ours
			}
			if ok {
				e = n + "=" + rest
			}
		}
		if slices.Contains(c.Vars, Var{n, v}) {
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

// alike — do both say the same with our option in them? The order of the
// entries, and what stands around the option, does not matter to anybody.
func alike(a, b Value, option string) bool {
	norm := func(v Value) []string {
		es, err := v.entries()
		if err != nil || !holds(v, option) {
			return nil
		}
		out := slices.Clone(es)
		for i, e := range out {
			if n, val := split(e); strings.EqualFold(n, varJava) {
				rest, _ := without(val, option)
				out[i] = varJava + "=" + rest
			}
		}
		slices.Sort(out)
		return out
	}
	x := norm(a)
	return x != nil && slices.Equal(x, norm(b))
}

// without cuts option and the space in front of it.
func without(value, option string) (string, bool) {
	i := strings.Index(value, option)
	if i < 0 {
		return value, false
	}
	from, to := i, i+len(option)
	switch {
	case from > 0 && value[from-1] == ' ':
		from--
	case from == 0 && to < len(value) && value[to] == ' ':
		to++
	}
	return value[:from] + value[to:], true
}

// javaOption — quoted: the JVM splits JAVA_TOOL_OPTIONS at blanks.
func javaOption(jar string) string { return `"-javaagent:` + jar + `"` }

// ourOption finds an option of ours, of whatever version, below root; "" = none.
func ourOption(value, root string) string {
	const head = `"-javaagent:`
	for i := 0; ; {
		n := strings.Index(value[i:], head)
		if n < 0 {
			return ""
		}
		i += n
		end := strings.IndexByte(value[i+1:], '"')
		if end < 0 {
			return ""
		}
		opt := value[i : i+end+2]
		if path := opt[len(head):]; len(path) > len(root) && strings.EqualFold(path[:len(root)], root) && path[len(root)] == '\\' {
			return opt
		}
		i += len(opt)
	}
}

// closed — does every quote have its partner? A JVM does not start with one
// that has none.
func closed(options string) bool {
	quote := byte(0)
	for i := range len(options) {
		switch c := options[i]; {
		case quote == 0 && (c == '"' || c == '\''):
			quote = c
		case c == quote:
			quote = 0
		}
	}
	return quote == 0
}
