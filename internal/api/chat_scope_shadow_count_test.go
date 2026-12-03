package api

// chat_scope_shadow_count_test.go — v0.10.2537 (chat-improvement dilim 12a,
// karar 5: evidence varsayılanı shadow). Gölge kip yalnız kayıt üretir:
// araç yürür, modele giden metin aynı kalır; kapsam kararının sayacı tur
// başına tek scope_check satırına (eval / out) yazılır ve /ai "Döngü
// sağlığı" özeti aynı sayıyı okur. off'ta satır yok, künye bayt aynı.

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/cosrelearn"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// scopeCountCtx — v2 + değerlendirme kipi (katalog vakadan; önbellek / CH yok).
func scopeCountCtx(mode string, x *chatExchange) context.Context {
	ctx := withCosreV2Loop(context.Background())
	ctx = withChatEvalMode(ctx, &chatEvalMode{Conversation: &evalConvTurn{Evidence: mode, Catalog: []string{"checkout", "orders", "payments"}}})
	return withChatExchange(ctx, x)
}

// Yazım (newScopeGate → check → noteScope → scopeCheckSignals →
// validateSystemSignal) ↔ okuma (AggregateScopeChecks) gidiş-dönüşü.
func TestScopeShadowCounterRoundTrip(t *testing.T) {
	x := &chatExchange{root: "xid-scope", loopRan: true, loopShape: cosrelearn.LoopShape{Stop: "stop", Rounds: 2, Calls: 3}}
	s := &Server{}
	g := s.newScopeGate(scopeCountCtx(chstore.CosreEvidenceShadow, x), scopeTestUser, "son durum", nil, ChatContext{}, false, "xid-scope")
	if g == nil || g.note == nil {
		t.Fatal("gölgede kapı ya da sayaç kurulmadı")
	}
	for _, c := range []struct{ tool, args string }{
		{"get_service_health", `{"service":"orders"}`},   // kapsamda
		{"get_service_health", `{"service":"payments"}`}, // kapsam dışı → açık olsaydı red
		{"find_traces", `{"services":["checkout"]}`},     // kapsamda
		{"list_operations", `{"service":"payments"}`},    // muaf: sayılmaz
	} {
		if _, gated := g.check(c.tool, json.RawMessage(c.args)); gated {
			t.Fatalf("gölge reddetti: %s %s", c.tool, c.args)
		}
	}
	sigs := scopeCheckSignals(x)
	if len(sigs) != 1 || sigs[0].Kind != cosrelearn.SigScopeCheck || sigs[0].ExchangeID != "xid-scope" {
		t.Fatalf("scope_check satırı: %+v", sigs)
	}
	sg, err := validateSystemSignal(sigs[0])
	if err != nil {
		t.Fatal(err)
	}
	if sg.Detail != "eval=3 out=1" {
		t.Fatalf("ayrıntı %q", sg.Detail)
	}
	d1 := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	h := cosrelearn.AggregateScopeChecks([]cosrelearn.LoopStopRecord{
		{At: d1, Detail: sg.Detail}, {At: d1.Add(time.Hour), Detail: "eval=2 out=0"},
		{At: d1.Add(24 * time.Hour), Detail: "eval=4 out=2"}, {At: d1, Detail: "bozuk"}, {At: d1, Detail: "eval=0 out=0"},
	})
	want := cosrelearn.ScopeCheckHealth{Turns: 3, Eval: 9, Out: 3, Daily: []cosrelearn.ScopeCheckDay{
		{Day: "2026-12-02", Eval: 5, Out: 1}, {Day: "2026-12-03", Eval: 4, Out: 2}}}
	if !reflect.DeepEqual(h, want) {
		t.Fatalf("özet %+v", h)
	}
	// Künye (loop_stop) bu sayaçtan etkilenmez.
	if got := loopStopSignals(x)[0].Detail; got != cosrelearn.LoopStopDetail(x.loopShape) {
		t.Fatalf("künye değişti: %q", got)
	}
}

// Ayrıntı biçimi: out ≤ eval kırpılır; eval 0 → satır yok; ayrıştırıcı ters.
func TestScopeCheckDetailRoundTrip(t *testing.T) {
	for _, c := range []struct{ eval, out, we, wo int }{{1, 0, 1, 0}, {5, 2, 5, 2}, {3, 9, 3, 3}, {2, -1, 2, 0}} {
		e, o, ok := cosrelearn.ParseScopeCheckDetail(cosrelearn.ScopeCheckDetail(c.eval, c.out))
		if !ok || e != c.we || o != c.wo {
			t.Errorf("%d/%d → %d/%d %v", c.eval, c.out, e, o, ok)
		}
	}
	if cosrelearn.ScopeCheckDetail(0, 0) != "" || len(scopeCheckSignals(&chatExchange{root: "x"})) != 0 {
		t.Fatal("eval=0 satır üretti")
	}
}

// off: kapı yok, sayaç yok, künye bayt aynı; araç metni aynen modele gider.
// shadow da araç metnini değiştirmez (yalnız on model görünümüne çevirir).
func TestEvidenceOffByteEqual(t *testing.T) {
	base := cosrelearn.LoopShape{Stop: "stop", Rounds: 2, Calls: 3, Tools: 12, SchemaBytes: 4000, LoopFirst: true}
	x := &chatExchange{root: "xid-off", loopRan: true, loopShape: base}
	ctx := scopeCountCtx(chstore.CosreEvidenceOff, x)
	var s *Server // off'ta okuma yok
	if g := s.newScopeGate(ctx, scopeTestUser, "payments", nil, ChatContext{}, false, "xid-off"); g != nil {
		t.Fatal("off'ta kapı kuruldu")
	}
	if ev := newEvidenceTurn(ctx, "kanıt göster"); ev != nil {
		t.Fatal("off'ta kanıt turu kuruldu")
	}
	if got, want := loopStopSignals(x)[0].Detail, cosrelearn.LoopStopDetail(base); got != want {
		t.Fatalf("off künyesi değişti:\n got %q\nwant %q", got, want)
	}
	if len(scopeCheckSignals(x)) != 0 {
		t.Fatal("off'ta scope_check yazıldı")
	}
	if mcptools.EvidencePartsOn(withV2LoopPlan(ctx, &v2LoopPlan{})) {
		t.Fatal("off'ta araç ek alan bayrağı")
	}
	sh := newEvidenceTurn(scopeCountCtx(chstore.CosreEvidenceShadow, nil), "kanıt göster")
	if sh == nil || sh.on() {
		t.Fatal("gölge turu")
	}
	if got := sh.collect(mcptools.ExplainTraceName, evTraceContent, false); got != evTraceContent {
		t.Fatal("gölge araç metnini değiştirdi")
	}
	if mcptools.EvidencePartsOn(withV2LoopPlan(context.Background(), &v2LoopPlan{Evidence: sh})) {
		t.Fatal("gölgede araç ek alan bayrağı")
	}
}
