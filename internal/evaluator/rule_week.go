package evaluator

// rule_week.go — "bu kural son 7 günde N kez çalardı". Ölçü rule_series.go'dan,
// karar SimulateRule / SimulateVMRule'dan: canlı değerlendiricinin kendi işlevleri.
//
// MALİYET. Ölçünün kaynağı 7 günü kaldırmıyorsa (ham kayıt, log) ya da okuma süre
// ve satır tavanına takılıyorsa daha kısa aralık denenir; cevap hangi aralığın
// ölçüldüğünü söyler (From). Değerlendirici dakikada bir bakar; adım 5 dakikaysa
// sonuç yaklaşıktır (Approx).
//
// EKSİK VERİ. Ölçü olmayan nokta boşluktur, okunamayan ayrıca sayılır. Hiçbir şey
// ölçülemediyse Code ok değildir: "hiç çalmazdı" denemez.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/ml"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

const (
	ruleWeekAttempt = 15 * time.Second
	ruleWeekBudget  = 35 * time.Second
	ruleWeekPoints  = 1500 // grafiğe giden nokta
	ruleWeekEvents  = 200
	ruleWeekCharts  = 5   // çizilen grup
	ruleWeekGroups  = 200 // 7 günde görülen bütün gruplar
)

// RuleWeek.Code değerleri; okunamama kodları RuleReadCode'dan.
const (
	RuleWeekOK           = "ok"
	RuleWeekNoData       = "no_data"         // aralıkta hiç ölçü yok
	RuleWeekLearning     = "learning"        // hiçbir anın normali yok
	RuleWeekNeedsService = "needs_service"   // "bütün servisler": önizleme tek servis ister
	RuleWeekGroups       = "too_many_series" // aynı anda VMRuleMaxSeries'ten çok grup: kural da çalışmaz
	RuleWeekManyGroups   = "too_many_groups" // aralıkta görülen grup önizlemenin tavanını aştı; kural çalışabilir
)

type RuleWeekPoint struct {
	T     int64    `json:"t"`
	V     *float64 `json:"v"`
	Limit *float64 `json:"limit,omitempty"`
}

type RuleWeekSeries struct {
	Name   string          `json:"name"` // grup; tek ölçüde ""
	Points []RuleWeekPoint `json:"points"`
}

type RuleWeekEvent struct {
	From int64   `json:"from"`
	To   int64   `json:"to"`
	Open bool    `json:"open"`
	Peak float64 `json:"peak"`
	Name string  `json:"name,omitempty"`
}

type RuleWeekPreview struct {
	Code    string `json:"code"`
	Message string `json:"message,omitempty"`
	From    int64  `json:"from"` // ns; gerçekten ölçülen aralık
	To      int64  `json:"to"`
	StepSec int    `json:"stepSec"`
	Approx  bool   `json:"approx"`
	Source  string `json:"source,omitempty"`
	Opened  int    `json:"opened"`
	OpenNow bool   `json:"openNow"`
	// Points / Measured / Unread / Few / Learning / Quiet — kaç an vardı, kaçında
	// ölçü vardı, kaçı okunamadı, kaçında istek azdı, normali bilinmiyordu, normali
	// alt sınırın altındaydı.
	Points   int `json:"points"`
	Measured int `json:"measured"`
	Unread   int `json:"unread"`
	Few      int `json:"few"`
	Learning int `json:"learning"`
	Quiet    int `json:"quiet"`
	Groups   int `json:"groups"`
	// Warnings — vmetrics.AlertWarn*; yalnız VictoriaMetrics metriği.
	Warnings []string         `json:"warnings,omitempty"`
	Events   []RuleWeekEvent  `json:"events"`
	Series   []RuleWeekSeries `json:"series"`
}

// RuleWeekSpans — SAF: denenecek aralıklar, uzundan kısaya.
func RuleWeekSpans(r chstore.AlertRule) []time.Duration {
	most := RuleSeriesMaxSpan(r)
	var out []time.Duration
	for _, d := range []time.Duration{RuleWeek, 24 * time.Hour, 6 * time.Hour, time.Hour} {
		if d <= most && !(d == time.Hour && chstore.RuleBase(r) != chstore.RuleTargetTraceQuery) {
			out = append(out, d)
		}
	}
	return out
}

// BuildRuleWeek — now 5 dakikaya hizalı olmalıdır (önbellek anahtarı da odur).
func BuildRuleWeek(ctx context.Context, rd RuleReader, hist problemHistory, sens chstore.AnomalySensitivityConfig, r chstore.AlertRule, now time.Time) (RuleWeekPreview, error) {
	out := RuleWeekPreview{Events: []RuleWeekEvent{}, Series: []RuleWeekSeries{}, To: now.UnixNano(), From: now.Add(-RuleWeek).UnixNano()}
	if chstore.RuleBase(r) == chstore.RuleBaseService && ruleService(r) == "" {
		out.Code = RuleWeekNeedsService
		return out, nil
	}
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, ruleWeekBudget)
	defer cancel()
	var last error
	for _, span := range RuleWeekSpans(r) {
		from := now.Add(-span)
		actx, stop := context.WithTimeout(ctx, ruleWeekAttempt)
		w, err := ruleWeekOnce(actx, rd, hist, sens, r, from, now, out)
		stop()
		if parent.Err() != nil {
			return out, parent.Err()
		}
		if err == nil {
			return w, nil
		}
		if last = err; RuleReadCode(err) != "too_expensive" && !errors.Is(err, vmetrics.ErrAlertTooManySeries) || ctx.Err() != nil {
			break
		}
	}
	out.Code, out.Message = RuleReadCode(last), shortErr(last)
	if errors.Is(last, vmetrics.ErrAlertTooManySeries) {
		out.Code = RuleWeekManyGroups
	}
	return out, nil
}

func ruleWeekOnce(ctx context.Context, rd RuleReader, hist problemHistory, sens chstore.AnomalySensitivityConfig, r chstore.AlertRule, from, to time.Time, out RuleWeekPreview) (RuleWeekPreview, error) {
	out.From, out.To = from.UnixNano(), to.UnixNano()
	when := chstore.RuleCondition(r)
	if when == "" && chstore.RuleBase(r) == chstore.RuleTargetVMMetric {
		return metricWeek(ctx, rd, r, from, to, out)
	}
	readFrom := from
	if when == chstore.RuleWhenNormal {
		readFrom = from.Add(-ruleNormalRead)
	}
	s, err := rd.Series(ctx, r, readFrom, to)
	if err != nil {
		return out, err
	}
	if when == chstore.RuleWhenNoData && s.Source == "span" {
		b, err := rd.CH.IngestBuckets(ctx, from.Add(-2*ruleAliveWindow), to)
		if err != nil {
			return out, err
		}
		s.Points = dropIngestGaps(s.Points, b)
	}
	var normals RuleNormals
	if when == chstore.RuleWhenNormal {
		var down RuleDowntime
		if hist != nil {
			down = ReadRuleDowntime(ctx, hist, readFrom, to)
		}
		cal, loc := ml.CalendarFor(sens)
		normals = cachedNormals(NewNormalBase(s, r, cal, loc, down.of(r)))
	}
	pts := s.Points[:0:0]
	for _, p := range s.Points {
		if p.T > from.UnixNano() {
			pts = append(pts, p)
		}
	}
	sim := SimulateRule(pts, r, normals)
	out.StepSec, out.Approx, out.Source, out.Points, out.Groups = s.StepSec, s.StepSec > 60, s.Source, len(pts), 1
	for _, p := range pts {
		switch {
		case p.Unread:
			out.Unread++
		case finite(p.V) && (when != chstore.RuleWhenNoData || hasData(r, p)):
			out.Measured++
		}
	}
	out.Few, out.Learning, out.Quiet = sim.Counts[RuleObsSkip], sim.Counts[RuleObsLearning], sim.Counts[RuleObsQuiet]
	for _, e := range sim.Events {
		out.add(e, "")
	}
	out.Code = ruleWeekCode(out, when)
	line := make([]RuleWeekPoint, len(pts))
	for i, p := range pts {
		line[i] = RuleWeekPoint{T: p.T, V: p.V, Limit: sim.Limits[i]}
		if p.Unread || !finite(p.V) || ruleUsesFloor(r) && p.N != nil && *p.N < float64(r.MinSamples) {
			line[i].V = nil
		}
	}
	out.Series = []RuleWeekSeries{{Points: thinRulePoints(line, ruleWeekPoints, ruleLooksDown(r))}}
	return out, nil
}

// ruleWeekCode — SAF: sayılar bir şey söylüyor mu.
func ruleWeekCode(w RuleWeekPreview, when string) string {
	switch {
	case w.Points == 0 || w.Unread == w.Points:
		return CondRuleUnread
	case when == chstore.RuleWhenNoData:
		return RuleWeekOK // hiç veri gelmemesi bu kuralın cevabıdır
	case w.Measured == 0:
		return RuleWeekNoData
	case when == chstore.RuleWhenNormal && w.Learning > 0 && w.Learning+w.Few+w.Unread >= w.Points:
		return RuleWeekLearning
	}
	return RuleWeekOK
}

func (w *RuleWeekPreview) add(e RuleEvent, name string) {
	w.Opened++
	w.OpenNow = w.OpenNow || e.Open
	if len(w.Events) < ruleWeekEvents {
		w.Events = append(w.Events, RuleWeekEvent{From: e.From, To: e.To, Open: e.Open, Peak: e.Peak, Name: name})
	}
}

// cachedNormals — SAF: bir saatin normali o saat boyunca aynıdır; kuralın kendi
// dönemleri geçmiş günlere aittir ve saat içinde değişmez.
func cachedNormals(nb *NormalBase) RuleNormals {
	memo := map[string]Normal{}
	return func(at time.Time, own []RuleEvent) Normal {
		k := nb.hourKey(at.Add(-time.Nanosecond))
		n, ok := memo[k]
		if !ok {
			n = nb.At(at, own)
			memo[k] = n
		}
		return n
	}
}

// metricWeek — sabit sınırlı VictoriaMetrics kuralı: her grup ayrı Problem'dir,
// karar canlıdaki gibi StepVMRule'dur.
func metricWeek(ctx context.Context, rd RuleReader, r chstore.AlertRule, from, to time.Time, out RuleWeekPreview) (RuleWeekPreview, error) {
	if !rd.VM.Available() {
		return out, ErrRuleNoSource
	}
	series, err := rd.VM.AlertRange(ctx, *r.Target, r.WindowSec, from, to, RuleSeriesStep, ruleWeekGroups)
	if err != nil {
		return out, err
	}
	out.StepSec, out.Approx, out.Source = RuleSeriesStep, true, "vm"
	if n := maxGroupsAtOnce(series); n > VMRuleMaxSeries {
		out.Code, out.Groups = RuleWeekGroups, n
		return out, nil
	}
	sim := SimulateVMRule(series, r, rd.VM.MetricLabelMap().Get(vmetrics.RoleCluster), from, to, RuleSeriesStep)
	out.Points = int(to.Sub(from)/time.Second)/RuleSeriesStep + 1
	seen := map[int64]bool{}
	order := make([]int, 0, len(series))
	for i, s := range series {
		if len(s.Points) == 0 {
			continue
		}
		order = append(order, i)
		for _, p := range s.Points {
			seen[p.T] = true
		}
		for _, e := range sim.Groups[i].Events {
			out.add(e, strings.Join(s.Group, " · "))
		}
	}
	slices.SortFunc(out.Events, func(a, b RuleWeekEvent) int { return int((a.From - b.From) / int64(time.Second)) })
	out.Measured, out.Groups = len(seen), len(order)
	if out.Code = ruleWeekCode(out, ""); len(order) == 0 {
		out.Code = RuleWeekNoData
		return out, nil
	}
	slices.SortStableFunc(order, func(a, b int) int { return sim.Groups[b].Opened - sim.Groups[a].Opened })
	for _, i := range order[:min(len(order), ruleWeekCharts)] {
		at := make(map[int64]float64, len(series[i].Points))
		for _, p := range series[i].Points {
			at[p.T] = p.V
		}
		line := make([]RuleWeekPoint, 0, out.Points)
		for t := from.Unix(); t <= to.Unix(); t += RuleSeriesStep {
			pt := RuleWeekPoint{T: t * int64(time.Second), Limit: &r.Threshold}
			if v, ok := at[t]; ok {
				pt.V = &v
			}
			line = append(line, pt)
		}
		out.Series = append(out.Series, RuleWeekSeries{Name: strings.Join(series[i].Group, " · "), Points: thinRulePoints(line, ruleWeekPoints, ruleLooksDown(r))})
	}
	return out, nil
}

// maxGroupsAtOnce — SAF: aynı anda ölçülen en çok grup.
func maxGroupsAtOnce(series []vmetrics.AlertSeries) int {
	at, most := map[int64]int{}, 0
	for _, s := range series {
		for _, p := range s.Points {
			at[p.T]++
			most = max(most, at[p.T])
		}
	}
	return most
}

// thinRulePoints — SAF: grafiğe en çok most nokta; her dilimin sınıra en yakın (en
// kötü) ölçüsü kalır, sivri uç kaybolmaz.
func thinRulePoints(in []RuleWeekPoint, most int, down bool) []RuleWeekPoint {
	if len(in) <= most {
		return in
	}
	k := (len(in) + most - 1) / most
	out := make([]RuleWeekPoint, 0, most)
	for i := 0; i < len(in); i += k {
		best := in[i]
		for _, p := range in[i+1 : min(i+k, len(in))] {
			if p.V != nil && (best.V == nil || down && *p.V < *best.V || !down && *p.V > *best.V) {
				best = p
			}
		}
		out = append(out, best)
	}
	return out
}
