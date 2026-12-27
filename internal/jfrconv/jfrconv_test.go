package jfrconv

// Sözleşme: ajan JFR'ı → tip başına bir pprof; JVM argümanı pprof'a geçmez;
// bozuk ya da kötü niyetli girdi hata döner, süreç yaşar.
// Fikstür: sentetik uygulama, temiz kapsayıcı, Pyroscope Java agent 2.10.0.

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"mime/multipart"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/pprof/profile"
)

func TestMain(m *testing.M) {
	RunChildIfRequested()
	os.Exit(m.Run())
}

func fixtureJFR(t *testing.T) []byte {
	t.Helper()
	return fixturePart(t, "java-agent-2.10.0.multipart", "jfr")
}

func fixturePart(t *testing.T, file, part string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	bd := strings.TrimPrefix(string(b[:bytes.IndexByte(b, '\r')]), "--")
	mr := multipart.NewReader(bytes.NewReader(b), bd)
	p, err := mr.NextPart()
	for err == nil && p.FormName() != part {
		p, err = mr.NextPart()
	}
	if err != nil {
		t.Fatal(err)
	}
	z, err := gzip.NewReader(p)
	if err != nil {
		t.Fatal(err)
	}
	j, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func input(j []byte) Input {
	return Input{JFR: j, Start: time.Unix(1_800_000_000, 0), Duration: 5 * time.Second, SampleRate: 100}
}

func TestConvertSplitsTypesAndDropsJVMArgs(t *testing.T) {
	j := fixtureJFR(t)
	if !bytes.Contains(j, []byte("SENTINEL_JVM_ARG")) {
		t.Fatal("fikstür işareti taşımıyor; test bir şey kanıtlamaz")
	}
	out, err := Convert(context.Background(), input(j))
	if err != nil {
		t.Fatal(err)
	}
	units := map[string][2]string{
		"cpu": {"samples/count", "cpu/nanoseconds"}, "alloc": {"objects/count", "space/bytes"}, "lock": {"contentions/count", "delay/nanoseconds"},
	}
	hot := map[string]string{"cpu": "com/ornek/Hesap.agirDongu", "alloc": "com/ornek/Hesap.ayir", "lock": "com/ornek/Hesap.kilit"}
	if len(out) != len(units) {
		t.Fatalf("%d profil, 3 bekleniyordu", len(out))
	}
	for _, o := range out {
		p, err := profile.ParseData(o.Pprof)
		if err != nil {
			t.Fatalf("%s: %v", o.Type, err)
		}
		var got [2]string
		for i, st := range p.SampleType {
			got[i] = st.Type + "/" + st.Unit
		}
		if got != units[o.Type] {
			t.Errorf("%s birimleri %v, beklenen %v", o.Type, got, units[o.Type])
		}
		if !strings.Contains(p.String(), hot[o.Type]) {
			t.Errorf("%s: %s görünmüyor", o.Type, hot[o.Type])
		}
		var plain bytes.Buffer
		if err := p.WriteUncompressed(&plain); err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(plain.Bytes(), []byte("SENTINEL_JVM_ARG")) {
			t.Errorf("%s pprof'u JVM argümanı taşıyor", o.Type)
		}
		var first, second int64
		for _, s := range p.Sample {
			first += s.Value[0]
			second += s.Value[1]
		}
		if o.Samples == 0 || int64(o.Samples) != first {
			t.Errorf("%s: Samples=%d, ilk değerlerin toplamı %d", o.Type, o.Samples, first)
		}
		if o.Type == "cpu" && second != first*10_000_000 {
			t.Errorf("cpu ns=%d, 100 Hz'de %d örnek için %d olmalı", second, first, first*10_000_000)
		}
		if p.TimeNanos != 1_800_000_000e9 || p.DurationNanos != 5e9 {
			t.Errorf("%s zamanı %d / %d", o.Type, p.TimeNanos, p.DurationNanos)
		}
	}
}

// TLAB içi ve dışı ayırma ayrı profil gelir; ekranda tek "alloc" satırı olmalı.
func TestOutputsMergeSameType(t *testing.T) {
	mk := func(typ string, objects, size int64) *profile.Profile {
		fn := &profile.Function{ID: 1, Name: "a.b"}
		loc := &profile.Location{ID: 1, Line: []profile.Line{{Function: fn}}}
		return &profile.Profile{SampleType: units(typ+"_objects", "count", typ+"_bytes", "bytes"), PeriodType: &profile.ValueType{Type: "space", Unit: "bytes"},
			Sample: []*profile.Sample{{Location: []*profile.Location{loc}, Value: []int64{objects, size}}}, Location: []*profile.Location{loc}, Function: []*profile.Function{fn}}
	}
	out, err := outputs([]*profile.Profile{mk("alloc_in_new_tlab", 2, 100), mk("alloc_outside_tlab", 3, 50)}, input(nil))
	if err != nil || len(out) != 1 || out[0].Type != "alloc" || out[0].Samples != 5 {
		t.Fatalf("%v %+v", err, out)
	}
	p, err := profile.ParseData(out[0].Pprof)
	if err != nil || len(p.Sample) != 1 || p.Sample[0].Value[1] != 150 || p.DurationNanos != 5e9 {
		t.Fatalf("%v %v", err, p)
	}
}

func TestConvertRejectsBadInput(t *testing.T) {
	j := fixtureJFR(t)
	for name, b := range map[string][]byte{
		"boş": nil, "metin": bytes.Repeat([]byte("bu jfr degil "), 20), "kesik": j[:len(j)/2], "döngülü havuz": loopJFR(j),
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			out, err := Convert(ctx, input(b))
			if !errors.Is(err, ErrBadJFR) || out != nil {
				t.Fatalf("err=%v çıktı=%d, ErrBadJFR bekleniyordu", err, len(out))
			}
		})
	}
}

func TestConvertStopsHugeAllocation(t *testing.T) {
	if _, err := Convert(context.Background(), input(bombJFR(fixtureJFR(t)))); !errors.Is(err, ErrBadJFR) {
		t.Fatalf("err=%v", err)
	}
}

func varintEnd(b []byte, p int) int {
	for b[p]&0x80 != 0 {
		p++
	}
	return p + 1
}

// bombJFR — metadata dize sayısını 2^32-1 yapar: ayrıştırıcı o kadar yer ayırır.
func bombJFR(j []byte) []byte {
	p := int(binary.BigEndian.Uint64(j[24:]))
	for i := 0; i < 5; i++ {
		p = varintEnd(j, p)
	}
	x := binary.AppendUvarint(append([]byte(nil), j[:p]...), 1<<32-1)
	x = append(x, j[varintEnd(j, p):]...)
	binary.BigEndian.PutUint64(x[8:], uint64(len(x)))
	return x
}

// loopJFR — sabit havuzu zincirinin iki halkası birbirini gösterir: ayrıştırıcı hiç bitmez.
func loopJFR(j []byte) []byte {
	ev := func(delta int64) []byte {
		return append(binary.AppendUvarint([]byte{20, 1, 0, 0}, uint64(delta)), 0, 0)
	}
	a := len(j)
	y := append(append([]byte(nil), j...), ev(64)...)
	y = append(y, make([]byte, a+64-len(y))...)
	y = append(y, ev(-64)...)
	binary.BigEndian.PutUint64(y[16:], uint64(a))
	binary.BigEndian.PutUint64(y[8:], uint64(len(y)))
	return y
}

// Örnekler span ve trace kimliğini taşır; "labels" parçası yoksa da kimlik düşmez.
func TestConvertKeepsSpanIdentity(t *testing.T) {
	const f = "java-agent-2.10.0-span.multipart"
	in := input(fixturePart(t, f, "jfr"))
	for name, labels := range map[string][]byte{"labels ile": fixturePart(t, f, "labels"), "labels yok": nil, "labels bozuk": []byte("\xff\xff\xff")} {
		in.Labels = labels
		out, err := Convert(context.Background(), in)
		if err != nil || len(out) != 1 {
			t.Fatalf("%s: %v, %d profil", name, err, len(out))
		}
		p, err := profile.ParseData(out[0].Pprof)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, s := range p.Sample {
			got[strings.Join(s.Label["profile_id"], "")+"/"+strings.Join(s.Label["trace_id"], "")] = true
		}
		for _, want := range []string{"00000000000000a1/00000000000000110000000000000022", "00000000000000b2/00000000000000330000000000000044", "/"} {
			if !got[want] {
				t.Errorf("%s: %q yok, bulunan %v", name, want, got)
			}
		}
	}
}
