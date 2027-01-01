package problemreplay

// replay_test.go — uydurma bir dünya canlıda gibi koşulur, dışa aktarılır,
// dosyadan yeniden koşulur: sonuç aynı çıkmalı. testdata/ornek.json o dosyanın
// saklı hâlidir (-update ile yenilenir).

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/problemdetect"
	"github.com/cilcenk/coremetry/internal/problemdetect/vmtest"
	"github.com/cilcenk/coremetry/internal/problemengine"
	"github.com/cilcenk/coremetry/internal/problemexport"
)

var update = flag.Bool("update", false, "testdata/ornek.json yenilensin")

const sample = "testdata/ornek.json"

var t0 = time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)

// world — "sepet" servisi 120. dakikada 12 dakika %20 hata verir; üç çağıranı
// etkilenir. "arama" 300. dakikada 15 dakika yavaşlar. "stok" hep sağlıklıdır.
func world() (svcs []vmtest.Service, deps []vmtest.Dep, rels []entity.Relation) {
	line := func(load, rate, ms float64, from, to int, bad func(*vmtest.Minute)) func(time.Time) vmtest.Minute {
		return func(t time.Time) vmtest.Minute {
			k := 1 + .03*float64(t.Unix()/60%7-3)/3
			m := vmtest.Minute{Load: load * k, Failed: load * k * rate, Ms: ms * k}
			if i := int(t.Sub(t0).Minutes()); bad != nil && i >= from && i < to {
				bad(&m)
			}
			return m
		}
	}
	fail := func(share float64) func(*vmtest.Minute) {
		return func(m *vmtest.Minute) { m.Failed = m.Load * share }
	}
	svcs = []vmtest.Service{
		{Name: "sepet", Family: "http", At: line(3000, .003, 60, 120, 132, fail(.2))},
		{Name: "arama", Family: "http", At: line(2000, .002, 40, 300, 315, func(m *vmtest.Minute) { m.Ms *= 10 })},
		{Name: "stok", Family: "http", At: line(900, .002, 25, 0, 0, nil)},
	}
	for i := range 3 {
		n := fmt.Sprintf("vitrin-%d", i)
		svcs = append(svcs, vmtest.Service{Name: n, Family: "http", At: line(500, .002, 90, 120, 132, fail(.12))})
		deps = append(deps, vmtest.Dep{Caller: n, Target: "sepet", Family: "http", At: line(300, .002, 50, 120, 132, fail(.2))})
		rels = append(rels, entity.Relation{Type: entity.RelCalls, ParentID: "svc:" + n, ChildID: "svc:sepet"})
	}
	return svcs, deps, rels
}

// source — dışa aktarmanın sahte deposu.
type source struct {
	*memory
	all []chstore.Problem
}

func (s source) ReadProblemEngine(context.Context) (chstore.ProblemEngineSetting, error) {
	return chstore.DefaultProblemEngine(), nil
}
func (s source) ReplayProblems(context.Context, time.Time, time.Time) ([]chstore.Problem, bool, error) {
	return s.all, false, nil
}
func (s source) OpenProblemsSnapshot(context.Context) (*chstore.OpenProblems, error) {
	return chstore.NewOpenProblems(nil), nil
}
func (s source) EngineExportEvents(context.Context, time.Time, time.Time, int) ([]chstore.MLEvent, bool, error) {
	return []chstore.MLEvent{{ID: "e1", Detector: "log_error_rate", Service: "stok", Stage: "closed", StartedAt: t0.UnixNano(), LastSeen: t0.Add(time.Hour).UnixNano(),
		Evidence: `{"sample":"jdbc:x://kul:gizliSifre1@depo.ornek.test","api_key":"ANAHTAR-42","n":3}`, VerdictBy: "kisi@ornek.test"}}, true, nil
}
func (s source) EngineExportSends(context.Context, time.Time, time.Time, int) ([]chstore.EngineSendRecord, bool, error) {
	return []chstore.EngineSendRecord{{At: t0.UnixNano(), ProblemID: "pm1", Kind: "would_send"}}, false, nil
}
func (s source) ListProblemVerdicts(context.Context) ([]chstore.ProblemVerdict, error) {
	return []chstore.ProblemVerdict{{Signature: "s", Verdict: "real", By: "kisi@ornek.test", Note: "token=BELIRTEC99 ile denendi", At: t0.Add(time.Hour).UnixNano()}}, nil
}

// export — dünyayı canlı gibi koşar ve dışa aktarır.
func export(t *testing.T, mode string) []byte {
	t.Helper()
	defer chstore.SetProblemEngineForTest(chstore.ProblemEngineSetting{Mode: mode})()
	svcs, deps, rels := world()
	vm, client, stop := vmtest.New(svcs...)
	defer stop()
	vm.Add(vmtest.Extra{Deps: deps})
	stale := chstore.Problem{ID: "eski-p1", RuleID: chstore.MLSvcRulePrefix + "error_rate", Service: "stok", Severity: "critical", Status: "resolved",
		Metric: "error_rate", Value: 40, Threshold: 5, StartedAt: t0.Add(2 * time.Hour).UnixNano(), ResolvedAt: new(t0.Add(3 * time.Hour).UnixNano())}
	m := newMemory(&problemexport.File{Old: []problemexport.Problem{{Problem: stale}}})
	m.rels = rels
	e := problemengine.New(m, nil, m, leader{})
	e.SetPublisher(m, func(context.Context, chstore.Problem, bool) {}, nil)
	e.SetDetector(problemdetect.New(problemdetect.Options{VM: client}))
	const mins = 360
	for i := range mins {
		m.now = t0.Add(time.Duration(i)*time.Minute + 3*time.Second)
		if err := e.Tick(t.Context(), m.now); err != nil {
			t.Fatal(err)
		}
	}
	// Karar ekranı: türüne göre günlük sayı ve yeni motorun açmadığı P1'in nedeni.
	tr := m.report.Transition
	if tr == nil || len(tr.Missed) != 1 || tr.Missed[0].Why == "" || tr.Days[0].New != 2 || len(tr.Days[0].NewBy) == 0 {
		t.Fatalf("geçiş verisi: %+v", tr)
	}
	t.Logf("kaçan P1: %s · türe göre %v", tr.Missed[0].Why, tr.Days[0].NewBy)
	src := source{memory: m}
	for _, p := range m.rows {
		p.Assignee, p.AISummary = "kisi@ornek.test", "özet"
		src.all = append(src.all, p)
	}
	src.all = append(src.all, chstore.Problem{ID: "eski1", RuleID: "anomaly-auto:x", Service: "stok", Severity: "critical", Status: "resolved",
		Description: "bağlantı hatası password: cokGizli7 kisi@ornek.test", StartedAt: t0.Add(time.Hour).UnixNano(), ResolvedAt: new(t0.Add(2 * time.Hour).UnixNano())})
	var b bytes.Buffer
	beats := 0
	st, err := problemexport.Write(t.Context(), &b, src, problemexport.Options{Version: "v0.0.0", From: t0, To: t0.Add(mins * time.Minute), VM: client, Flush: func() { beats++ }})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%+v, %d bayt gzip, %d ara yazım", st, b.Len(), beats)
	if want := map[string]int{"on": 2, "shadow": 0}[mode]; len(m.rows) != want || st.Engine != 2 || st.Old != 1 || st.Windows != 2 || beats < st.VMQueries {
		t.Errorf("%+v", st)
	}
	gz, err := gzip.NewReader(&b)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// Gölgede problems tablosuna satır düşmez; Problemler motorun geçmişinden iner.
func TestRoundTrip(t *testing.T) {
	for _, mode := range []string{"on", "shadow"} {
		t.Run(mode, func(t *testing.T) { roundTrip(t, mode) })
	}
}

func roundTrip(t *testing.T, mode string) {
	raw := export(t, mode)
	for _, s := range []string{"kisi@", "gizliSifre1", "ANAHTAR-42", "BELIRTEC99", "cokGizli7", "özet"} {
		if bytes.Contains(raw, []byte(s)) {
			t.Errorf("dosyada %q var", s)
		}
	}
	f, err := problemexport.Read(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if f.Truncated["events"] == "" || len(f.Truncated) != 1 {
		t.Errorf("kesilen bölüm söylenmedi: %v", f.Truncated)
	}
	if !strings.Contains(f.Events[0].Evidence, `"n":3`) || !json.Valid([]byte(f.Events[0].Evidence)) {
		t.Errorf("kanıt bozuldu: %s", f.Events[0].Evidence)
	}
	for _, p := range f.Engine {
		if late := time.Duration(p.OpenedAt - p.StartedAt); late <= 0 || late > 10*time.Minute || p.ResolvedAt == nil || p.Facts == nil {
			t.Errorf("%s: açılış %s sonra, kapanış %v, alanlar %v", p.ID, late, p.ResolvedAt, p.Facts)
		}
	}
	if *update && mode == "shadow" {
		if err := os.WriteFile(sample, raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	check(t, f, map[string]int{Same: 2})
}

func check(t *testing.T, f *problemexport.File, want map[string]int) Result {
	t.Helper()
	res, err := Run(t.Context(), f)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range res.Diffs {
		t.Logf("%-20s %v\n  dosya %+v\n  yeni  %+v", d.Verdict, d.Notes, d.File, d.Replay)
	}
	if got := res.Count(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%v, beklenen %v", got, want)
	}
	return res
}

// Saklı örnek dosya: olduğu gibi aynı sonuç; dosyadaki kayıt değiştirilince fark
// söylenir.
func TestSampleFile(t *testing.T) {
	open := func(t *testing.T) *problemexport.File {
		in, err := os.Open(sample)
		if err != nil {
			t.Fatal(err)
		}
		defer in.Close()
		f, err := problemexport.Read(in)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	t.Run("aynı", func(t *testing.T) { check(t, open(t), map[string]int{Same: 2}) })
	t.Run("farklı", func(t *testing.T) {
		f := open(t)
		i := slices.IndexFunc(f.Engine, func(p problemexport.Problem) bool { return p.Service == "sepet" })
		f.Engine[i].SendPriority = "P3"
		quiet := f.Engine[i]
		quiet.ID, quiet.Service = "pm-uydurma", "stok"
		facts := *quiet.Facts
		facts.Entity = "svc:stok"
		quiet.Facts, quiet.Description = &facts, chstore.EngineDescription("stok hata veriyor", "P2", "", facts)
		host := quiet
		host.ID, facts.Entity = "pm-sunucu", "host:sunucu-1"
		host.Description = chstore.EngineDescription("sunucu-1 kapandı", "P1", "", facts)
		f.Engine = append(f.Engine, quiet, host)
		w := slices.IndexFunc(f.Windows, func(w problemexport.Window) bool { return slices.Contains(w.Problems, f.Engine[i].ID) })
		f.Windows[w].Problems = append(f.Windows[w].Problems, quiet.ID, host.ID)
		line := f.Windows[w].Lines[0]
		line.Service, line.Target, line.Failed = "stok", "", nil // sağlıklı, ölçülmüş
		f.Windows[w].Lines = append(f.Windows[w].Lines, line)
		res := check(t, f, map[string]int{Same: 1, Changed: 1, Lost: 1, NoInput: 1})
		for _, d := range res.Diffs {
			if d.Verdict == Changed && !slices.Equal(d.Notes, []string{"öncelik P3 → P1"}) {
				t.Errorf("%v", d.Notes)
			}
		}
	})
}
