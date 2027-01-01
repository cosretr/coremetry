// Package problemreplay — dışa aktarılan dosyadan Problem motorunu çevrimdışı
// yeniden koşar ve sonucu dosyadaki Problemlerle karşılaştırır
// (docs/anomaly/problem-motoru-v2.md §7.5). Gerçek dedektör ve gerçek motor koşar;
// VictoriaMetrics yerine dosyadaki dakikaları yanıtlayan sahte sunucu vardır.
// Yalnız cmd/problem-replay ve testler kullanır, ürünün ikilisine girmez.
package problemreplay

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/problemdetect"
	"github.com/cilcenk/coremetry/internal/problemdetect/vmtest"
	"github.com/cilcenk/coremetry/internal/problemengine"
	"github.com/cilcenk/coremetry/internal/problemexport"
)

const (
	warmup    = 75 * time.Minute // pencereden önce olağan dakikalarla koşulur
	lag       = 3                // son ölçülen dakikayı gören tik
	matchSlop = 10 * time.Minute // aynı kökün iki başlangıcı arasındaki pay
)

// Karar — bir satırın iki koşudaki durumu.
const (
	Same    = "aynı"
	Changed = "değişti"
	Lost    = "artık açılmıyor"
	New     = "yeni açılıyor"
	NoInput = "ölçümü dosyada yok"
)

// Row — bir Problemin bir koşudaki hâli.
type Row struct {
	ID       string    `json:"id"`
	Entity   string    `json:"entity"`
	Title    string    `json:"title"`
	Priority string    `json:"priority"`
	Start    time.Time `json:"start"`
	Opened   time.Time `json:"opened"` // yalnız yeniden koşuda bilinir
	End      time.Time `json:"end"`    // sıfır: pencerede kapanmadı
	Peak     float64   `json:"peak"`
	Failed   float64   `json:"failed"`
}

// Diff — dosyadaki satır ile yeniden koşunun satırı.
type Diff struct {
	Verdict string   `json:"verdict"`
	Notes   []string `json:"notes,omitempty"` // değişen alanlar
	File    *Row     `json:"file,omitempty"`
	Replay  *Row     `json:"replay,omitempty"`
}

// Result — bütün pencerelerin farkı.
type Result struct {
	Windows   int               `json:"windows"`
	Skipped   int               `json:"skipped"` // ölçümü okunamamış pencere
	Diffs     []Diff            `json:"diffs"`
	Truncated map[string]string `json:"truncated,omitempty"` // dosyanın kendi eksikleri
}

// Count — karar başına satır.
func (r Result) Count() map[string]int {
	n := map[string]int{}
	for _, d := range r.Diffs {
		n[d.Verdict]++
	}
	return n
}

// Run — dosyanın her penceresini ayrı ve boş bellekle koşar. Motorun kipi süreç
// genelinde değiştirilir ve sonda geri alınır: aynı süreçte canlı motor olmamalı.
func Run(ctx context.Context, f *problemexport.File) (Result, error) {
	restore := chstore.SetProblemEngineForTest(chstore.ProblemEngineSetting{Mode: chstore.ProblemEngineOn, Detect: chstore.ProblemEngineDetectOwn})
	defer restore()
	out := Result{Truncated: f.Truncated}
	byID := map[string]problemexport.Problem{}
	for _, p := range f.Engine {
		byID[p.ID] = p
	}
	seen := map[string]bool{}
	for _, w := range f.Windows {
		if w.Error != "" || len(w.Lines) == 0 {
			out.Skipped++
			continue
		}
		m, err := play(ctx, f, w)
		if err != nil {
			return out, fmt.Errorf("pencere %s: %w", time.Unix(w.From, 0).UTC().Format(time.RFC3339), err)
		}
		out.Windows++
		var file []problemexport.Problem
		for _, id := range w.Problems {
			if p, ok := byID[id]; ok {
				file, seen[id] = append(file, p), true
			}
		}
		out.Diffs = append(out.Diffs, compare(file, m, w)...)
	}
	for _, p := range f.Engine { // penceresi hiç ölçülmemiş satırlar
		if !seen[p.ID] {
			r := fileRow(p)
			out.Diffs = append(out.Diffs, Diff{Verdict: NoInput, File: &r})
		}
	}
	return out, nil
}

// play — tek pencere.
func play(ctx context.Context, f *problemexport.File, w problemexport.Window) (*memory, error) {
	svcs, deps := series(f, w)
	vm, client, stop := vmtest.New(svcs...)
	defer stop()
	vm.Add(vmtest.Extra{Deps: deps})
	m := newMemory(f)
	e := problemengine.New(m, nil, m, leader{})
	e.SetPublisher(m, func(context.Context, chstore.Problem, bool) { m.sent++ }, nil)
	e.SetDetector(problemdetect.New(problemdetect.Options{VM: client,
		IsBatch: func(s string) bool { return strings.Contains(s, "-batch") }}))
	from := time.Unix(w.From, 0).UTC()
	end := from.Add(time.Duration(w.Minutes+lag) * time.Minute)
	for t := from.Add(-warmup); t.Before(end); t = t.Add(time.Minute) {
		m.now = t.Add(3 * time.Second)
		if err := e.Tick(ctx, m.now); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// series — SAF: dosyadaki dakikalar; pencere dışı, servisin olağan hâlidir.
func series(f *problemexport.File, w problemexport.Window) (svcs []vmtest.Service, deps []vmtest.Dep) {
	quiet := int((w.Onset-w.From*int64(time.Second))/int64(time.Minute)) - 2 // başlangıçtan önceki sakin dakikalar
	by := map[string]*problemdetect.Line{}
	var names []string
	for i := range w.Lines {
		l := w.Lines[i]
		if l.Target != "" {
			deps = append(deps, vmtest.Dep{Caller: l.Service, Target: l.Target, Family: l.Family, At: minutes(w, l, usual(l, quiet, -1))})
			continue
		}
		if have := by[l.Service]; have != nil { // birden çok aile tek seride toplanır
			merge(have, l)
			continue
		}
		c := problemdetect.Line{Service: l.Service, Family: l.Family, Load: slices.Clone(l.Load), Failed: slices.Clone(l.Failed),
			P50: slices.Clone(l.P50), P90: slices.Clone(l.P90)}
		by[l.Service], names = &c, append(names, l.Service)
	}
	for _, n := range names {
		l := *by[n]
		svcs = append(svcs, vmtest.Service{Name: n, Family: "http", At: minutes(w, l, usual(l, quiet, normal(f, w, n)))})
	}
	return svcs, deps
}

// normal — SAF: motorun o servis için bildiği olağan hata oranı; yoksa −1. 7
// günün tabanıdır, penceredeki sakin dakikalardan daha doğrudur.
func normal(f *problemexport.File, w problemexport.Window, service string) float64 {
	for _, p := range f.Engine {
		if x := p.Facts; x != nil && x.NormalKnown && x.Unit == "%" && x.Entity == "svc:"+service && slices.Contains(w.Problems, p.ID) {
			return x.Normal / 100
		}
	}
	return -1
}

// merge — SAF: ikinci ailenin sayıları eklenir; süre daha yoğun ailenindir.
func merge(a *problemdetect.Line, b problemdetect.Line) {
	swap := sum(b.Load) > sum(a.Load)
	a.Load, a.Failed = add(a.Load, b.Load), add(a.Failed, b.Failed)
	if swap {
		a.P50, a.P90 = b.P50, b.P90
	}
}

func sum(v []float64) (s float64) {
	for _, x := range v {
		s += max(0, x)
	}
	return s
}

func add(a, b []float64) []float64 {
	if a == nil {
		return b
	}
	for i := range min(len(a), len(b)) {
		if b[i] >= 0 {
			a[i] = max(0, a[i]) + b[i]
		}
	}
	return a
}

// usual — SAF: sakin dakikaların ortancası; hata oranı rate ≥ 0 ise odur.
func usual(l problemdetect.Line, quiet int, rate float64) vmtest.Minute {
	quiet = max(0, min(quiet, len(l.Load)))
	med := func(v []float64) float64 {
		s := slices.DeleteFunc(slices.Clone(v[:min(quiet, len(v))]), func(x float64) bool { return x < 0 })
		if len(s) == 0 {
			return 0
		}
		slices.Sort(s)
		return s[len(s)/2]
	}
	u := vmtest.Minute{Load: med(l.Load), Ms: med(l.P50), Ms90: med(l.P90)}
	if u.Load == 0 {
		u.Absent = true // sakin dakikası olmayan servis: geçmişi yok
	}
	if rate < 0 {
		rate = 0
		if n := sum(l.Load[:quiet]); n > 0 && len(l.Failed) >= quiet {
			rate = sum(l.Failed[:quiet]) / n
		}
	}
	u.Failed = rate * u.Load
	if u.Ms <= 0 {
		u.Ms, u.Ms90 = 50, 0
	}
	return u
}

func minutes(w problemexport.Window, l problemdetect.Line, u vmtest.Minute) func(time.Time) vmtest.Minute {
	get := func(v []float64, i int) float64 {
		if i < len(v) {
			return v[i]
		}
		return -1
	}
	return func(t time.Time) vmtest.Minute {
		i := int((t.Unix() - w.From) / 60)
		if t.Unix() < w.From || i >= w.Minutes {
			return u
		}
		load := get(l.Load, i)
		if load < 0 {
			return vmtest.Minute{Absent: true, Ms: u.Ms}
		}
		m := vmtest.Minute{Load: load, Failed: max(0, get(l.Failed, i)), Ms: u.Ms, Ms90: u.Ms90}
		if p := get(l.P50, i); p > 0 {
			m.Ms, m.Ms90 = p, max(0, get(l.P90, i))
		}
		return m
	}
}

func fileRow(p problemexport.Problem) Row {
	r := rowOf(p.Problem)
	r.Priority = p.SendPriority
	return r
}

func rowOf(p chstore.Problem) Row {
	r := Row{ID: p.ID, Title: p.RuleName, Priority: chstore.EngineRowPriority(p), Start: time.Unix(0, p.StartedAt).UTC()}
	if p.ResolvedAt != nil {
		r.End = time.Unix(0, *p.ResolvedAt).UTC()
	}
	if f, ok := chstore.ParseEngineFacts(p.Description); ok {
		r.Entity, r.Peak, r.Failed = f.Entity, f.Peak, f.FailedTotal
	}
	return r
}

// measured — SAF: kökün ölçümü pencerede var mı.
func measured(id string, w problemexport.Window) bool {
	kind, name, _ := strings.Cut(id, ":")
	switch kind {
	case "svc":
		return slices.ContainsFunc(w.Lines, func(l problemdetect.Line) bool { return l.Target == "" && l.Service == name })
	case "db", "ext", "queue":
		return slices.ContainsFunc(w.Lines, func(l problemdetect.Line) bool { return l.Target != "" })
	}
	return false // endpoint, iş yükü, pod, node, host: dakikaları dosyada yok
}

// compare — aynı kök ve yakın başlangıç aynı Problemdir.
func compare(file []problemexport.Problem, m *memory, w problemexport.Window) (out []Diff) {
	used := map[string]bool{}
	ids := make([]string, 0, len(m.rows))
	for id := range m.rows {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b string) int {
		return cmp.Or(cmp.Compare(m.rows[a].StartedAt, m.rows[b].StartedAt), cmp.Compare(a, b))
	})
	replayed := func(id string) Row {
		r := rowOf(m.rows[id])
		r.Priority, r.Opened = m.prio[id], m.first[id]
		return r
	}
	last := time.Unix(w.From, 0).Add(time.Duration(w.Minutes) * time.Minute)
	for _, p := range file {
		a := fileRow(p)
		d := Diff{Verdict: Lost, File: &a}
		for _, id := range ids {
			b := replayed(id)
			if gap := b.Start.Sub(a.Start).Abs(); used[id] || b.Entity != a.Entity || gap > matchSlop {
				continue
			}
			used[id] = true
			d.Replay, d.Notes = &b, changes(a, b, last)
			if d.Verdict = Same; len(d.Notes) > 0 {
				d.Verdict = Changed
			}
			break
		}
		if d.Replay == nil && !measured(a.Entity, w) {
			d.Verdict = NoInput
		}
		out = append(out, d)
	}
	for _, id := range ids {
		if b := replayed(id); !used[id] && !b.Start.Before(time.Unix(w.From, 0)) {
			out = append(out, Diff{Verdict: New, Replay: &b})
		}
	}
	return out
}

// changes — SAF: operatörün göreceği farklar. Sayılarda %2, başlangıçta 1 dakika,
// kapanışta 2 dakika altı fark sayılmaz; kapanış yalnız pencere onu kapsıyorsa.
func changes(a, b Row, last time.Time) (out []string) {
	if a.Priority != b.Priority {
		out = append(out, fmt.Sprintf("öncelik %s → %s", a.Priority, b.Priority))
	}
	if g := b.Start.Sub(a.Start); g.Abs() > time.Minute {
		out = append(out, fmt.Sprintf("başlangıç %+d dk", int(g.Minutes())))
	}
	if !a.End.IsZero() && a.End.Before(last) {
		if b.End.IsZero() {
			out = append(out, "pencerede kapanmadı")
		} else if g := b.End.Sub(a.End); g.Abs() > 2*time.Minute {
			out = append(out, fmt.Sprintf("kapanış %+d dk", int(g.Minutes())))
		}
	}
	num := func(name string, x, y float64) {
		if math.Abs(x-y) > .02*max(x, y) {
			out = append(out, fmt.Sprintf("%s %.4g → %.4g", name, x, y))
		}
	}
	num("en yüksek değer", a.Peak, b.Peak)
	if !a.End.IsZero() && !b.End.IsZero() {
		num("toplam başarısız", a.Failed, b.Failed)
	}
	return out
}
