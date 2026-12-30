package ml

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

// fleetVM — VictoriaMetrics'in HTTP yüzü: gerçek vmetrics.Service'e, yani
// gerçek seri tavanına ve gövde sınırına karşı koşar. Satırlar VM'in sırasıyla
// gelir (etiket adı, sonra değer; vmselect metricNameLess): `le` ve http_route,
// service_name'den önce dizilir. Son servis (bad) olaydadır.
type fleetVM struct {
	svcs   []string
	bad    string
	les    int // bucket sayısı (+Inf dahil)
	routes int
	pad    string // route adını uzatır (gövde sınırı)
	// ownErr — sürekli hatalı servisler: isteklerin %2'si, hep son route'ta.
	// errOnlyBad: 5xx serisi yalnız hatası olan servis × route'ta var.
	ownErr     map[string]bool
	errOnlyBad bool
	queries    []string
}

var svcMatcher = regexp.MustCompile(`service_name=~"((?:[^"\\]|\\.)*)"`)

func (f *fleetVM) asked(q string) []string {
	out := f.svcs
	for _, m := range svcMatcher.FindAllStringSubmatch(q, -1) {
		re := regexp.MustCompile("^(?:" + m[1] + ")$")
		out = slices.DeleteFunc(slices.Clone(out), func(s string) bool { return !re.MatchString(s) })
	}
	return out
}

// cum — 600 istek; olağan p50 ≈ 180 ms, olayda ≈ 1,8 sn. le artan dizilir.
func (f *fleetVM) cum(svc string, i int) float64 {
	from := 10
	if svc == f.bad {
		from = 100
	}
	if i == f.les-1 || i >= f.les*from/110 {
		return 600
	}
	return 0
}

// le — i'inci bucket sınırı: 0,02 sn adımla.
func (f *fleetVM) le(i int) string {
	if i == f.les-1 {
		return "+Inf"
	}
	return strconv.FormatFloat(2*float64(i+1)/float64(f.les), 'g', 6, 64)
}

func (f *fleetVM) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.FormValue("query")
	f.queries = append(f.queries, q)
	isErr := strings.Contains(q, "status_code=~")
	var rows []string
	add := func(metric map[string]string, vals ...float64) {
		m, _ := json.Marshal(metric)
		if strings.HasSuffix(r.URL.Path, "query_range") {
			start, _ := strconv.ParseFloat(r.FormValue("start"), 64)
			var pts []string
			for i := range impactWindow {
				pts = append(pts, fmt.Sprintf(`[%d,"%g"]`, int64(start)+int64(i)*60, vals[0]))
			}
			rows = append(rows, fmt.Sprintf(`{"metric":%s,"values":[%s]}`, m, strings.Join(pts, ",")))
			return
		}
		rows = append(rows, fmt.Sprintf(`{"metric":%s,"value":[1,"%g"]}`, m, vals[0]))
	}
	count := func(svc string) float64 {
		if !isErr {
			return 600
		}
		if svc == f.bad {
			return 120
		}
		if f.ownErr[svc] {
			return 12
		}
		return 0.6
	}
	svcs := f.asked(q)
	switch {
	case strings.Contains(q, ", le)"):
		idx := make([]int, f.les)
		for i := range idx {
			idx[i] = i
		}
		slices.SortFunc(idx, func(a, b int) int { return strings.Compare(f.le(a), f.le(b)) })
		for _, i := range idx {
			for _, s := range svcs {
				add(map[string]string{"le": f.le(i), "service_name": s}, f.cum(s, i))
			}
		}
	case strings.Contains(q, "http_route"):
		for rt := range f.routes {
			for _, s := range svcs {
				v := count(s) / float64(f.routes)
				if isErr { // hatanın hepsi son route'ta
					v = 0
					if rt == f.routes-1 {
						v = count(s)
					}
					if f.errOnlyBad && (v == 0 || (s != f.bad && !f.ownErr[s])) {
						continue
					}
				}
				add(map[string]string{"http_route": fmt.Sprintf("/r%02d%s", rt, f.pad), "service_name": s}, v)
			}
		}
	default:
		for _, s := range svcs {
			add(map[string]string{"service_name": s}, count(s))
		}
	}
	fmt.Fprintf(w, `{"status":"success","data":{"result":[%s]}}`, strings.Join(rows, ","))
}

func fleetFixture(t *testing.T, n, les, routes int) (*fleetVM, *TraceRED, Deps, impFam) {
	t.Helper()
	f := &fleetVM{les: les, routes: routes}
	for i := range n {
		f.svcs = append(f.svcs, fmt.Sprintf("team%02d-svc-%05d", i%40, i))
	}
	slices.Sort(f.svcs)
	f.bad = f.svcs[n-1]
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	vm := vmetrics.New()
	vm.Configure(vmetrics.Settings{Enabled: true, BaseURL: srv.URL})
	fam := impFam{pin: anomaly.REDFamilyPins()[0], fl: traceFamilyLabels{svc: "service_name", route: "http_route", status: "http_response_status_code", ok: true, at: time.Now()}}
	d := NewTraceRED()
	d.labels[fam.pin.ID] = fam.fl
	return f, d, Deps{VM: vm, Backoff: newVMBackoff()}, fam
}

func (f *fleetVM) rtBases() map[string]rtBase {
	out := map[string]rtBase{}
	for _, s := range f.svcs {
		out[s] = rtBaseOf(repeat(180, 30), repeat(200, 30))
	}
	return out
}

func fleetCfg() (chstore.MLConfig, time.Time, time.Time) {
	cfg := chstore.DefaultMLConfig()
	cfg.Enabled = true
	cfg.Detectors[detSvcErrorRate] = true
	now := time.Unix(1_800_000_030, 0)
	return cfg, now, svcImpactEnd(now, cfg.IngestLagSec)
}

func only(t *testing.T, evs []chstore.MLEvent, svc string) chstore.MLEvent {
	t.Helper()
	if len(evs) != 1 || evs[0].Service != svc {
		t.Fatalf("yalnız %s olay yazmalı: %d olay", svc, len(evs))
	}
	return evs[0]
}

// 1.400 servis × 15 bucket: yanıt süresi alarmı son servisi de görür, sorgu
// sayısı artmaz (dakika başına bir).
func TestResponseTimeReadsWholeFleet(t *testing.T) {
	f, d, deps, fam := fleetFixture(t, 1400, 15, 1)
	cfg, now, end := fleetCfg()
	w, err := d.rtMinutes(context.Background(), deps, []impFam{fam}, end, now)
	if err != nil || len(f.queries) != impactWindow {
		t.Fatalf("%d sorgu, %v", len(f.queries), err)
	}
	for m, got := range w.min {
		if len(got) != 1400 {
			t.Fatalf("dakika %d: %d servis ölçüldü", m, len(got))
		}
	}
	evs, _ := d.rtEvents(deps, w, f.rtBases(), end, cfg, "weekday", now)
	only(t, evs, f.bad)
}

// 5 dk'lık yüzdelik tabanı da bütün servislerden yazılır.
func TestResponseTimeBaseReadsWholeFleet(t *testing.T) {
	_, d, deps, fam := fleetFixture(t, 1400, 15, 1)
	_, now, end := fleetCfg()
	series := map[string]map[int64]float64{}
	if err := d.rtBaseSeries(context.Background(), deps, []impFam{fam}, end, end.Unix()-300, 300, series, now); err != nil || len(series) != 2*1400 {
		t.Fatalf("%d seri, %v", len(series), err)
	}
}

func TestErrorRateReadsWholeFleet(t *testing.T) {
	f, d, deps, fam := fleetFixture(t, 1400, 15, 1)
	cfg, now, end := fleetCfg()
	agg, err := d.impactMinutes(context.Background(), deps, []impFam{fam}, end, now)
	if err != nil || len(f.queries) != 2 {
		t.Fatalf("%d sorgu, %v", len(f.queries), err)
	}
	minute, base := map[string]map[int64]float64{}, map[string][]float64{}
	agg.emit(minute)
	for _, s := range f.svcs {
		base[chstore.MLSeriesKey(s, tracePart(svcRoute, svcMeasureRatio))] = repeat(0.001, 30)
		base[chstore.MLSeriesKey(s, tracePart(svcRoute, svcMeasureCount))] = repeat(10, 30)
	}
	only(t, d.svcImpactEvents(deps, minute, base, end, cfg, "weekday", now), f.bad)
}

// Tek cevaba sığmayan filo (1.400 × 40 = 56.000 seri) servislere bölünür, tam okunur.
func TestResponseTimeSplitsLargeAnswer(t *testing.T) {
	f, d, deps, fam := fleetFixture(t, 1400, 40, 1)
	_, now, end := fleetCfg()
	d.setSvcNames(fam.idx, f.svcs)
	w, err := d.rtMinutes(context.Background(), deps, []impFam{fam}, end, now)
	if err != nil {
		t.Fatal(err)
	}
	for m, got := range w.min {
		if len(got) != 1400 {
			t.Fatalf("dakika %d: %d servis", m, len(got))
		}
	}
	if len(f.queries) != 1+2*impactWindow { // sığmayan ilk deneme + dakika başına iki parça
		t.Fatalf("%d sorgu", len(f.queries))
	}
}

// Sığmayan ve bölünemeyen cevap: "ölçülemedi" notu, backoff yok, açık koşu
// kapanmaz; iki alarmda da.
func TestCutAnswerIsUnmeasured(t *testing.T) {
	ctx := context.Background()
	cfg, now, end := fleetCfg()
	held := func(d *TraceRED, det, svc string) {
		t.Helper()
		tr, tick := newTracker(), 5*time.Minute
		ev := chstore.MLEvent{ID: chstore.MLEventID(det, svc, ""), Detector: det, Service: svc, Evidence: `{"redFamily":"http"}`}
		_, ev.ID = tr.observe(ev, now, tick)
		tr.setEvent(ev)
		for i := range episodeCloseMisses + 1 {
			if closed, _ := tr.closeStale(now.Add(time.Duration(i+1)*tick), tickCoverage{runBlind: d.runBlind}); len(closed) != 0 {
				t.Fatalf("%s: ölçülemeyen koşu kapandı", det)
			}
		}
		if note := d.Unmeasured()[det]; !strings.HasPrefix(note, "ölçülemedi: ") || !strings.Contains(note, "narrow the query") {
			t.Fatalf("%s notu: %q", det, note)
		}
	}

	f, d, deps, fam := fleetFixture(t, 1400, 40, 1) // ad listesi yok → bölünemez
	base := map[string][]float64{}
	for _, m := range rtMeasures {
		base[chstore.MLSeriesKey(f.bad, tracePart(svcRoute, m.part))] = repeat(180, 30)
	}
	if evs := d.rtTick(ctx, deps, []impFam{fam}, base, nil, end, cfg, "weekday", now, nil); len(evs) != 0 {
		t.Fatalf("kesik cevaptan olay: %+v", evs)
	}
	held(d, detSvcResponseTime, f.bad)
	n := len(f.queries)
	d.rtTick(ctx, deps, []impFam{fam}, base, nil, end, cfg, "weekday", now, nil)
	if len(f.queries) != n+1 {
		t.Fatalf("sığmama backoff başlatmamalı: %d → %d", n, len(f.queries))
	}

	f, d, deps, fam = fleetFixture(t, svcSeriesCap+1, 1, 1)
	_, err := d.impactMinutes(ctx, deps, []impFam{fam}, end, now)
	d.setImpBlind(err != nil)
	d.setImpactNote(err)
	held(d, detSvcErrorRate, f.bad)
}

// readBase — Tick'in aile adımı: servis tabanı + işlem düzeyine giden satır sayısı.
func readBase(t *testing.T, deps Deps, fam impFam) (map[string]map[int64]float64, map[string]int) {
	t.Helper()
	cfg, now, end := fleetCfg()
	cq, eq, _ := traceQueries(fam.pin, fam.fl.svc, fam.fl.route, fam.fl.status, 300)
	agg, read, routeRows := newSvcAgg(), svcBaseReads{}, map[string]int{}
	if _, err := runFamilyQueries(context.Background(), deps, fam.pin, []famMeasureQuery{{cq, "count"}, {eq, "err"}}, end, now,
		func(q famMeasureQuery, rows []chstore.SpanMetricSeries) { routeRows[q.measure] = len(rows) }, read); err != nil {
		t.Fatal(err)
	}
	if err := read.addTo(context.Background(), deps, fam, agg, end, 0, cfg, now); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[int64]float64{}
	agg.emit(out)
	return out, routeRows
}

// Servis tabanı bütün route'ları sayar; işlem düzeyi dedektörler bugünkü gibi
// ilk 1.000 satırı görür. Sığmayan cevapta servis toplamı ayrıca sorulur.
func TestErrorBaseCountsEveryRoute(t *testing.T) {
	for _, c := range []struct{ routes, queries int }{{5, 2}, {30, 4}} {
		f, _, deps, fam := fleetFixture(t, 1400, 1, c.routes)
		series, routeRows := readBase(t, deps, fam)
		if len(f.queries) != c.queries || routeRows["count"] != 1000 || routeRows["err"] != 1000 {
			t.Fatalf("%d route: %d sorgu, işlem düzeyi satırları %v", c.routes, len(f.queries), routeRows)
		}
		if len(series) != 2*1400 {
			t.Fatalf("%d route: %d seri", c.routes, len(series))
		}
		for svc, want := range map[string]float64{f.bad: 0.2, f.svcs[0]: 0.001} {
			n := series[chstore.MLSeriesKey(svc, tracePart(svcRoute, svcMeasureCount))][0]
			r := series[chstore.MLSeriesKey(svc, tracePart(svcRoute, svcMeasureRatio))][0]
			if math.Abs(n-600) > 1e-6 || math.Abs(r-want) > 1e-9 {
				t.Errorf("%d route, %s: istek %v oran %v, beklenen 600 ve %v", c.routes, svc, n, r, want)
			}
		}
	}
}

// fakeTraceStore — tikin ClickHouse yüzü: ayar işareti ve taban süzgeci gerçek
// kuralla (parça, Since) çalışır; eski örnekler oldAt'ta yazılmıştır.
type fakeTraceStore struct {
	marks map[string]time.Time
	old   chstore.MLBaselineSeries
	oldAt time.Time
	rows  []chstore.MLSeriesRow
}

func (s *fakeTraceStore) InsertMLSeries(_ context.Context, rows []chstore.MLSeriesRow) error {
	s.rows = append(s.rows, rows...)
	return nil
}

func (s *fakeTraceStore) MLSeriesRecent(context.Context, string, []string, string, string, time.Time, int) (map[string][]chstore.MLPoint, error) {
	return nil, nil
}

func (s *fakeTraceStore) MLBaseline(_ context.Context, req chstore.MLBaselineRequest) (chstore.MLBaselineSeries, error) {
	out := chstore.MLBaselineSeries{}
	for k, xs := range s.old {
		_, part, _ := strings.Cut(k, "\x00")
		if !slices.ContainsFunc(req.Fresh, func(f chstore.MLFreshParts) bool {
			return slices.Contains(f.Parts, part) && s.oldAt.Before(f.Since)
		}) {
			out[k] = xs
		}
	}
	return out, nil
}

func (s *fakeTraceStore) MLEpisodeCounts(context.Context, string, time.Time) (map[string]int, error) {
	return nil, nil
}

func (s *fakeTraceStore) MLFullSince(_ context.Context, key string, first time.Time) (time.Time, error) {
	if at, ok := s.marks[key]; ok {
		return at, nil
	}
	s.marks[key] = first
	return first, nil
}

func (s *fakeTraceStore) AnomalySensitivityForDetectors() chstore.AnomalySensitivityConfig {
	return chstore.DefaultAnomalySensitivity()
}

// tickFixture — yalnız HTTP ailesi keşfedilmiş kurulum; eski taban ratio(svc).
func tickFixture(t *testing.T, n, routes int, ratio func(string) float64) (*fleetVM, *TraceRED, Deps, *fakeTraceStore) {
	t.Helper()
	f, d, deps, fam := fleetFixture(t, n, 15, routes)
	for _, pin := range anomaly.REDFamilyPins() {
		if pin.ID != fam.pin.ID {
			d.labels[pin.ID] = traceFamilyLabels{at: time.Now()}
		}
	}
	st := &fakeTraceStore{marks: map[string]time.Time{}, old: chstore.MLBaselineSeries{}, oldAt: time.Unix(1_799_900_000, 0)}
	for _, s := range f.svcs {
		st.old[chstore.MLSeriesKey(s, tracePart(svcRoute, svcMeasureCount))] = repeat(2, 30)
		st.old[chstore.MLSeriesKey(s, tracePart(svcRoute, svcMeasureRatio))] = repeat(ratio(s), 30)
	}
	return f, d, deps, st
}

func svcErrEvents(evs []chstore.MLEvent) (out []chstore.MLEvent) {
	for _, e := range evs {
		if e.Detector == detSvcErrorRate {
			out = append(out, e)
		}
	}
	return out
}

// Sürüm geçişi: eski err cevabı kesildiyse sürekli %2 hatalı servisin tabanı 0
// yazılmıştır. İlk tam ölçüm bunlardan olay açmaz: taban yeniden başlar, not
// düşer, açık koşu tutulur. Err cevabı kesilmediyse taban korunur ve gerçek
// sıçrama ilk tikte yakalanır (count kesik olsa da).
func TestErrorRateTransition(t *testing.T) {
	cfg, now, _ := fleetCfg()
	cfg.Detectors[detSvcResponseTime] = true
	setup := func(n int, errOnlyBad bool, old float64) (*fleetVM, *TraceRED, Deps, *fakeTraceStore) {
		f, d, deps, st := tickFixture(t, n, 3, func(string) float64 { return old })
		f.errOnlyBad, f.ownErr = errOnlyBad, map[string]bool{}
		for i := 0; i < len(f.svcs)-1; i += 10 {
			f.ownErr[f.svcs[i]] = true
		}
		return f, d, deps, st
	}
	open := chstore.MLEvent{Detector: detSvcErrorRate, Evidence: `{"redFamily":"http"}`}

	_, d, deps, st := setup(1374, false, 0)
	evs, err := d.tick(context.Background(), deps, st, cfg, now)
	if n := len(svcErrEvents(evs)); err != nil || n != 0 {
		t.Fatalf("geçiş: %d olay, %v", n, err)
	}
	if note := d.Unmeasured()[detSvcErrorRate]; !strings.HasPrefix(note, "ölçülemedi: taban oluşuyor") || !d.runBlind(open) {
		t.Fatalf("geçiş sessizliği görünmeli, açık koşu tutulmalı: %q", note)
	}
	if !d.runBlind(chstore.MLEvent{Detector: detSvcResponseTime, Evidence: `{"redFamily":"http"}`}) {
		t.Fatal("yanıt süresinin açık koşusu da taban oluşurken tutulmalı")
	}
	if since := st.marks[chstore.MLSvcErrFullSinceKey]; !since.After(st.oldAt) {
		t.Fatalf("işaret: %v", since)
	}

	// Karşı örnek: sıfırlama olmasaydı aynı ölçüm toplu yanlış alarm açardı.
	_, d, deps, st = setup(1374, false, 0)
	st.marks[chstore.MLSvcErrFullSinceKey] = time.Unix(1, 0)
	if evs, _ = d.tick(context.Background(), deps, st, cfg, now); len(svcErrEvents(evs)) < 50 {
		t.Fatalf("düzenek dalgayı üretmiyor: %d olay", len(svcErrEvents(evs)))
	}

	// Yalnız count kesik: servisin tabanı başka aileden (0) yazılmış olabilir.
	_, d, deps, st = setup(1374, true, 0)
	if evs, err = d.tick(context.Background(), deps, st, cfg, now); err != nil || len(svcErrEvents(evs)) != 0 {
		t.Fatalf("count kesikken geçiş: %d olay, %v", len(svcErrEvents(evs)), err)
	}

	// İki cevap da 1.000'in altında: taban korunur, gerçek sıçrama ilk tikte görülür.
	f, d, deps, st := setup(300, true, 0.02)
	evs, err = d.tick(context.Background(), deps, st, cfg, now)
	if err != nil {
		t.Fatal(err)
	}
	only(t, svcErrEvents(evs), f.bad)
	if since := st.marks[chstore.MLSvcErrFullSinceKey]; since.Unix() != 1 {
		t.Fatalf("güvenilir taban sıfırlanmamalı: %v", since)
	}
}

// Tek ailenin servis × route cevabı 8 MiB'ı aşınca servis düzeyi alarmlar sürer,
// taban servis toplamından yazılır; uç nokta dedektörleri bugünkü gibi ölçülemez.
func TestTickSurvivesRouteBodyLimit(t *testing.T) {
	cfg, now, _ := fleetCfg()
	for _, det := range []string{detSvcResponseTime, detEndpointImpact, detEndpointTail, detOpErrorRate} {
		cfg.Detectors[det] = true
	}
	f, d, deps, st := tickFixture(t, 1374, 40, func(string) float64 { return 0.001 })
	f.pad = strings.Repeat("/uzun-yol", 12)
	st.marks[chstore.MLSvcErrFullSinceKey], st.marks[chstore.MLSvcRTFullSinceKey] = time.Unix(1, 0), time.Unix(1, 0)
	for _, s := range f.svcs {
		for _, m := range rtMeasures {
			st.old[chstore.MLSeriesKey(s, tracePart(svcRoute, m.part))] = repeat(180, 30)
		}
	}
	deps.meter = newTickMeter()
	evs, err := d.tick(context.Background(), deps, st, cfg, now)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, e := range evs {
		got[e.Detector+" "+e.Service]++
	}
	if len(got) != 2 || got[detSvcErrorRate+" "+f.bad] != 1 || got[detSvcResponseTime+" "+f.bad] != 1 {
		t.Fatalf("olaylar: %v", got)
	}
	if len(st.rows) != 4*1374 {
		t.Fatalf("%d taban satırı", len(st.rows))
	}
	// route count + 2 servis toplamı + 5 dk bucket + 2 aralık + 5 dakika bucket
	if len(f.queries) != 1+2+1+2+impactWindow {
		t.Fatalf("%d sorgu: %v", len(f.queries), f.queries)
	}
	notes := d.Unmeasured()
	if notes[detSvcErrorRate] != "" || notes[detSvcResponseTime] != "" {
		t.Fatalf("servis alarmları ölçüldü: %v", notes)
	}
	for _, det := range []string{detOpErrorRate, detEndpointImpact, detEndpointTail} {
		if !strings.Contains(notes[det], "narrow the query") || !d.runBlind(chstore.MLEvent{Detector: det, Evidence: `{"redFamily":"http"}`}) {
			t.Fatalf("%s ölçülemedi görünmeli, koşusu tutulmalı: %q", det, notes[det])
		}
	}
	if deps.meter.judgedSeries() == 0 {
		t.Fatal("ölçülen tik kör aile sayılmamalı")
	}
}
