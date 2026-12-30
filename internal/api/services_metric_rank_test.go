package api

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

// rankSeries — anlık sonuç serisi: değer + etiket çiftleri.
func rankSeries(v float64, kv ...string) chstore.SpanMetricSeries {
	var gk []string
	for i := 0; i+1 < len(kv); i += 2 {
		gk = append(gk, kv[i]+`="`+kv[i+1]+`"`)
	}
	return chstore.SpanMetricSeries{GroupKey: gk, Points: []chstore.SpanMetricPoint{{Value: v}}}
}

func f64(v float64) *float64 { return &v }

// TestServicesMetricRankQueryFleet — filo geneli: servis seçicisi yok, durum
// sınıfı ilk etiket kazanacak sırada, gecikme yalnız avg/p99 sütununda.
func TestServicesMetricRankQueryFleet(t *testing.T) {
	f, _ := redFamilyByID(redFamilyHTTPLegacy)
	q := servicesMetricRankQuery(f, "service_name", "", 3600, "errorRate", false)
	if strings.Contains(q, `service_name=`) || strings.Contains(q, `service_name=~`) {
		t.Fatalf("servis seçicisi olmamalı: %s", q)
	}
	if !strings.HasPrefix(q, "sum by (service_name, cm_s) (") || strings.Contains(q, "cm_k") {
		t.Fatalf("hata sütunu yalnız sayı sınıfı: %s", q)
	}
	// İlk etiket (http_status_code) EN DIŞTA uygulanır → kazanır.
	if i1, i2 := strings.LastIndex(q, `"http_status_code"`), strings.LastIndex(q, `"http_response_status_code"`); i1 < i2 {
		t.Errorf("ilk durum etiketi en dışta olmalı: %s", q)
	}
	if !strings.Contains(q, `http_route!~`) {
		t.Error("tesisat rotaları varsayılan dışlanmalı")
	}
	if q2 := servicesMetricRankQuery(f, "service_name", "", 3600, "errorRate", true); strings.Contains(q2, "http_route!~") {
		t.Error("infra=1 dışlamayı kaldırmalı")
	}
	if p := servicesMetricRankQuery(f, "service_name", `deployment_environment="prod"`, 3600, "p99", false); !strings.Contains(p, `"cm_k", "p"`) || !strings.Contains(p, `deployment_environment="prod"`) {
		t.Errorf("p99 etiketli gecikme + env kapsamı: %s", p)
	}
}

// TestServicesMetricRankFold — sınıflar → istek, hata oranı (durum yoksa nil), gecikme.
func TestServicesMetricRankFold(t *testing.T) {
	f, _ := redFamilyByID(redFamilyHTTP)
	ser := []chstore.SpanMetricSeries{
		rankSeries(90, "service_name", "svc-a", "cm_s", "ok"),
		rankSeries(10, "service_name", "svc-a", "cm_s", "e"),
		rankSeries(50, "service_name", "svc-b"), // durum etiketi yok
		rankSeries(250, "service_name", "svc-a", "cm_k", "p"),
		rankSeries(0, "service_name", "svc-c", "cm_s", "ok"), // istek yok → dışarıda
	}
	er := servicesMetricRankFold(f, "service_name", "errorRate", ser)
	if a := er["svc-a"]; a.Source != redFamilyHTTP || a.Requests != 100 || a.Value == nil || *a.Value != 10 {
		t.Errorf("svc-a: %+v", a)
	}
	if b := er["svc-b"]; b.Requests != 50 || b.Value != nil {
		t.Errorf("svc-b durum etiketsiz hata oranı nil olmalı: %+v", b)
	}
	if _, ok := er["svc-c"]; ok {
		t.Error("istek 0 servis girmemeli")
	}
	if p := servicesMetricRankFold(f, "service_name", "p99", ser); p["svc-a"].Value == nil || *p["svc-a"].Value != 250 || p["svc-b"].Value != nil {
		t.Errorf("p99: %+v", p)
	}
	if n := servicesMetricRankFold(f, "service_name", "spanCount", ser); *n["svc-b"].Value != 50 {
		t.Errorf("istek: %+v", n)
	}
}

// TestServicesMetricRankMerge — tek eksen: metrik değeri varsa o, yoksa span
// değeri (burada 0); eşitlikte evren sırası; evren dışı metrik servisi yok.
func TestServicesMetricRankMerge(t *testing.T) {
	uni := []chstore.ServiceSummary{{Name: "s1"}, {Name: "s2"}, {Name: "s3"}, {Name: "s4"}, {Name: "s5"}}
	rank := map[string]serviceMetricRankEntry{
		"s2":    {Value: f64(5)},
		"s4":    {Value: f64(50)},
		"s5":    {Value: f64(5)},
		"s3":    {Value: nil}, // ölçülemiyor → span değeri (0)
		"other": {Value: f64(999)},
	}
	names := func(rows []chstore.ServiceSummary) string {
		var out []string
		for _, r := range rows {
			out = append(out, r.Name)
		}
		return strings.Join(out, ",")
	}
	got, n := servicesMetricRankMerge(uni, rank, "spanCount", "desc")
	if names(got) != "s4,s2,s5,s1,s3" || n != 3 {
		t.Errorf("desc: %s n=%d", names(got), n)
	}
	got, _ = servicesMetricRankMerge(uni, rank, "spanCount", "asc")
	if names(got) != "s1,s3,s2,s5,s4" {
		t.Errorf("asc (tek eksen, küçük değer önde): %s", names(got))
	}
	if uni[0].Name != "s1" || uni[3].Name != "s4" {
		t.Error("evren yerinde değişmemeli")
	}
	page, more := servicesMetricRankPage(got, 2, 2)
	if names(page) != "s2,s5" || !more {
		t.Errorf("sayfa: %s %v", names(page), more)
	}
	if page, more = servicesMetricRankPage(got, 4, 2); names(page) != "s4" || more {
		t.Errorf("son sayfa: %s %v", names(page), more)
	}
	if page, more = servicesMetricRankPage(got, 9, 2); len(page) != 0 || more {
		t.Error("taşan offset boş")
	}
}

// TestServicesMetricRankKey — anahtar TÜM girdileri taşır (v0.5.187).
func TestServicesMetricRankKey(t *testing.T) {
	to := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	from := to.Add(-time.Hour)
	lm := vmetrics.LabelMap{Service: "service_name"}
	base := servicesMetricRankKey("p99", "prod", "cl-a", from, to, lm, false)
	variants := []string{
		servicesMetricRankKey("avg", "prod", "cl-a", from, to, lm, false),
		servicesMetricRankKey("p99", "stage", "cl-a", from, to, lm, false),
		servicesMetricRankKey("p99", "prod", "cl-b", from, to, lm, false),
		servicesMetricRankKey("p99", "prod", "cl-a", from.Add(-time.Hour), to, lm, false),
		servicesMetricRankKey("p99", "prod", "cl-a", from, to, vmetrics.LabelMap{Service: "svc"}, false),
		servicesMetricRankKey("p99", "prod", "cl-a", from, to, vmetrics.LabelMap{Service: "service_name", Env: "env"}, false),
		servicesMetricRankKey("p99", "prod", "cl-a", from, to, lm, true),
	}
	for i, v := range variants {
		if v == base {
			t.Errorf("varyant %d anahtarı değiştirmedi", i)
		}
	}
	if servicesMetricRankKey("p99", "prod", "cl-a", from, to, lm, false) != base {
		t.Error("aynı girdi aynı anahtar")
	}
}

func TestServicesMetricRankEligible(t *testing.T) {
	if ok, _ := servicesMetricRankEligible("p99", time.Hour); !ok {
		t.Error("p99 1 sa uygun")
	}
	if ok, why := servicesMetricRankEligible("errorRate", 25*time.Hour); ok || why == "" {
		t.Error("24 sa üstü geri düşer, nedenle")
	}
	if ok, why := servicesMetricRankEligible("apdex", time.Hour); ok || why != "" {
		t.Error("metrik dışı sütun sessizce span")
	}
}

// rankReader — aile başına sabit filo sonucu; failID ailesi hata döner.
type rankReader struct {
	famReader
	byFam  map[string][]chstore.SpanMetricSeries
	failID string
	mu     sync.Mutex
	n      int
}

func (r *rankReader) QueryPromQLInstant(_ context.Context, q string, _ time.Time) ([]chstore.SpanMetricSeries, error) {
	r.mu.Lock()
	r.n++
	r.mu.Unlock()
	for _, f := range redFamilies {
		hit := strings.Contains(q, f.VMBase) || (f.ID == redFamilyHTTP && strings.Contains(q, "http_server_request_duration_seconds_count"))
		if !hit {
			continue
		}
		if f.ID == r.failID {
			return nil, errors.New("timeout")
		}
		return r.byFam[f.ID], nil
	}
	return nil, nil
}

// TestServicesMetricRankBuild — aile başına TEK sorgu; servis ilk istek veren
// ailede kalır; bir aile okunamazsa kısmi sıra YOK (hata + not).
func TestServicesMetricRankBuild(t *testing.T) {
	to := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	from := to.Add(-time.Hour)
	rd := &rankReader{byFam: map[string][]chstore.SpanMetricSeries{
		redFamilyHTTP:        {rankSeries(100, "service_name", "svc-a", "cm_s", "ok")},
		redFamilySpanMetrics: {rankSeries(7, "service_name", "svc-a", "cm_s", "ok"), rankSeries(3, "service_name", "svc-b", "cm_s", "e")},
	}}
	s := &Server{}
	res, notes, err := s.buildServicesMetricRanking(context.Background(), rd, "spanCount", "", "", from, to, false)
	if err != nil || len(notes) != 0 {
		t.Fatalf("err=%v notes=%v", err, notes)
	}
	if res.Queries != len(redFamilies) || rd.n != len(redFamilies) {
		t.Errorf("aile başına 1 sorgu: %d / %d", res.Queries, rd.n)
	}
	if a := res.Services["svc-a"]; a.Source != redFamilyHTTP || *a.Value != 100 {
		t.Errorf("öncelik (uygulama histogramı > connector, toplanmaz): %+v", a)
	}
	if b := res.Services["svc-b"]; b.Source != redFamilySpanMetrics {
		t.Errorf("svc-b: %+v", b)
	}
	rd.failID = redFamilyGRPCStable
	if _, notes, err = s.buildServicesMetricRanking(context.Background(), rd, "spanCount", "", "", from, to, false); err == nil || len(notes) != 1 {
		t.Errorf("kısmi okuma hata olmalı: %v %v", err, notes)
	}
}

// fleetRankReader — 1.400 servis; düz okuma 1.000 seride sessizce keser.
type fleetRankReader struct {
	rankReader
	limit int // 0 = çağıranın tavanı
}

func (r *fleetRankReader) QueryPromQLInstant(ctx context.Context, q string, at time.Time) ([]chstore.SpanMetricSeries, error) {
	rows, err := r.rankReader.QueryPromQLInstant(ctx, q, at)
	return rows[:min(len(rows), 1000)], err
}

func (r *fleetRankReader) QueryPromQLInstantUpTo(ctx context.Context, q string, at time.Time, maxSeries int) ([]chstore.SpanMetricSeries, bool, error) {
	if r.limit > 0 {
		maxSeries = r.limit
	}
	rows, err := r.rankReader.QueryPromQLInstant(ctx, q, at)
	n := min(len(rows), maxSeries)
	return rows[:n], n < len(rows), err
}

// TestServicesMetricRankWholeFleet — v1.0.29: 1.000. seriden sonraki servisler
// metrik değeriyle sıralanır; sığmayan cevapta kısmi sıra yapılmaz.
func TestServicesMetricRankWholeFleet(t *testing.T) {
	to := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	rows := make([]chstore.SpanMetricSeries, 1400)
	for i := range rows {
		rows[i] = rankSeries(float64(i+1), "service_name", fmt.Sprintf("svc-%04d", i), "cm_s", "ok")
	}
	rd := &fleetRankReader{rankReader: rankReader{byFam: map[string][]chstore.SpanMetricSeries{redFamilyHTTP: rows}}}
	s := &Server{}
	res, _, err := s.buildServicesMetricRanking(context.Background(), rd, "spanCount", "", "", to.Add(-time.Hour), to, false)
	if err != nil || len(res.Services) != 1400 {
		t.Fatalf("servis=%d err=%v", len(res.Services), err)
	}
	rd.limit = 1200
	if _, notes, err := s.buildServicesMetricRanking(context.Background(), rd, "spanCount", "", "", to.Add(-time.Hour), to, false); err == nil || len(notes) == 0 {
		t.Errorf("kesik cevap kısmi sıra olmamalı: %v %v", err, notes)
	}
}

// TestServicesMetricRankMergeSingleAxis — v0.10.2631, operatör bildirimi:
// Services listesinde "spans" sütununa göre sıralama bozuk görünüyordu.
// Metrik değeri olan servisler değerine bakılmadan hep öndeydi; hücre ise
// metrik yoksa span değerini gösterdiği için sütun …97, 85, 7065, 4348…
// diye iniyordu. Sıra artık gösterilen değerle TEK eksende: her sütunda ve
// iki yönde gösterilen değer tekdüze olmalı.
func TestServicesMetricRankMergeSingleAxis(t *testing.T) {
	uni := []chstore.ServiceSummary{ // evren: span sayısına göre azalan
		{Name: "span-big", SpanCount: 7065, ErrorRate: 1, AvgMs: 40, P99Ms: 900},
		{Name: "both-a", SpanCount: 4000, ErrorRate: 9, AvgMs: 5, P99Ms: 50},
		{Name: "span-mid", SpanCount: 1598, ErrorRate: 30, AvgMs: 300, P99Ms: 100},
		{Name: "both-b", SpanCount: 20, ErrorRate: 0, AvgMs: 1, P99Ms: 2},
		{Name: "both-nil", SpanCount: 10, ErrorRate: 4, AvgMs: 7, P99Ms: 70},
	}
	cases := []struct {
		col  string
		rank map[string]serviceMetricRankEntry
		desc string
	}{
		{"spanCount", map[string]serviceMetricRankEntry{"both-a": {Value: f64(97)}, "both-b": {Value: f64(3197)}, "both-nil": {}},
			"span-big,both-b,span-mid,both-a,both-nil"},
		{"errorRate", map[string]serviceMetricRankEntry{"both-a": {Value: f64(2)}, "both-b": {Value: f64(50)}, "both-nil": {}},
			"both-b,span-mid,both-nil,both-a,span-big"},
		{"avg", map[string]serviceMetricRankEntry{"both-a": {Value: f64(120)}, "both-b": {Value: f64(20)}},
			"span-mid,both-a,span-big,both-b,both-nil"},
		{"p99", map[string]serviceMetricRankEntry{"both-a": {Value: f64(1000)}, "both-b": {Value: f64(80)}},
			"both-a,span-big,span-mid,both-b,both-nil"},
	}
	shown := func(s chstore.ServiceSummary, col string, rank map[string]serviceMetricRankEntry) float64 {
		if e, ok := rank[s.Name]; ok && e.Value != nil {
			return *e.Value
		}
		return servicesMetricRankSpanValue(s, col)
	}
	for _, c := range cases {
		got, n := servicesMetricRankMerge(uni, c.rank, c.col, "desc")
		var names []string
		for i, r := range got {
			names = append(names, r.Name)
			if i > 0 && shown(got[i-1], c.col, c.rank) < shown(r, c.col, c.rank) {
				t.Errorf("%s desc: gösterilen değer tekdüze değil (%s → %s)", c.col, got[i-1].Name, r.Name)
			}
		}
		if strings.Join(names, ",") != c.desc || n != 2 {
			t.Errorf("%s desc: %s n=%d", c.col, strings.Join(names, ","), n)
		}
		asc, _ := servicesMetricRankMerge(uni, c.rank, c.col, "asc")
		for i := 1; i < len(asc); i++ {
			if shown(asc[i-1], c.col, c.rank) > shown(asc[i], c.col, c.rank) {
				t.Errorf("%s asc: gösterilen değer tekdüze değil (%s → %s)", c.col, asc[i-1].Name, asc[i].Name)
			}
		}
	}
}
