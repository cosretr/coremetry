// Package asmtest makes the smallest file that netasm.Read takes for a .NET
// assembly. Only tests use it.
package asmtest

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
)

// Key is the public key of the OpenTelemetry project: the token of its
// assemblies is 7bd6737fe5b67e3c.
var Key, _ = hex.DecodeString("" +
	"002400000480000094000000060200000024000052534131000400000100010051c1562a090fb0c9f391012a32198b5e5d9a" +
	"60e9b80fa2d7b434c9e5ccb7259bd606e66f9660676afc6692b8cdc6793d190904551d2103b7b22fa636dcbb8208839785ba" +
	"402ea08fc00c8f1500ccef28bbf599aa64ffb1e1d5dc1bf3420a3777badfe697856e9d52070a50c3ea5821c80bef17ca3acf" +
	"fa28f89dd413f096f898")

// File is a 32-bit PE file with one section, whose metadata has the tables
// Module, TypeRef and Assembly.
func File(name string, version [4]uint16, key []byte) []byte {
	le := binary.LittleEndian
	strs := append([]byte{0}, name...)
	strs = pad(append(strs, 0))
	blobs := append([]byte{0}, 0x80|byte(len(key)>>8), byte(len(key)))
	blobs = pad(append(blobs, key...))

	var t bytes.Buffer
	put := func(vs ...any) {
		for _, v := range vs {
			_ = binary.Write(&t, le, v)
		}
	}
	put(uint32(0), byte(2), byte(0), byte(0), byte(1), uint64(1|1<<1|1<<0x20), uint64(0))
	put(uint32(1), uint32(2), uint32(1))                // rows
	put(uint16(0), uint16(1), [3]uint16{})              // Module
	put([3]uint16{}, [3]uint16{})                       // TypeRef, twice
	put(uint32(0x8004), version, uint32(1))             // Assembly
	put(uint16(min(len(key), 1)), uint16(1), uint16(0)) // key, name, culture
	tables := pad(t.Bytes())

	const ver = "v4.0.30319\x00\x00"
	var m bytes.Buffer
	t = bytes.Buffer{}
	head := 16 + len(ver) + 4 + (8 + 4) + (8 + 12) + (8 + 8)
	off := head
	put(uint32(0x424A5342), uint16(1), uint16(1), uint32(0), uint32(len(ver)), []byte(ver), uint16(0), uint16(3))
	for _, s := range []struct {
		name string
		b    []byte
	}{{"#~\x00\x00", tables}, {"#Strings\x00\x00\x00\x00", strs}, {"#Blob\x00\x00\x00", blobs}} {
		put(uint32(off), uint32(len(s.b)), []byte(s.name))
		off += len(s.b)
	}
	m.Write(t.Bytes())
	m.Write(tables)
	m.Write(strs)
	m.Write(blobs)

	const rva, raw, cli = 0x2000, 0x200, 72
	size := uint32(cli + m.Len())
	t = bytes.Buffer{}
	put([]byte("MZ"), make([]byte, 58), uint32(64))
	put([]byte("PE\x00\x00"), uint16(0x14C), uint16(1), uint32(0), uint32(0), uint32(0), uint16(224), uint16(0x2102))
	opt := make([]byte, 224)
	le.PutUint16(opt, 0x10B)
	le.PutUint32(opt[92:], 16)
	le.PutUint32(opt[96+14*8:], rva)
	le.PutUint32(opt[96+14*8+4:], cli)
	put(opt, []byte(".text\x00\x00\x00"), size, uint32(rva), size, uint32(raw), [3]uint32{}, uint32(0x60000020))
	put(make([]byte, raw-t.Len()))
	put(uint32(cli), uint16(2), uint16(5), uint32(rva+cli), uint32(m.Len()), make([]byte, cli-16), m.Bytes())
	return t.Bytes()
}

func pad(b []byte) []byte {
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}
