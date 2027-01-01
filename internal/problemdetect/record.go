package problemdetect

// record.go — dışa aktarma için ölçüm dakikaları
// (docs/anomaly/problem-motoru-v2.md §7.5). Motorun okuduğu dakikalar hiçbir yerde
// saklanmaz; Problemlerin çevresi istek anında yeniden okunur. Seçiciler ve hata
// tanımı dedektörünkiyle aynıdır. Yalnız yöneticinin dışa aktarması çağırır:
// dakikalık sorgu bütçesine girmez, sırayla ve tavanlı okunur.

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/ml"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

const (
	recordTimeout = 10 * time.Second // tek sorgu
	recordSeries  = 5_000
)

// RecordVM — dakikaların okunduğu yüz (*vmetrics.Service karşılar).
type RecordVM interface {
	anomaly.REDVM
	QueryPromQLRangeUpTo(ctx context.Context, query string, from, to time.Time, stepSeconds, maxDataPoints, maxSeries int) ([]chstore.SpanMetricSeries, bool, error)
}

// Line — bir servisin (Target doluysa o hedefe çağrılarının) dakikaları. Dilimler
// pencerenin dakikalarıyla aynı uzunluktadır; −1 = o dakika ölçülmedi.
type Line struct {
	Service string    `json:"service"`
	Target  string    `json:"target,omitempty"`
	Family  string    `json:"family"`
	Load    []float64 `json:"load"`
	Failed  []float64 `json:"failed,omitempty"` // yok: hata ölçülemez
	P50     []float64 `json:"p50,omitempty"`    // ms
	P90     []float64 `json:"p90,omitempty"`
}

// Recorder — bir dışa aktarmanın okuyucusu; etiketler bir kez keşfedilir.
type Recorder struct {
	vm      RecordVM
	fams    []*family
	deps    []*depFam
	Queries int    // atılan istek
	Beat    func() // her istekten sonra; nil olabilir
}

// NewRecorder — at anında VM'de bulunan aileler.
func NewRecorder(ctx context.Context, vm RecordVM, at time.Time) (*Recorder, error) {
	r := &Recorder{vm: vm}
	from := at.Add(-15 * time.Minute)
	for i, pin := range anomaly.REDFamilyPins() {
		f := &family{idx: i, pin: pin, scale: ml.PinMsScale(pin)}
		err := r.ask(ctx, func(ctx context.Context) (err error) {
			f.svc, f.route, f.status, err = ml.DiscoverREDLabels(ctx, vm, pin, from, at)
			return err
		})
		if err != nil {
			return nil, err
		}
		if f.svc != "" {
			r.fams = append(r.fams, f)
		}
	}
	for i, df := range ml.DepFamilies() {
		f := &depFam{id: i, f: df}
		err := r.ask(ctx, func(ctx context.Context) (err error) {
			f.svc, f.sub, _, err = ml.DiscoverDepLabels(ctx, vm, df, from, at)
			return err
		})
		if err != nil {
			return nil, err
		}
		if f.svc != "" && f.sub != "" {
			r.deps = append(r.deps, f)
		}
	}
	return r, nil
}

func (r *Recorder) ask(ctx context.Context, do func(context.Context) error) error {
	c, cancel := context.WithTimeout(ctx, recordTimeout)
	defer cancel()
	r.Queries++
	err := do(c)
	if r.Beat != nil {
		r.Beat()
	}
	return err
}

// anyOf — SAF: adların tam eşleşen regex'i.
func anyOf(names []string) string {
	q := make([]string, len(names))
	for i, n := range names {
		q[i] = regexp.QuoteMeta(n)
	}
	return strings.Join(q, "|")
}

// Window — services'in [from, to) dakikaları; cut: seri tavanı doldu. En çok 6
// istek: istek sayısı, hata, iki yüzdelik, çağrı sayısı ve çağrı hatası.
func (r *Recorder) Window(ctx context.Context, services []string, from, to time.Time) (lines []Line, cut bool, err error) {
	if len(services) == 0 {
		return nil, false, nil
	}
	from, to = from.Truncate(time.Minute), to.Truncate(time.Minute)
	n := int(to.Sub(from) / time.Minute)
	in, by := anyOf(services), map[string]*Line{}
	read := func(expr func(tag func(string, string)), take func(tag string, lb map[string]string, vals []float64)) error {
		var q []string
		expr(func(e, tag string) { q = append(q, tagged(e, tag)) })
		if len(q) == 0 {
			return nil
		}
		var rows []chstore.SpanMetricSeries
		if err := r.ask(ctx, func(ctx context.Context) (err error) {
			var over bool
			rows, over, err = r.vm.QueryPromQLRangeUpTo(ctx, strings.Join(q, " or "), from, to, minuteSec, n, recordSeries)
			cut = cut || over
			return err
		}); err != nil {
			return err
		}
		for _, s := range rows {
			vals := blank(n)
			for _, p := range s.Points {
				if i := (p.Time - from.UnixNano()) / minuteNs; i >= 0 && int(i) < n && !math.IsNaN(p.Value) && !math.IsInf(p.Value, 0) && p.Value >= 0 {
					vals[i] = math.Round(p.Value*100) / 100
				}
			}
			lb := ml.GroupLabels(s.GroupKey)
			take(lb[tagLabel], lb, vals)
		}
		return nil
	}
	put := func(set func(l *Line, v []float64), create bool) func(string, map[string]string, []float64) {
		return func(tag string, lb map[string]string, v []float64) {
			l := Line{}
			for _, f := range r.fams {
				if f.tag() == tag {
					l = Line{Service: lb[f.svc], Family: f.pin.ID}
				}
			}
			for _, f := range r.deps {
				if depTag(f) == tag {
					l = Line{Service: lb[f.svc], Target: lb[f.sub], Family: f.f.ID}
				}
			}
			key := l.Service + keySep + l.Target + keySep + tag
			if by[key] == nil {
				if l.Service == "" || !create {
					return
				}
				by[key] = &l
			}
			set(by[key], v)
		}
	}
	reds := func(e func(f *family) string) func(func(string, string)) {
		return func(add func(string, string)) {
			for _, f := range r.fams {
				if x := e(f); x != "" {
					add(x, f.tag())
				}
			}
		}
	}
	inc := func(f *family, sel string) string {
		return fmt.Sprintf("sum by (%s) (increase(%s))", f.svc, window(sel, minuteSec, 0))
	}
	quant := func(q float64) func(f *family) string {
		return func(f *family) string {
			return fmt.Sprintf("%g * histogram_quantile(%g, %s)", f.scale, q, f.bucketExpr(minuteSec, 0, []string{ml.MatchRe(f.svc, in)}))
		}
	}
	deps := func(wrap string, extra ...string) func(func(string, string)) {
		return func(add func(string, string)) {
			for _, f := range r.deps {
				m := append([]string{ml.MatchRe(f.svc, in)}, extra...)
				add(fmt.Sprintf(wrap, f.svc, f.sub, window(ml.DepCountSel(f.f, m...), minuteSec, 0)), depTag(f))
			}
		}
	}
	const sumDeps = "sum by (%s, %s) (increase(%s))"
	steps := []func() error{
		func() error {
			return read(reds(func(f *family) string { return inc(f, ml.REDCountSel(f.pin, ml.MatchRe(f.svc, in))) }),
				put(func(l *Line, v []float64) { l.Load = v }, true))
		},
		func() error {
			return read(reds(func(f *family) string {
				if f.status == "" {
					return ""
				}
				return inc(f, ml.REDCountSel(f.pin, ml.MatchRe(f.svc, in), ml.MatchRe(f.status, f.pin.ServerErr)))
			}), put(func(l *Line, v []float64) { l.Failed = v }, false))
		},
		func() error { return read(reds(quant(.5)), put(func(l *Line, v []float64) { l.P50 = v }, false)) },
		func() error { return read(reds(quant(.9)), put(func(l *Line, v []float64) { l.P90 = v }, false)) },
		func() error { return read(deps(sumDeps), put(func(l *Line, v []float64) { l.Load = v }, true)) },
		func() error {
			return read(deps(sumDeps, ml.DepErrorMatcher()), put(func(l *Line, v []float64) { l.Failed = v }, false))
		},
	}
	for _, s := range steps {
		if err := s(); err != nil {
			return nil, cut, err
		}
	}
	status := map[string]bool{}
	for _, f := range r.fams {
		status[f.pin.ID] = f.status != ""
	}
	for _, l := range by {
		// Hatasız servisin hata serisi yoktur: istek ölçülen dakikada hata sıfırdır.
		if l.Target != "" || status[l.Family] {
			if l.Failed == nil {
				l.Failed = blank(n)
			}
			for i, v := range l.Load {
				if v >= 0 {
					l.Failed[i] = max(0, l.Failed[i])
				}
			}
		}
		lines = append(lines, *l)
	}
	slices.SortFunc(lines, func(a, b Line) int {
		return strings.Compare(a.Service+keySep+a.Target+keySep+a.Family, b.Service+keySep+b.Target+keySep+b.Family)
	})
	return lines, cut, nil
}

func depTag(f *depFam) string { return fmt.Sprintf("n%d", f.id) }

func blank(n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = -1
	}
	return out
}

var _ RecordVM = (*vmetrics.Service)(nil)
