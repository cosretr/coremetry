package cpuprof

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

// Pprof writes the stacks as a gzipped profile.proto, by hand: the two values
// of a sample are samples/count and cpu/nanoseconds (count times period).
// period is the time between two samples of one CPU; comments are what the
// reader must know about the profile.
func (f Folded) Pprof(start time.Time, dur, period time.Duration, comments []string) []byte {
	strs, strIdx := []string{""}, map[string]uint64{"": 0}
	str := func(v string) uint64 {
		if i, ok := strIdx[v]; ok {
			return i
		}
		strIdx[v] = uint64(len(strs))
		strs = append(strs, v)
		return strIdx[v]
	}
	vt := func(a, b string) []byte {
		m := protowire.AppendVarint(protowire.AppendTag(nil, 1, protowire.VarintType), str(a))
		return protowire.AppendVarint(protowire.AppendTag(m, 2, protowire.VarintType), str(b))
	}
	var out []byte
	msg := func(n protowire.Number, m []byte) {
		out = protowire.AppendBytes(protowire.AppendTag(out, n, protowire.BytesType), m)
	}
	num := func(n protowire.Number, v uint64) {
		out = protowire.AppendVarint(protowire.AppendTag(out, n, protowire.VarintType), v)
	}
	msg(1, vt("samples", "count"))
	msg(1, vt("cpu", "nanoseconds"))
	ids, order := map[string]uint64{}, []string{}
	for _, k := range f.keys() {
		var loc []byte
		names := strings.Split(k, ";")
		for i := len(names) - 1; i >= 0; i-- { // leaf first
			n := names[i]
			if ids[n] == 0 {
				order = append(order, n)
				ids[n] = uint64(len(order))
			}
			loc = protowire.AppendVarint(loc, ids[n])
		}
		n := uint64(f[k])
		m := protowire.AppendBytes(protowire.AppendTag(nil, 1, protowire.BytesType), loc)
		v := protowire.AppendVarint(protowire.AppendVarint(nil, n), n*uint64(period))
		msg(2, protowire.AppendBytes(protowire.AppendTag(m, 2, protowire.BytesType), v))
	}
	for i, n := range order {
		id := uint64(i + 1)
		line := protowire.AppendVarint(protowire.AppendTag(nil, 1, protowire.VarintType), id)
		loc := protowire.AppendVarint(protowire.AppendTag(nil, 1, protowire.VarintType), id)
		msg(4, protowire.AppendBytes(protowire.AppendTag(loc, 4, protowire.BytesType), line))
		fn := protowire.AppendVarint(protowire.AppendTag(nil, 1, protowire.VarintType), id)
		msg(5, protowire.AppendVarint(protowire.AppendTag(fn, 2, protowire.VarintType), str(n)))
	}
	num(9, uint64(start.UnixNano()))
	num(10, uint64(dur))
	msg(11, vt("cpu", "nanoseconds"))
	num(12, uint64(period))
	for _, c := range comments {
		num(13, str(c))
	}
	for _, v := range strs {
		msg(6, []byte(v))
	}
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	_, _ = w.Write(out)
	_ = w.Close()
	return gz.Bytes()
}

// Read is what Parse found in a profile.
type Read struct {
	Stacks   Folded
	CPU      time.Duration // sum of the second value of every sample
	Start    time.Time
	Duration time.Duration
	Period   time.Duration
	Comments []string
	Strings  []string // every text of the profile
}

// maxProfile — Parse reads no more than this, unpacked.
const maxProfile = 256 << 20

// Parse reads a profile as Pprof writes it: one line for a location, a
// function for each line. It is how the tests look into a profile; a reader
// of any pprof file it is not.
func Parse(gz []byte) (*Read, error) {
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(zr, maxProfile+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxProfile {
		return nil, errors.New("profile too large")
	}
	type sample struct {
		locs   []uint64
		values []uint64
	}
	var (
		samples  []sample
		locFn    = map[uint64]uint64{} // location → function
		fnName   = map[uint64]uint64{} // function → string
		comments []uint64
		r        = &Read{Stacks: Folded{}}
	)
	bad := errors.New("not a profile")
	for len(b) > 0 {
		n, typ, k := protowire.ConsumeTag(b)
		if k < 0 {
			return nil, bad
		}
		b = b[k:]
		switch typ {
		case protowire.VarintType:
			v, k := protowire.ConsumeVarint(b)
			if k < 0 {
				return nil, bad
			}
			b = b[k:]
			switch n {
			case 9:
				r.Start = time.Unix(0, int64(v))
			case 10:
				r.Duration = time.Duration(v)
			case 12:
				r.Period = time.Duration(v)
			case 13:
				comments = append(comments, v)
			}
		case protowire.BytesType:
			m, k := protowire.ConsumeBytes(b)
			if k < 0 {
				return nil, bad
			}
			b = b[k:]
			switch n {
			case 2:
				var s sample
				if s.locs, s.values, err = packedPair(m); err != nil {
					return nil, err
				}
				samples = append(samples, s)
			case 4:
				id, line, err := idAndBytes(m, 4)
				if err != nil {
					return nil, err
				}
				fn, _, err := idAndBytes(line, 0)
				if err != nil {
					return nil, err
				}
				locFn[id] = fn
			case 5:
				id, name, err := idAndVarint(m, 2)
				if err != nil {
					return nil, err
				}
				fnName[id] = name
			case 6:
				r.Strings = append(r.Strings, string(m))
			}
		default:
			return nil, bad
		}
	}
	str := func(i uint64) (string, error) {
		if i >= uint64(len(r.Strings)) {
			return "", fmt.Errorf("string %d of %d", i, len(r.Strings))
		}
		return r.Strings[i], nil
	}
	for _, s := range samples {
		names := make([]string, len(s.locs))
		for i, l := range s.locs { // leaf first in the file
			fn, ok := locFn[l]
			if !ok {
				return nil, fmt.Errorf("location %d is not in the profile", l)
			}
			if names[len(names)-1-i], err = str(fnName[fn]); err != nil {
				return nil, err
			}
		}
		if len(s.values) != 2 {
			return nil, fmt.Errorf("a sample with %d values", len(s.values))
		}
		r.Stacks[strings.Join(names, ";")] += int64(s.values[0])
		r.CPU += time.Duration(s.values[1])
	}
	for _, c := range comments {
		text, err := str(c)
		if err != nil {
			return nil, err
		}
		r.Comments = append(r.Comments, text)
	}
	return r, nil
}

// packedPair reads fields 1 and 2 of a message, both lists of numbers.
func packedPair(m []byte) (a, b []uint64, err error) {
	for len(m) > 0 {
		n, typ, k := protowire.ConsumeTag(m)
		if k < 0 || typ != protowire.BytesType {
			return nil, nil, errors.New("not a sample")
		}
		m = m[k:]
		list, k := protowire.ConsumeBytes(m)
		if k < 0 {
			return nil, nil, errors.New("not a sample")
		}
		m = m[k:]
		for len(list) > 0 {
			v, k := protowire.ConsumeVarint(list)
			if k < 0 {
				return nil, nil, errors.New("not a sample")
			}
			list = list[k:]
			if n == 1 {
				a = append(a, v)
			} else if n == 2 {
				b = append(b, v)
			}
		}
	}
	return a, b, nil
}

// idAndBytes reads field 1 (a number) and the field sub (bytes) of a message.
func idAndBytes(m []byte, sub protowire.Number) (id uint64, inner []byte, err error) {
	for len(m) > 0 {
		n, typ, k := protowire.ConsumeTag(m)
		if k < 0 {
			return 0, nil, errors.New("not a location")
		}
		m = m[k:]
		k = protowire.ConsumeFieldValue(n, typ, m)
		if k < 0 {
			return 0, nil, errors.New("not a location")
		}
		switch {
		case n == 1 && typ == protowire.VarintType:
			id, _ = protowire.ConsumeVarint(m)
		case n == sub && typ == protowire.BytesType:
			inner, _ = protowire.ConsumeBytes(m)
		}
		m = m[k:]
	}
	return id, inner, nil
}

// idAndVarint reads field 1 and the field sub of a message, both numbers.
func idAndVarint(m []byte, sub protowire.Number) (id, v uint64, err error) {
	for len(m) > 0 {
		n, typ, k := protowire.ConsumeTag(m)
		if k < 0 {
			return 0, 0, errors.New("not a function")
		}
		m = m[k:]
		k = protowire.ConsumeFieldValue(n, typ, m)
		if k < 0 {
			return 0, 0, errors.New("not a function")
		}
		if typ == protowire.VarintType {
			x, _ := protowire.ConsumeVarint(m)
			switch n {
			case 1:
				id = x
			case sub:
				v = x
			}
		}
		m = m[k:]
	}
	return id, v, nil
}
