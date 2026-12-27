// Package jfrconv turns the JFR recording a Pyroscope Java agent uploads into
// pprof, one profile per type (cpu, wall, alloc, lock, …).
//
// Neden alt süreç: ayrıştırıcı (grafana/jfr-parser) dosyadaki sayılara
// güveniyor. 70 KB'lık hazırlanmış bir gövde onu sonsuz döngüye sokuyor ya da
// onlarca GB ayırtıyor; ikisi de recover ile yakalanmaz ve /ingest kimliksiz.
// Aynı ikili kısa ömürlü bir çocuk olarak koşar: ana süreç süreyi keser, çocuk
// bellek tavanını kendi denetler (Go süreci RLIMIT_AS altında başlamıyor).
// Ölçülen bedel, Linux: ~40 ms, ~10 ms CPU, ~39 MB.
//
// Ham JFR JVM argümanlarını ve system property'leri taşır: diske yazılmaz,
// loglanmaz; çocuğun stderr'i de atılır (panik dökümü girdi taşıyabilir).
package jfrconv

import (
	"bytes"
	"context"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"time"

	"github.com/google/pprof/profile"
	"github.com/grafana/jfr-parser/pprof"
)

const (
	childEnv       = "COREMETRY_JFR_CHILD"
	childTimeout   = 10 * time.Second
	childMaxHeap   = 256 << 20
	childMaxOutput = 32 << 20
)

// ErrBadJFR — girdi çevrilemez; aynı gövdeyi yeniden göndermek sonucu değiştirmez.
var ErrBadJFR = errors.New("jfr could not be converted")

type Input struct {
	JFR        []byte
	Labels     []byte // açılmış "labels" parçası; boş olabilir
	Start      time.Time
	Duration   time.Duration
	SampleRate int64 // Hz
}

type Output struct {
	Type    string // profile_type: cpu, wall, alloc, lock, live, malloc
	Pprof   []byte // gzip'li; ilk değer her zaman sayı, ikincisi ns ya da bayt
	Samples uint32 // ilk değerin toplamı
}

// Convert runs the conversion in a child process. A recording without samples
// returns no outputs and no error.
func Convert(ctx context.Context, in Input) ([]Output, error) {
	if len(in.JFR) == 0 {
		return nil, ErrBadJFR
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("jfr child: %w", err)
	}
	var stdin bytes.Buffer
	if err := gob.NewEncoder(&stdin).Encode(in); err != nil {
		return nil, fmt.Errorf("jfr child: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, childTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe) // #nosec G204 -- kendi ikilimiz, argüman yok
	cmd.Env = []string{childEnv + "=1", "GOMAXPROCS=1"}
	cmd.Stdin = &stdin
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("jfr child: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("jfr child: %w", err)
	}
	var out []Output
	decErr := gob.NewDecoder(io.LimitReader(stdout, childMaxOutput)).Decode(&out)
	if decErr != nil {
		cancel()
	}
	if err := cmd.Wait(); err != nil || decErr != nil {
		return nil, ErrBadJFR
	}
	return out, nil
}

// RunChildIfRequested must be the first call in main (and in the TestMain of
// packages that convert): in the child process it converts stdin and exits.
func RunChildIfRequested() {
	if os.Getenv(childEnv) == "" {
		return
	}
	go func() {
		var m runtime.MemStats
		for range time.Tick(10 * time.Millisecond) {
			if runtime.ReadMemStats(&m); m.HeapAlloc > childMaxHeap {
				os.Exit(3)
			}
		}
	}()
	var in Input
	if err := gob.NewDecoder(os.Stdin).Decode(&in); err != nil {
		os.Exit(2)
	}
	out, err := convert(in)
	if err != nil {
		os.Exit(2)
	}
	if err := gob.NewEncoder(os.Stdout).Encode(out); err != nil {
		os.Exit(2)
	}
	os.Exit(0)
}

// kinds — ayrıştırıcının ilk değer adı → profile_type ve yazılan birimler.
// TLAB içi, dışı ve örneklenen ayırmalar tek "alloc"; monitör ve park tek
// "lock" satırında toplanır.
var kinds = map[string]struct {
	typ   string
	units []*profile.ValueType
}{
	"cpu":                        {"cpu", units("samples", "count", "cpu", "nanoseconds")},
	"wall":                       {"wall", units("samples", "count", "wall", "nanoseconds")},
	"alloc_in_new_tlab_objects":  {"alloc", units("objects", "count", "space", "bytes")},
	"alloc_outside_tlab_objects": {"alloc", units("objects", "count", "space", "bytes")},
	"alloc_sample_objects":       {"alloc", units("objects", "count", "space", "bytes")},
	"contentions":                {"lock", units("contentions", "count", "delay", "nanoseconds")},
	"live":                       {"live", units("objects", "count")},
	"malloc_objects":             {"malloc", units("objects", "count", "space", "bytes")},
}

func units(s ...string) []*profile.ValueType {
	var out []*profile.ValueType
	for i := 0; i < len(s); i += 2 {
		out = append(out, &profile.ValueType{Type: s[i], Unit: s[i+1]})
	}
	return out
}

func convert(in Input) ([]Output, error) {
	// nil verilirse ayrıştırıcı span ve trace kimliğini de düşürür. Kimlik JFR'ın
	// içindedir; bu parça yalnız adları taşır, bozuksa profil yine yazılır.
	labels := &pprof.LabelsSnapshot{}
	if labels.UnmarshalVT(in.Labels) != nil {
		labels = &pprof.LabelsSnapshot{}
	}
	res, err := pprof.ParseJFR(in.JFR, &pprof.ParseInput{
		StartTime: in.Start, EndTime: in.Start.Add(in.Duration), SampleRate: in.SampleRate,
	}, labels)
	if err != nil {
		return nil, err
	}
	var parsed []*profile.Profile
	for _, r := range res.Profiles {
		raw, err := r.Profile.MarshalVT()
		if err != nil {
			return nil, err
		}
		p, err := profile.ParseData(raw)
		if err != nil {
			return nil, err
		}
		parsed = append(parsed, p)
	}
	return outputs(parsed, in)
}

// outputs normalises units and folds the parser's profiles into one per type.
func outputs(parsed []*profile.Profile, in Input) ([]Output, error) {
	period := int64(time.Second) / in.SampleRate
	byType := map[string][]*profile.Profile{}
	for _, p := range parsed {
		k, ok := kinds[p.SampleType[0].Type]
		if !ok || len(p.Sample) == 0 {
			continue
		}
		if len(k.units) > len(p.SampleType) { // cpu ve wall yalnız ns taşır: sayıyı öne ekle
			for _, s := range p.Sample {
				s.Value = []int64{s.Value[0] / period, s.Value[0]}
			}
		}
		p.SampleType = k.units
		p.PeriodType, p.Period = k.units[len(k.units)-1], 0 // Merge eşit PeriodType ister
		byType[k.typ] = append(byType[k.typ], p)
	}
	out := make([]Output, 0, len(byType))
	for typ, ps := range byType {
		p := ps[0]
		if len(ps) > 1 {
			var err error
			if p, err = profile.Merge(ps); err != nil {
				return nil, err
			}
			p.TimeNanos, p.DurationNanos = in.Start.UnixNano(), int64(in.Duration)
		}
		var total int64
		for _, s := range p.Sample {
			total += s.Value[0]
		}
		var b bytes.Buffer
		if err := p.Write(&b); err != nil {
			return nil, err
		}
		out = append(out, Output{Type: typ, Pprof: b.Bytes(), Samples: uint32(min(max(total, 0), math.MaxUint32))})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Type < out[j].Type })
	return out, nil
}
