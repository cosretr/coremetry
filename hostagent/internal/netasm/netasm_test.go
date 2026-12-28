package netasm_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/cilcenk/coremetry/hostagent/internal/netasm"
	"github.com/cilcenk/coremetry/hostagent/internal/netasm/asmtest"
)

func TestRead(t *testing.T) {
	for _, c := range []struct {
		name string
		v    netasm.Version
		key  []byte
		want string
		core bool
	}{
		{"OpenTelemetry", netasm.Version{1}, asmtest.Key, "7bd6737fe5b67e3c", true},
		{"OpenTelemetry.Instrumentation.Wcf", netasm.Version{1, 22, 0, 1705}, asmtest.Key, "7bd6737fe5b67e3c", false},
		{"OpenTelemetry", netasm.Version{1}, nil, "", false}, // built by somebody else
		{"Çağrı", netasm.Version{65535, 0, 7, 65535}, []byte{1, 2, 3}, "", false},
	} {
		b := asmtest.File(c.name, c.v, c.key)
		n, err := netasm.Read(bytes.NewReader(b))
		if err != nil || n.Name != c.name || n.Version != c.v || len(c.want) > 0 && n.Token != c.want || (n.Token == "") != (c.key == nil) {
			t.Fatalf("%+v %v, want %s %s %s", n, err, c.name, c.v, c.want)
		}
		if netasm.OpenTelemetryCore(n) != c.core {
			t.Errorf("%+v: core = %v", n, !c.core)
		}
		// Damaged files come from anywhere: an error, never a panic.
		for i := range b {
			if _, err := netasm.Read(bytes.NewReader(b[:i])); err == nil {
				t.Fatalf("cut at %d: no error", i)
			}
			for _, x := range []byte{0x00, 0x80, 0xFF} {
				d := bytes.Clone(b)
				d[i] = x
				_, _ = netasm.Read(bytes.NewReader(d))
			}
		}
	}
	for _, b := range [][]byte{nil, []byte("MZ"), bytes.Repeat([]byte{0xFF}, 4096)} {
		if _, err := netasm.Read(bytes.NewReader(b)); !errors.Is(err, netasm.ErrNotNet) {
			t.Errorf("%d bytes: %v", len(b), err)
		}
	}
}

func TestVersion(t *testing.T) {
	for s, want := range map[string]netasm.Version{"4": {4}, " 8.0.0.2 ": {8, 0, 0, 2}, "65535.65535.65535.65535": {65535, 65535, 65535, 65535}} {
		if v, err := netasm.ParseVersion(s); err != nil || v != want {
			t.Errorf("%q: %s %v", s, v, err)
		}
	}
	for _, s := range []string{"", "1.2.3.4.5", "1..2", "-1", "70000", "1.x"} {
		if v, err := netasm.ParseVersion(s); err == nil {
			t.Errorf("%q: %s", s, v)
		}
	}
	if (netasm.Version{8, 0, 0, 2}).Compare(netasm.Version{11, 0, 0, 1}) >= 0 {
		t.Error("8 is not below 11")
	}
}
