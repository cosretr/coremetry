package api

// ai_loop_health_test.go — v0.10.2532 (chat-improvement dilim 1): döngü
// sağlığı ucu. Künyenin GERÇEK yazım yolu (loopStopSignals →
// validateSystemSignal, 512 B kırpma) kritik alanları korur; verify
// kolonunun yazım ↔ ayrıştırma gidiş-dönüşü; rota kapısız (viewer görür).

import (
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/cosrelearn"
)

// loopHealthMaxShape — her alanı dolu, listeleri en uzun künye (iki kip).
func loopHealthMaxShapes() []cosrelearn.LoopShape {
	long := strings.Repeat("x", 60)
	misses := strings.Join([]string{long + "_a", long + "_b", long + "_c", long + "_d", long + "_e", long + "_f"}, "+")
	common := cosrelearn.LoopShape{Stop: "approval_pending", Rounds: 99, Calls: 99, Tools: 999, SchemaBytes: 9999999,
		Overflow: cosrelearn.OverflowRetried, Free: 99, Tier: "complex", CueFallback: true,
		Stuck:        "same_result+empty_streak+error_signal_unread",
		StructRounds: 99, TextRounds: 99, NocallRounds: 99, LengthRounds: 99, LoopFirst: true, FastThinking: "1",
		Fills: "pod+service+env", Skills: "health+traces+logs+metrics+changes+topology+problems+knowledge", Misses: misses}
	mode := common
	mode.SkillMode, mode.SkillSel = "server", "signal+state+offer+default"
	mode.Loads, mode.LoadRounds, mode.LoadErr, mode.Widen, mode.PeakTools, mode.PeakBytes, mode.DocBytes = 99, 99, 99, 99, 999, 9999999, 999999
	shadow := common
	shadow.WouldTools, shadow.WouldBytes, shadow.Route = 999, 9999999, "investigation"
	return []cosrelearn.LoopShape{mode, shadow}
}

// TestLoopStopClipKeepsCriticalFields — 512 B kırpmasında yalnız en sondaki
// misses listesi düşebilir; sayaçlar, durma nedeni, kip, doldurmalar,
// takılma, skills ve sel kalır.
func TestLoopStopClipKeepsCriticalFields(t *testing.T) {
	for _, l := range loopHealthMaxShapes() {
		x := &chatExchange{root: "xid-clip", loopRan: true, loopShape: l}
		sigs := loopStopSignals(x)
		if len(sigs) != 1 {
			t.Fatal("künye yok")
		}
		g, err := validateSystemSignal(sigs[0])
		if err != nil {
			t.Fatal(err)
		}
		if len(cosrelearn.LoopStopDetail(l)) <= cosreSignalDetailMax {
			t.Fatalf("fikstür tavanı aşmalı: %d B", len(cosrelearn.LoopStopDetail(l)))
		}
		h := cosrelearn.AggregateLoopHealth([]cosrelearn.LoopStopRecord{{Detail: g.Detail}}, cosreSignalDetailMax)
		if h.Clipped != 1 {
			t.Fatalf("kırpık sayılmadı: %d B", len(g.Detail))
		}
		got := cosrelearn.ParseLoopStopDetail(g.Detail[:strings.LastIndexByte(g.Detail, ' ')])
		want := l
		want.Misses, got.Misses = "", ""
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("kırpmada misses dışında alan düştü:\n got %+v\nwant %+v\n%q", got, want, g.Detail)
		}
	}
}

// Verify kolonu: compact() + finish() ekleri → parseVerifyCompact gidiş-dönüş.
func TestParseVerifyCompactRoundTrip(t *testing.T) {
	r := verifyResult{Tier: "loop", Claims: []verifyClaim{
		{Kind: verifyKindNumber, Status: verifyVerified}, {Kind: verifyKindNumber, Status: verifyMismatch},
		{Kind: verifyKindName, Status: verifyDerived}, {Kind: verifyKindQuote, Status: "unchecked"},
	}}
	c := r.compact() + " truncated enforce=flag"
	tier, kinds, tr, enf, ok := parseVerifyCompact(c)
	if !ok || tier != "loop" || !tr || enf != "flag" {
		t.Fatalf("%q → %q %v %q %v", c, tier, tr, enf, ok)
	}
	_, by := r.totals()
	if len(kinds) != len(by) {
		t.Fatalf("tür sayısı: %+v", kinds)
	}
	for _, k := range kinds {
		w := by[k.Kind]
		if k.Checked != w.Checked || k.Verified != w.Verified || k.Derived != w.Derived || k.Mismatch != w.Mismatch {
			t.Fatalf("%s: %+v ≠ %+v", k.Kind, k, w)
		}
	}
	if _, _, _, _, ok := parseVerifyCompact("v9 tier=x"); ok {
		t.Fatal("bilinmeyen sürüm okunmamalı")
	}
	agg := aggregateVerifyCompacts([]string{c, "v1 tier=guided number=2/2/0/0", "bozuk"})
	if agg.Read != 2 || agg.MismatchTurns != 1 || agg.Checked != 6 || agg.Verified != 3 || agg.Mismatch != 1 || agg.Truncated != 1 {
		t.Fatalf("%+v", agg)
	}
	if agg.Kinds[0].Kind != verifyKindNumber || len(agg.Enforce) != 1 || agg.Enforce[0].Key != "flag" {
		t.Fatalf("%+v", agg)
	}
}

// Rota kayıtlı ve kayıt satırı rol sarmalayıcısı taşımaz (viewer görür).
func TestLoopHealthRouteNoRoleGate(t *testing.T) {
	s := &Server{}
	mux := http.NewServeMux()
	s.registerAIRoutes(mux)
	req := httptest.NewRequest(http.MethodGet, "/api/ai/loop-health?days=7", nil)
	_, pattern := mux.Handler(req)
	if pattern != "GET /api/ai/loop-health" {
		t.Fatalf("rota kayıtlı değil: %q", pattern)
	}
	src, err := os.ReadFile("ai_routes.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(src), "\n") {
		if strings.Contains(line, `"GET /api/ai/loop-health"`) && strings.Contains(line, "Require") {
			t.Fatalf("döngü sağlığı viewer'a açık kalmalı: %s", strings.TrimSpace(line))
		}
	}
	if loopHealthKey(7) == loopHealthKey(30) {
		t.Fatal("önbellek anahtarı gün penceresini taşımalı")
	}
}
