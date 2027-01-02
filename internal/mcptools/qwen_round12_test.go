package mcptools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

var r12Now = time.Date(2027, 1, 2, 7, 15, 0, 0, time.UTC)

func has(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("%q yok:\n%s", w, got)
		}
	}
}

// Kayıttaki değer ile şu anki ölçüm ayrı alanlarda; ölçülmeyen öyle yazar.
func TestProblemChatRowsSeparateRecordFromNow(t *testing.T) {
	start := r12Now.Add(-200 * time.Minute).UnixNano()
	rows := []chstore.Problem{
		{ID: "a", Service: "orders", Metric: "error_rate", Value: 23.4, Threshold: 15, Status: "open", StartedAt: start},
		{ID: "b", Service: "cart", Metric: "http_p99_ms", Value: 7400, Threshold: 3000, Status: "open", StartedAt: start},
		{ID: "c", Service: "stock", Metric: "error_rate", Value: 23.4, Threshold: 15, Status: "open", StartedAt: start},
	}
	vals := map[string]chstore.ProblemNow{
		"a": {Value: 7.8, HasData: true, From: r12Now.Add(-10 * time.Minute), To: r12Now},
		"c": {From: r12Now.Add(-10 * time.Minute), To: r12Now},
	}
	out := problemChatRows(rows, vals, r12Now)
	has(t, out[0]["recorded_value"].(string), "%23.40", "%15.00")
	has(t, out[0]["current_value"].(string), "şu an %7.80", "2027-01-02T07:05Z – 2027-01-02T07:15Z", "eşiğin altında")
	if out[0]["open_for"] != "3 sa 20 dk" || out[0]["started"] != "2027-01-02T03:55Z" {
		t.Errorf("süre: %v %v", out[0]["open_for"], out[0]["started"])
	}
	if out[1]["current_value"] != ProblemNotMeasuredTR {
		t.Errorf("ölçülmeyen satır: %v", out[1]["current_value"])
	}
	has(t, out[2]["current_value"].(string), "veri gelmiyor", "düzeldi denemez")
	b, err := json.Marshal(out[0])
	if err != nil {
		t.Fatal(err)
	}
	var back chstore.Problem
	if err := json.Unmarshal(b, &back); err != nil || back.StartedAt != start || back.Value != 23.4 || back.Service != "orders" {
		t.Errorf("satırın kendi alanları bozuldu: %v %+v", err, back)
	}
	if n := problemChatNote(chstore.Problem{Status: "resolved", StartedAt: start}, chstore.ProblemNow{}, false, r12Now); n["current_value"] != nil || n["open_for"] != nil {
		t.Errorf("çözülmüş Problem'de şu an yazılmaz: %v", n)
	}
}

func TestProblemClockPastQuestion(t *testing.T) {
	if _, live := problemClock(context.Background()); !live {
		t.Error("çıpasız soru bugünedir")
	}
	if _, live := problemClock(WithAnchor(context.Background(), time.Now().Add(-12*time.Hour))); live {
		t.Error("geçmiş pencerede şu an ölçülmez")
	}
}

// "over 10 min" kural penceresidir; satır gerçek başlangıcı ve süreyi taşır.
func TestMessagingProblemCarriesStart(t *testing.T) {
	p := chstore.Problem{Service: "orders", Metric: "mq_consume_p99_ms", RuleName: "MQ consume P99 over 10 min", StartedAt: r12Now.Add(-26 * time.Hour).UnixNano()}
	has(t, messagingProblemsTR([]chstore.Problem{p}, false, r12Now), "kuralı (başladı 2027-01-01T05:15Z, 1 gün 2 sa açık)", "Problem'in süresi DEĞİLDİR")
}

func TestSLOForecastExhausted(t *testing.T) {
	fc := &chstore.SLOForecast{BurnRate: 12, BurnWindowSec: 3600, WillBreachWithin24h: true}
	chat := sloForecastFields(fc, &chstore.SLOStatus{}, true)
	if chat["will_breach_within_24h"] != false || chat["budget_exhausted"] != true {
		t.Errorf("biten bütçe: %v", chat)
	}
	has(t, chat["verdict"].(string), "BİTMİŞ", "zaten ihlalde", "son 1 sa")
	ext := sloForecastFields(fc, nil, false)
	if ext["will_breach_within_24h"] != true || ext["budget_exhausted"] != true || ext["verdict"] != nil {
		t.Errorf("dış sözleşme: %v", ext)
	}
	live := sloForecastFields(&chstore.SLOForecast{BurnRate: 3, BurnWindowSec: 3600, BudgetRemaining: 0.1, HoursToExhaust: 20, WillBreachWithin24h: true}, nil, true)
	if live["will_breach_within_24h"] != true || live["budget_exhausted"] != false {
		t.Errorf("süren bütçe: %v", live)
	}
	safe := sloForecastFields(&chstore.SLOForecast{BurnRate: 0.4, BurnWindowSec: 3600, SafeBurn: true}, nil, true)
	has(t, safe["verdict"].(string), "BİTMİŞ")
	if ok := sloForecastFields(&chstore.SLOForecast{BurnWindowSec: 3600, SafeBurn: true}, &chstore.SLOStatus{Healthy: true}, true); ok["budget_exhausted"] != false {
		t.Errorf("hedefi tutan SLO ihlalde sayıldı: %v", ok)
	}
}

func TestDBLatencyVerdict(t *testing.T) {
	st := func(p95 float64, calls uint64) *chstore.DBWindowStat {
		return &chstore.DBWindowStat{Calls: calls, P95Ms: p95}
	}
	for name, c := range map[string]struct {
		cur        float64
		prior, day *chstore.DBWindowStat
		code       string
		want       []string
	}{
		"küçük artış, dün daha yüksek": {330, st(299, 5000), st(384, 5000), DBLatNormal, []string{"299,0 → 330,0", "384,0 → 330,0", "dün aynı saatin altında", "yavaşlama denemez"}},
		"artış ama dün de böyle":       {600, st(300, 5000), st(590, 5000), DBLatHigher, []string{"belirgin yüksek", "ters düşüyor"}},
		"iki döneme göre de yüksek":    {900, st(300, 5000), st(310, 5000), DBLatHigher, []string{"belirgin yüksek"}},
		"hızlandı":                     {100, st(300, 5000), st(310, 5000), DBLatLower, []string{"belirgin düşük"}},
		"milisaniyenin altında":        {0.9, st(0.5, 5000), st(0.5, 5000), DBLatNormal, []string{"0,5 → 0,9", "belirgin sayılmaz"}},
		"çağrı az":                     {900, st(300, 20), nil, DBLatNoCompare, []string{"kıyaslanamadı"}},
	} {
		code, line := dbLatencyVerdict(&chstore.DBErrorSummary{Calls: 5000, P95Ms: c.cur, Prior: c.prior, DayAgo: c.day})
		if code != c.code {
			t.Errorf("%s: %s (%s)", name, code, line)
		}
		has(t, line, c.want...)
	}
	s := &chstore.DBErrorSummary{System: "oracle", Instance: "ora-1", Calls: 5000, P95Ms: 330, Prior: st(299, 5000), DayAgo: st(384, 5000)}
	h := DBTargetHealthPayload(s, 3600)
	if h.LatencyVerdict != DBLatNormal {
		t.Errorf("alan: %q", h.LatencyVerdict)
	}
	has(t, h.Evidence, "Gecikme hükmü", "yavaşlama denemez")
}

func TestSlowQueriesAreNotLockEvidence(t *testing.T) {
	rows := []chstore.SlowQueryRow{{Service: "orders"}}
	has(t, renderDBSlowQueriesTR(DBTarget{System: "oracle", Instance: "ora-1"}, rows, nil), "Kilit beklemesi burada ÖLÇÜLMEZ", "SELECT satır kilidi almaz")
	if s := renderDBSlowQueriesTR(DBTarget{System: "postgresql", Instance: "pg-1"}, rows, nil); strings.Contains(s, "Oracle") {
		t.Errorf("Oracle notu başka sistemde: %s", s)
	}
}

// 3 saatlik toplamın altındaki 1 saatlik bölümler penceresini yazar.
func TestHealthReportPartWindow(t *testing.T) {
	r := ServiceHealthReport{WindowS: 3 * 3600}
	r.ErrorOps = HROps{Status: HRStatusOK, Source: "spans — x", WindowS: 3600, Rows: []HROp{{Operation: "POST /a", Errors: 217}}}
	r.Technical = HRTech{Status: HRStatusOK, Source: "spans — x", WindowS: 3600}
	got := RenderServiceHealthReportBriefTR(r, true)
	if n := strings.Count(got, "YALNIZ son 1 sa; toplamlar son 3 sa"); n != 2 {
		t.Errorf("etiket %d kez:\n%s", n, got)
	}
	r.WindowS = 3600
	if s := RenderServiceHealthReportBriefTR(r, true); strings.Contains(s, "YALNIZ son") {
		t.Errorf("aynı pencerede etiket olmaz:\n%s", s)
	}
}
