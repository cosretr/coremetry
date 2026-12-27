// Package netasm reads the identity of a .NET assembly from its file: name,
// version and public key token, as in "System.Memory, Version=4.0.5.0,
// PublicKeyToken=cc7b13ffcd2ddd51". Only the file is read, nothing is loaded
// or run, and it works on every operating system. The files belong to
// applications, so nothing in them is trusted.
package netasm

import (
	"crypto/sha1" //nolint:gosec // the definition of a public key token
	"debug/pe"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Version of an assembly: major, minor, build, revision.
type Version [4]uint16

func (v Version) String() string { return fmt.Sprintf("%d.%d.%d.%d", v[0], v[1], v[2], v[3]) }

// Compare orders versions as .NET does.
func (v Version) Compare(o Version) int { return slices.Compare(v[:], o[:]) }

// ParseVersion reads "4.0" to "4.0.0.0"; what is missing is 0.
func ParseVersion(s string) (Version, error) {
	var v Version
	parts := strings.Split(strings.TrimSpace(s), ".")
	if len(parts) > len(v) {
		return v, fmt.Errorf("bad version %q", s)
	}
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 10, 16)
		if err != nil {
			return Version{}, fmt.Errorf("bad version %q", s)
		}
		v[i] = uint16(n)
	}
	return v, nil
}

// Name is the identity of an assembly.
type Name struct {
	Name    string
	Version Version
	Token   string // hex, "" = no strong name
}

// OpenTelemetryCore — is n one of the core libraries of OpenTelemetry .NET?
// Every 1.x release of them says Version=1.0.0.0, so .NET takes any of them
// for any other, although a newer one has more in it and needs newer libraries.
func OpenTelemetryCore(n Name) bool {
	return strings.HasPrefix(n.Name, "OpenTelemetry") && n.Token == "7bd6737fe5b67e3c" && n.Version == Version{1}
}

// ErrNotNet — the file is no .NET assembly.
var ErrNotNet = errors.New("not a .NET assembly")

// maxMeta — the metadata of the largest assembly of .NET Framework has 8 MB.
const maxMeta = 128 << 20

// Read returns the identity of the assembly in r.
func Read(r io.ReaderAt) (Name, error) {
	f, err := pe.NewFile(r)
	if err != nil {
		return Name{}, fmt.Errorf("%w: %w", ErrNotNet, err)
	}
	const cliHeader = 14 // IMAGE_DIRECTORY_ENTRY_COM_DESCRIPTOR
	var dir pe.DataDirectory
	switch h := f.OptionalHeader.(type) {
	case *pe.OptionalHeader32:
		dir = h.DataDirectory[cliHeader]
	case *pe.OptionalHeader64:
		dir = h.DataDirectory[cliHeader]
	}
	if dir.VirtualAddress == 0 {
		return Name{}, ErrNotNet
	}
	cli, err := at(f, dir.VirtualAddress, 16)
	if err != nil {
		return Name{}, err
	}
	meta, err := at(f, binary.LittleEndian.Uint32(cli[8:]), binary.LittleEndian.Uint32(cli[12:]))
	if err != nil {
		return Name{}, err
	}
	return identity(meta)
}

// at reads size bytes at a virtual address.
func at(f *pe.File, rva, size uint32) ([]byte, error) {
	for _, s := range f.Sections {
		if rva < s.VirtualAddress || uint64(rva)+uint64(size) > uint64(s.VirtualAddress)+uint64(s.Size) {
			continue
		}
		if size > maxMeta {
			break
		}
		b := make([]byte, size)
		_, err := s.ReadAt(b, int64(rva-s.VirtualAddress))
		if errors.Is(err, io.EOF) {
			err = io.ErrUnexpectedEOF
		}
		return b, err
	}
	return nil, errors.New("broken .NET header")
}

// errBroken — the metadata does not hold together.
var errBroken = errors.New("broken .NET metadata")

// identity reads the only row of the Assembly table (ECMA-335 II.22.2, II.24).
func identity(meta []byte) (n Name, err error) {
	defer func() { // every offset comes from the file
		if recover() != nil {
			n, err = Name{}, errBroken
		}
	}()
	le := binary.LittleEndian
	if le.Uint32(meta) != 0x424A5342 { // "BSJB"
		return n, errBroken
	}
	p := meta[16+le.Uint32(meta[12:]):] // behind the version text
	streams := map[string][]byte{}
	count := le.Uint16(p[2:])
	for p = p[4:]; count > 0; count-- {
		off, size := le.Uint32(p), le.Uint32(p[4:])
		name := cstring(p[8:])
		streams[name] = meta[off:][:size]
		p = p[8+(len(name)/4+1)*4:]
	}
	t := streams["#~"]
	if t == nil {
		t = streams["#-"]
	}
	wide, valid := t[6], le.Uint64(t[8:])
	t = t[24:]
	var rows [64]uint32
	for i := range rows {
		if valid&(1<<i) != 0 {
			rows[i] = le.Uint32(t)
			t = t[4:]
		}
	}
	if wide&0x40 != 0 { // four more bytes that ECMA-335 does not name
		t = t[4:]
	}
	if rows[assembly] == 0 {
		return n, ErrNotNet // a module of an assembly
	}
	z := sizes{wide: wide, rows: rows}
	skip := uint64(0)
	for i, cols := range tables {
		skip += uint64(rows[i]) * uint64(z.row(cols))
	}
	t = t[skip:]
	for i := range n.Version {
		n.Version[i] = le.Uint16(t[4+2*i:])
	}
	t = t[16:]
	index := func(heap byte) uint32 {
		w := z.heap(heap)
		v := uint32(le.Uint16(t))
		if w == 4 {
			v = le.Uint32(t)
		}
		t = t[w:]
		return v
	}
	key, name := index(blobs), index(names)
	if n.Name = cstring(streams["#Strings"][name:]); n.Name == "" || !utf8.ValidString(n.Name) {
		return Name{}, errBroken
	}
	if k := blob(streams["#Blob"][key:]); len(k) > 0 {
		sum := sha1.Sum(k) //nolint:gosec // see the import
		token := sum[12:]
		slices.Reverse(token)
		n.Token = hex.EncodeToString(token)
	}
	return n, nil
}

func cstring(b []byte) string {
	i := slices.Index(b, 0)
	return string(b[:i]) // -1 panics: no end
}

func blob(b []byte) []byte {
	switch {
	case b[0]&0x80 == 0:
		return b[1:][:b[0]]
	case b[0]&0xC0 == 0x80:
		return b[2:][:int(b[0]&0x3F)<<8|int(b[1])]
	}
	return b[4:][:binary.BigEndian.Uint32(b)&0x1FFFFFFF]
}

// Heaps, by their bit in HeapSizes.
const (
	names = 1
	guids = 2
	blobs = 4
)

const assembly = 0x20

// col is one column: n fixed bytes, an index into a heap, or one into the
// largest of some tables, of which tag bits say the table.
type col struct {
	n, heap byte
	tag     uint
	to      []byte
}

type sizes struct {
	wide byte
	rows [64]uint32
}

func (z sizes) heap(h byte) int {
	if z.wide&h != 0 {
		return 4
	}
	return 2
}

func (z sizes) row(cols []col) int {
	sum := 0
	for _, c := range cols {
		switch {
		case c.heap != 0:
			sum += z.heap(c.heap)
		case c.to != nil:
			w := 2
			for _, t := range c.to {
				if uint64(z.rows[t]) >= 1<<(16-c.tag) {
					w = 4
				}
			}
			sum += w
		default:
			sum += int(c.n)
		}
	}
	return sum
}

func table(t byte) col { return col{to: []byte{t}} }

// The columns of the tables that stand before Assembly (II.22).
var tables = func() [assembly][]col {
	var (
		b2, b4  = col{n: 2}, col{n: 4}
		s, g, b = col{heap: names}, col{heap: guids}, col{heap: blobs}

		typeDefOrRef   = col{tag: 2, to: []byte{0x02, 0x01, 0x1B}}
		hasConstant    = col{tag: 2, to: []byte{0x04, 0x08, 0x17}}
		hasCustom      = col{tag: 5, to: []byte{0x06, 0x04, 0x01, 0x02, 0x08, 0x09, 0x0A, 0x00, 0x0E, 0x17, 0x14, 0x11, 0x1A, 0x1B, 0x20, 0x23, 0x26, 0x27, 0x28, 0x2A, 0x2C, 0x2B}}
		hasMarshal     = col{tag: 1, to: []byte{0x04, 0x08}}
		hasSecurity    = col{tag: 2, to: []byte{0x02, 0x06, 0x20}}
		memberParent   = col{tag: 3, to: []byte{0x02, 0x01, 0x1A, 0x06, 0x1B}}
		hasSemantics   = col{tag: 1, to: []byte{0x14, 0x17}}
		methodDefOrRef = col{tag: 1, to: []byte{0x06, 0x0A}}
		forwarded      = col{tag: 1, to: []byte{0x04, 0x06}}
		customType     = col{tag: 3, to: []byte{0x06, 0x0A}}
		scope          = col{tag: 2, to: []byte{0x00, 0x1A, 0x23, 0x01}}
	)
	return [assembly][]col{
		0x00: {b2, s, g, g, g},
		0x01: {scope, s, s},
		0x02: {b4, s, s, typeDefOrRef, table(0x04), table(0x06)},
		0x03: {table(0x04)},
		0x04: {b2, s, b},
		0x05: {table(0x06)},
		0x06: {b4, b2, b2, s, b, table(0x08)},
		0x07: {table(0x08)},
		0x08: {b2, b2, s},
		0x09: {table(0x02), typeDefOrRef},
		0x0A: {memberParent, s, b},
		0x0B: {b2, hasConstant, b},
		0x0C: {hasCustom, customType, b},
		0x0D: {hasMarshal, b},
		0x0E: {b2, hasSecurity, b},
		0x0F: {b2, b4, table(0x02)},
		0x10: {b4, table(0x04)},
		0x11: {b},
		0x12: {table(0x02), table(0x14)},
		0x13: {table(0x14)},
		0x14: {b2, s, typeDefOrRef},
		0x15: {table(0x02), table(0x17)},
		0x16: {table(0x17)},
		0x17: {b2, s, b},
		0x18: {b2, table(0x06), hasSemantics},
		0x19: {table(0x02), methodDefOrRef, methodDefOrRef},
		0x1A: {s},
		0x1B: {b},
		0x1C: {b2, forwarded, s, table(0x1A)},
		0x1D: {b4, table(0x04)},
		0x1E: {b4, b4},
		0x1F: {b4},
	}
}()
