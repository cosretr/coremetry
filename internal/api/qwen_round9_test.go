package api

// Gerçek modelle elle denenen soruların veri ve araç kusurları (tur 9).

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

var round9Loc = time.FixedZone("Europe/Istanbul", 3*3600)

func TestTodayLine(t *testing.T) {
	now := time.Date(2027, 1, 1, 22, 30, 0, 0, time.UTC) // yerelde ertesi gün
	got := todayLineTR(now, round9Loc)
	for _, want := range []string{"2 Ocak 2027 cumartesi", "Europe/Istanbul", "UTC+03:00"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q yok: %s", want, got)
		}
	}
	if got != todayLineTR(now.Add(5*time.Hour), round9Loc) {
		t.Error("satır gün içinde değişmemeli (önek önbelleği)")
	}
	if chatTodayPromptTR(context.Background()) != "" {
		t.Error("v1 istemi değişmemeli")
	}
	if src := readSourceFile(t, "copilot_chat.go"); !strings.Contains(src, "loopFirstPromptV2(addressee, chatTodayPromptTR(ctx)") {
		t.Error("döngü-önce istemi bugünün tarihini taşımıyor")
	}
}

func TestToolWindowLabelCarriesYear(t *testing.T) {
	now := time.Date(2027, 1, 2, 9, 0, 0, 0, round9Loc)
	label := func(from, to time.Time) string {
		return toolWindowLocalLabel(`{"window_s":3600}`, func(int) (time.Time, time.Time) { return from, to }, now, round9Loc)
	}
	dec := time.Date(2026, 12, 31, 20, 0, 0, 0, round9Loc)
	if got := label(dec, dec.Add(time.Hour)); !strings.HasPrefix(got, "31 Aralık 2026 20:00–21:00") {
		t.Errorf("geçen yılın penceresi: %s", got)
	}
	if got := label(dec, dec.Add(6*time.Hour)); !strings.Contains(got, "31 Aralık 2026 20:00 – 1 Ocak 2027 02:00") {
		t.Errorf("yıl sınırı: %s", got)
	}
	if got := label(now.Add(-time.Hour), now); strings.Contains(got, "2027") {
		t.Errorf("bugünün etiketi uzamamalı: %s", got)
	}
}

func TestProblemLineIDAndClocks(t *testing.T) {
	started := time.Date(2027, 1, 1, 21, 33, 0, 0, round9Loc)
	p := chstore.Problem{ID: "abc", Service: "orders-api", Severity: "critical", Priority: "P1", StartedAt: started.UnixNano(),
		PriorityReason: "critical open 11.1h", PriorityReasonMsg: &chstore.StdMsg{K: "prio.stale", A: map[string]any{"h": "11.1"}}}
	render := func(asOf time.Time, notes ...map[string]string) string {
		return renderProblemsEvidenceTR([]chstore.Problem{p}, "", "", asOf, problemsTotal{n: 1, known: true}, notes...)
	}
	v2 := map[string]string{}
	past := render(time.Date(2027, 1, 2, 6, 0, 0, 0, round9Loc), v2)
	for _, want := range []string{"kimlik: " + chstore.ProblemDisplayID("abc"), "sorulan pencerenin sonundan", "şu an itibarıyla 11.1 saattir açık"} {
		if !strings.Contains(past, want) {
			t.Errorf("%q yok: %s", want, past)
		}
	}
	// Canlı pencerede iki saat aynıdır, etiket gürültü olur.
	if live := render(started.Add(11*time.Hour+6*time.Minute), v2); strings.Contains(live, "itibarıyla") || strings.Contains(live, "sonundan") {
		t.Errorf("canlı: %s", live)
	}
	if v1 := render(started.Add(8 * time.Hour)); strings.Contains(v1, "kimlik") || strings.Contains(v1, "itibarıyla") {
		t.Errorf("v1 metni değişti: %s", v1)
	}
}

func TestUnknownProblemIDNotKept(t *testing.T) {
	note := func(content string) string {
		turn := &chatStateTurn{st: &chatContextState{}}
		turn.noteTool("get_problem", json.RawMessage(`{"problem_id":"P-1"}`), content, false)
		return turn.st.ctx.Problem
	}
	if got := note(`{"problemId":"P-1","found":false,"note":"x"}`); got != "" {
		t.Errorf("bulunamayan kimlik saklandı: %q", got)
	}
	if got := note(`{"problemId":"P-1","found":false,"open_problems":[{"prob`); got != "" {
		t.Errorf("kırpılmış sonuçta saklandı: %q", got)
	}
	if got := note(`{"problemId":"P-1","found":true}`); got != "P-1" {
		t.Errorf("bulunan kimlik saklanmadı: %q", got)
	}
}

func TestParseNLQueryRepairsBareValues(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"adsız değer ve boş dizi", `{"filters":[{"k":"service.name","op":"LIKE","%loan%",[]}],"range":{"preset":"24h"},"explain":"x"}`, "%loan%"},
		{"adsız dizi", `{"filters":[{"k":"http.method","op":"IN",["GET","POST"]}],"range":{"preset":"1h"},"explain":"x"}`, "GET,POST"},
		{"geçerli çıktı", "İşte: {\"filters\":[{\"k\":\"a\",\"op\":\"=\",\"v\":[\"b\"]}],\"range\":{\"preset\":\"1h\"},\"explain\":\"x\"} umarım olur", "b"},
	} {
		p, ok := parseNLQuery(c.in)
		if f := cleanNLFilters(p.Filters); !ok || len(f) != 1 || strings.Join(f[0].V, ",") != c.want {
			t.Errorf("%s: %v %+v", c.name, ok, p.Filters)
		}
	}
	if _, ok := parseNLQuery(`{"filters":[{"k":`); ok {
		t.Error("yarım çıktı onarılmış sayılmamalı")
	}
}

func TestNLPromptWindow(t *testing.T) {
	now := time.Date(2027, 1, 2, 9, 0, 0, 0, round9Loc)
	for _, q := range []string{"dün akşam loan servis hataları", "dun aksam loan servis hatalari"} {
		w := nlPromptWindow(q, now, round9Loc)
		if got := w.From.In(round9Loc).Format("02.01 15:04") + "–" + w.To.In(round9Loc).Format("02.01 15:04"); got != "01.01 18:00–02.01 00:00" {
			t.Errorf("%q: %s", q, got)
		}
		r := nlToQueryResponse{Explain: "son 24 saatteki loan hataları"}
		w.apply(&r)
		if r.Range.FromMs != w.From.UnixMilli() || r.Range.ToMs != w.To.UnixMilli() || strings.Contains(r.Explain, "24 saat") || !strings.Contains(r.Explain, "dün akşam") {
			t.Errorf("cevap: %+v", r)
		}
	}
	for _, q := range []string{"son 1 saat loan hataları", "loan hataları", "düne göre yavaş istekler"} {
		if w := nlPromptWindow(q, now, round9Loc); w.Label != "" {
			t.Errorf("%q mutlak aralık almamalı: %+v", q, w)
		}
	}
}

func TestDeployExplainWithoutBaseline(t *testing.T) {
	at := time.Date(2027, 1, 2, 5, 0, 0, 0, time.UTC)
	empty := newDeployExplainStats(0, 0, math.NaN(), math.NaN(), 600)
	busy := newDeployExplainStats(1200, 12, 324, 80, 600)
	if empty.P99Ms != 0 || empty.AvgMs != 0 {
		t.Errorf("NaN kaldı: %+v", empty)
	}
	ops := deployNewOps([]string{"GET /a"}, empty)
	got := deployImpactPromptTR("orders-api", "v2", at, 600, empty, busy, ops)
	if !strings.Contains(got, "KIYAS YAPILAMAZ") || !strings.Contains(got, "öncesinde trafik yok") {
		t.Errorf("hüküm yasağı yok: %s", got)
	}
	for _, bad := range []string{"NaN", "delta", "New operations"} {
		if strings.Contains(got, bad) {
			t.Errorf("%q boş pencerede yazıldı: %s", bad, got)
		}
	}
	few := newDeployExplainStats(chstore.DeployDiffMinCalls-1, 0, 10, 5, 600)
	if got = deployImpactPromptTR("a", "", at, 600, few, busy, nil); !strings.Contains(got, "örnek çok küçük") {
		t.Errorf("küçük örnek: %s", got)
	}
	if got = deployImpactPromptTR("a", "", at, 600, busy, busy, nil); strings.Contains(got, "KIYAS YAPILAMAZ") || !strings.Contains(got, "P99 delta") {
		t.Errorf("iki yan dolu: %s", got)
	}
	if !strings.Contains(copilot.SystemPromptDeployImpact(), "KIYAS YAPILAMAZ") {
		t.Error("sistem istemi kuralı taşımıyor")
	}
}

func TestInsightSkipsImpactWithoutBaseline(t *testing.T) {
	imp := &chstore.DeployImpact{WindowSec: 600, After: chstore.DeployImpactStats{Count: 100, RPS: 1, P99Ms: 324}, ErrorRateDeltaPct: 20}
	p := &chstore.Problem{ID: "x", RecentDeploy: &chstore.RecentDeploy{Version: "v2", Impact: imp}}
	if ev := problemEvidence(p, nil, nil, 0, 0, 0); ev.Deploy == nil || ev.Deploy.HasImpact {
		t.Errorf("boş önceki pencereyle etki yazıldı: %+v", ev.Deploy)
	}
}

func TestRunbookNamesOnlyMeasuredMetric(t *testing.T) {
	if got := runbookMeasuredLine("error_rate"); !strings.Contains(got, "error_rate") || !strings.Contains(got, "No other metric") {
		t.Errorf("ölçü satırı: %s", got)
	}
	if sys := copilot.SystemPromptRunbook(); strings.Contains(sys, "connection pool") || strings.Contains(sys, "GC") || !strings.Contains(sys, "ölçülmedi") {
		t.Error("runbook istemi kanıtta olmayan ölçüleri örnekliyor")
	}
}

func TestWrongToolHints(t *testing.T) {
	_, err := lfPlanCompareWindows(mcptools.LFCompareWindowsArgs{Service: "a", Baseline: "custom"})
	e, ok := err.(lfArgErr)
	if !ok {
		t.Fatalf("hata türü: %v", err)
	}
	for _, want := range []string{"compare_periods", "ref_from_iso", "yesterday"} {
		if !strings.Contains(e.ToolError().Hint, want) {
			t.Errorf("ipucunda %q yok: %s", want, e.ToolError().Hint)
		}
	}
	if got := externalHostsTextTR(nil, "orders-api", ""); !strings.Contains(got, "view=topology") {
		t.Errorf("boş dış hedef: %s", got)
	}
	if got := externalHostsTextTR(nil, "", ""); strings.Contains(got, "view=topology") {
		t.Errorf("servissiz: %s", got)
	}
}
