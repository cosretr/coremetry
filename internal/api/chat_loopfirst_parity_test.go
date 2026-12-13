package api

// chat_loopfirst_parity_test.go — v0.10.2497: döngü-önce turun İŞLEV EŞLİĞİ.
// Guided cevabın görsel parçaları (adım çipi + kanıtı, kanıt kartı, trace
// listesi, servis raporu, topoloji çizimi, trace kanıt kartı, tablo / grafik /
// trace listesi blokları, özet kartı, takip çipleri) sarılan demet bir araç
// olarak koştuğunda da AYNI olay türüyle, aynı yükle ve aynı arşiv çerçevesiyle
// istemciye gider.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/ai/agent/blocks"
	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/healthverdict"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// lfParityChain — turun gerçek emit zinciri (copilotChatWith sırası: adım
// sayacı → arşiv yakalaması → blok sıralayıcısı). Sayaç 3'ten başlar: yerel
// kimlik (1, 2…) ile gerçek kimlik (4, 5…) ayrışır, çeviri sınanır.
// lfParityDurationRe — step-result yükünün ÜST düzeyindeki ölçülen süre alanı
// (sıralı JSON anahtarı: bytes'tan hemen sonra); kanıtın kendi durationMs'i değil.
var lfParityDurationRe = regexp.MustCompile(`^(step-result \{(?:"bytes":\d+,)?)"durationMs":\d+,`)

func lfParityChain() (emit func(string, any), lines *[]string, archive *turnBlockCapture) {
	lines, archive = &[]string{}, &turnBlockCapture{}
	var seq blocks.Sequencer
	emit = withStepIDsFrom(func(kind string, v any) {
		b, _ := json.Marshal(v)
		*lines = append(*lines, kind+" "+string(b))
	}, 3)
	emit = withBlockSeq(archive.wrap(emit), &seq)
	return emit, lines, archive
}

// lfGuidedVisuals — guided yolun görsel olayları, her biri demetlerin
// kullandığı yardımcıyla ya da olay türüyle yayınlanır. Ad = olay / blok türü.
var lfGuidedVisuals = []struct {
	name string
	emit func(emit func(string, any))
	// block — arşive giren blok türü ("" = blok değil, yalnız çip).
	block string
}{
	{"step + step-result (adım çipi ve kanıtı)", func(emit func(string, any)) {
		n := emitGuidedStep(emit, "service_red", `{"service":"checkout"}`)
		emitGuidedStepResult(emit, n, "service_red", "checkout: hata oranı %0,4", nil)
	}, ""},
	{"bağlam çipi", func(emit func(string, any)) { emitGuidedContextStep(emit, "önbellek: aynı topoloji (≤60 sn)") }, ""},
	{"evidence (kök neden kanıt kartı)", func(emit func(string, any)) {
		emit("evidence", map[string]any{"service": "checkout", "rangeS": 3600})
	}, blocks.TypeEvidence},
	{"trace_list (trace listesi)", func(emit func(string, any)) {
		emit("trace_list", traceListPayload{Query: "en yavaş trace kritik yolu"})
	}, blocks.TypeTraceList},
	{"service_report (servis raporu kartı)", func(emit func(string, any)) {
		emit(blocks.TypeServiceReport, map[string]any{"service": "checkout"})
	}, blocks.TypeServiceReport},
	{"topology (topoloji grafiği ve trace_topology çizimi)", func(emit func(string, any)) {
		emit(blocks.TypeTopology, topologyBlockPayload{Focus: "checkout", Scope: "trace", TraceID: "0123456789abcdef0123456789abcdef"})
	}, blocks.TypeTopology},
	{"trace_evidence (trace kanıt kartı)", func(emit func(string, any)) {
		emit(blocks.TypeTraceEvidence, map[string]any{"traceId": "0123456789abcdef0123456789abcdef"})
	}, blocks.TypeTraceEvidence},
	{"ev_block chart (metrik grafiği, çipe bağlı)", func(emit func(string, any)) {
		n := emitGuidedStep(emit, "metric_chart", `{"service":"checkout"}`)
		emitGuidedEvidenceResult(emit, n, "metric_chart", "cpu 0,4 çekirdek", mcptools.ChatEvidence{Tool: "metric_chart", Source: "metrics"},
			&mcptools.EvChartPayload{Title: "checkout · cpu", Series: []mcptools.EvChartSeries{{Name: "cpu"}}})
	}, blocks.TypeChart},
	{"ev_block table (giden çağrı tablosu, çipe bağlı)", func(emit func(string, any)) {
		n := emitGuidedStep(emit, "outbound_calls", `{}`)
		ev := emitGuidedEvidenceResult(emit, n, "outbound_calls", "1240 çağrı", mcptools.ChatEvidence{Tool: "outbound_calls"}, nil)
		emit("ev_block", mcptools.EvidenceBlock{Type: blocks.TypeTable, Payload: mcptools.EvTablePayload{Title: "Giden çağrılar", EvidenceRef: ev.Ref}})
	}, blocks.TypeTable},
	{"ev_block trace_list (bileşik araç listesi, çipe bağlı)", func(emit func(string, any)) {
		n := emitGuidedStep(emit, "search_traces", `{}`)
		ev := emitGuidedEvidenceResult(emit, n, "search_traces", "3 trace", mcptools.ChatEvidence{Tool: "search_traces"}, nil)
		emit("ev_block", mcptools.EvidenceBlock{Type: blocks.TypeTraceList, Payload: mcptools.EvTraceListPayload{Query: "yavaş", EvidenceRef: ev.Ref}})
	}, blocks.TypeTraceList},
}

// Her görsel olay: guided zincirine doğrudan yazılan akış ile araçta
// kaydedilip turda yeniden yayınlanan akış bayt aynıdır (olay türü, yük, adım
// kimliği, çip bağı) ve arşiv çerçeveleri aynıdır.
func TestLoopFirstReplayMatchesGuidedEmission(t *testing.T) {
	all := func(emit func(string, any)) {
		for _, v := range lfGuidedVisuals {
			v.emit(emit)
		}
	}
	cases := append([]struct {
		name  string
		emit  func(emit func(string, any))
		block string
	}{{"hepsi sırayla", all, ""}}, lfGuidedVisuals...)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			guided, gLines, gArchive := lfParityChain()
			c.emit(guided)

			var rec lfRecorder
			c.emit(rec.emit)
			lt := &lfTurn{}
			lt.add(lfOut{events: rec.events})
			loop, lLines, lArchive := lfParityChain()
			lt.drainTo(loop, nil)

			if len(*gLines) == 0 {
				t.Fatal("guided zinciri olay üretmedi (test girdisi boş)")
			}
			// v0.10.2628 — yeniden yayın kanıta ölçülen alt adım süresini ekler
			// (guided yol süreyi olayların zamanından ölçer; yeniden yayında
			// olaylar art arda geldiği için süre yükte taşınır). Geri kalan bayt aynı.
			for i, ln := range *lLines {
				(*lLines)[i] = lfParityDurationRe.ReplaceAllString(ln, "$1")
			}
			if !reflect.DeepEqual(*gLines, *lLines) {
				t.Errorf("akış farklı\nguided: %v\ndöngü:  %v", *gLines, *lLines)
			}
			if !reflect.DeepEqual(gArchive.snapshot(), lArchive.snapshot()) {
				t.Errorf("arşiv çerçeveleri farklı")
			}
			if c.block != "" {
				fr := lArchive.snapshot()
				if len(fr) != 1 || fr[0].Type != c.block {
					t.Errorf("arşivde tek %q bloğu bekleniyordu: %+v", c.block, fr)
				}
			}
		})
	}
}

// Çip bağı yerel kimlikten gerçek kimliğe çevrilir; kimliği çözülemeyen kanıt
// yayınlanmaz (yanlış çipe yapışmaz); delta / error / done kaydedilmez.
func TestLoopFirstRecorderAndRemap(t *testing.T) {
	ids := map[int]int{1: 7, 2: 9}
	for in, want := range map[string]string{"ev1": "ev7", "ev2.3": "ev9.3", "ev5": "ev5", "trace_list:ab12": "trace_list:ab12", "": ""} {
		if got := lfRemapRef(in, ids); got != want {
			t.Errorf("lfRemapRef(%q) = %q, beklenen %q", in, got, want)
		}
	}
	var rec lfRecorder
	rec.emit("delta", map[string]string{"text": "x"})
	rec.emit("error", map[string]string{"error": "x"})
	rec.emit("done", map[string]bool{"ok": true})
	rec.emit("answer", map[string]any{"text": "checkout → payments", "links": []guidedAnswerLink{{Label: "Harita", Href: "/service-map"}}})
	rec.emit("answer", map[string]any{"text": "ikinci"})
	if len(rec.events) != 0 || rec.text != "checkout → payments" || len(rec.links) != 1 {
		t.Fatalf("kayıt: %+v", rec)
	}
	var kinds []string
	lfReplay(func(k string, _ any) { kinds = append(kinds, k) }, []lfEvent{
		{"step", map[string]any{"tool": "x", "i": 1}}, {"step-result", map[string]any{"i": 1, "tool": "x"}},
	})
	if !reflect.DeepEqual(kinds, []string{"step"}) {
		t.Errorf("sayaçsız emit'te eşli kanıt yayınlanmamalı: %v", kinds)
	}
}

// Gerçek rota, gerçek cevap işlevi: giden çağrı (dependencies view=outbound)
// tablo ve grafik bloğunu, adım çiplerini ve bağlantıları toplayıcıya yazar;
// yeniden yayında bloklar kendi çiplerine bağlıdır.
func TestLoopFirstOutboundForwardsTableAndChart(t *testing.T) {
	s, _ := newLoopTestServer(t, noLLM(t), "u-lf")
	installOutboundReader(t, &fakeOutboundReader{
		aggs: []chstore.OutboundAgg{
			{Service: obTestSvc, Peer: obTestHost, Path: "/esb/external/rest/customer-kvkk", Win: "cur", Calls: 1240, Errors: 38, AvgMs: 812, P95Ms: 2310, SlowTrace: obTestSlow, ErrTrace: obTestErr},
			{Service: obTestSvc, Peer: obTestHost, Path: "/esb/external/rest/customer-kvkk", Win: "prev", Calls: 1100, Errors: 4, AvgMs: 420, P95Ms: 900},
		},
		points: []chstore.OutboundPoint{{Bucket: 1_000_000, Calls: 20, Errors: 1, AvgMs: 700, P95Ms: 2000}, {Bucket: 1_000_060, Calls: 22, AvgMs: 820, P95Ms: 2100}},
	})
	lt := &lfTurn{}
	ctx := withLFTurn(context.Background(), lt)
	route := outboundHit{Path: obTestPath, Callers: []string{obTestSvc}, Peer: obTestHost, Service: obTestSvc, Src: "mv"}.route()
	out, err := s.lfRun(ctx, lfCall{Tool: mcptools.LFDependenciesName, View: "outbound", Answer: lfAnswerOutbound, Route: route, RangeS: 3600})
	if err != nil {
		t.Fatal(err)
	}
	if res := out.(lfResult); !strings.Contains(res.Evidence, "ARTIŞ VAR") {
		t.Fatalf("model metni guided cevabın metni olmalı: %q", res.Evidence)
	}
	emit, lines, archive := lfParityChain()
	_, links := lt.drainTo(emit, nil)
	if len(links) == 0 {
		t.Error("rota bağlantıları toplayıcıda olmalı")
	}
	types := map[string]int{}
	for _, f := range archive.snapshot() {
		types[f.Type]++
	}
	if types[blocks.TypeTable] != 1 || types[blocks.TypeChart] != 1 {
		t.Fatalf("tablo ve grafik bloğu arşive girmeli: %v", types)
	}
	stream := strings.Join(*lines, "\n")
	for _, w := range []string{`"tool":"` + outboundCallsTool + `"`, `"evidenceRef":"ev4"`, `"origin":"guided"`} {
		if !strings.Contains(stream, w) {
			t.Errorf("akışta %s yok", w)
		}
	}
	if strings.Contains(stream, `"evidenceRef":"ev1"`) {
		t.Error("blok yerel adım kimliğiyle kalmış")
	}
}

// Özet kartı ve takip çipleri: guided cevabın withSummaryCard / guidedFollowups
// üretimi döngü cevabına aynı alanlarla (linkCard, links, followups) girer;
// netleştirme payı ve rota taşımayan pay cevabı değiştirmez.
func TestLoopFirstAnswerCarriesSummaryCardAndFollowups(t *testing.T) {
	route := guidedRoute{Intent: guidedServiceHealth, Service: "checkout"}
	facts := guidedSummaryFacts{Scope: "checkout", Verdict: healthverdict.LabelHealthy, REDKnown: true, ErrorRatePct: 0.4, P99Ms: 210, ProblemsKnown: true, ProblemsExact: true}
	links := guidedAnswerLinks(route, linkWindow{})
	want := map[string]any{"links": links}
	withSummaryCard(want, route, facts)
	if want["linkCard"] == nil {
		t.Fatal("test girdisi guided yolda kart üretmiyor")
	}
	lt := &lfTurn{}
	lt.add(lfOut{links: links, route: route, facts: facts})
	lt.add(lfOut{events: []lfEvent{{blocks.TypeTraceEvidence, map[string]any{}}}}) // rota taşımayan pay
	lt.drainTo(func(string, any) {}, nil)
	var got map[string]any
	emit := lt.wrapAnswer(func(_ string, v any) { got, _ = v.(map[string]any) }, nil)
	emit("answer", chatAnswerEvent("checkout iyi görünüyor.", "x", []guidedAnswerLink{{Label: "Araç", Href: "/traces"}}, ""))
	if !reflect.DeepEqual(got["linkCard"], want["linkCard"]) || !reflect.DeepEqual(got["links"], want["links"]) {
		t.Errorf("özet kartı guided cevaptaki gibi olmalı: %+v", got)
	}
	chips, _ := got["followups"].([]chatFollowup)
	if wantChips := guidedFollowups(route, nil); len(wantChips) == 0 || len(chips) < len(wantChips) || chips[0].Text != wantChips[0].Text {
		t.Errorf("takip çipleri guided rotanınkilerle başlamalı: %+v", chips)
	}

	ask := &lfTurn{}
	ask.add(lfOut{links: links, route: route, facts: facts, ask: true})
	ask.drainTo(func(string, any) {}, nil)
	plain := chatAnswerEvent("Hangi servis?", "x", nil, "")
	ask.decorate(plain, nil)
	if plain["linkCard"] != nil || plain["followups"] != nil {
		t.Errorf("netleştirme payı kart / çip üretmemeli: %+v", plain)
	}
	(*lfTurn)(nil).decorate(plain, nil) // nil alıcı no-op
}

// trace_topology: dependencies aracının görünümü guided rotaya çevrilir
// (operasyon ya da 32 haneli trace kimliği); çizimi guidedTopologyAnswer yayar.
func TestLoopFirstTraceTopologyPlan(t *testing.T) {
	const tid = "0123456789ABCDEF0123456789abcdef"
	c, err := lfPlanDependencies(mcptools.LFDependenciesArgs{Service: "checkout", View: "trace_topology", Target: tid})
	if err != nil || c.Route.Intent != guidedTraceTopology || c.Answer != lfAnswerTopology || c.Route.TopoTraceID != strings.ToLower(tid) || c.Route.TopoOperation != "" {
		t.Fatalf("trace kimliği: %+v (%v)", c, err)
	}
	c, err = lfPlanDependencies(mcptools.LFDependenciesArgs{Service: "checkout", View: "trace_topology", Target: "POST /pay"})
	if err != nil || c.Route.TopoOperation != "POST /pay" || c.Route.TopoTraceID != "" || c.Route.Service != "checkout" {
		t.Fatalf("operasyon: %+v (%v)", c, err)
	}
}

// Trace kanıt kartı: explain_trace döngü-önce turda guided trace_by_id
// cevabının kartını aynı kurucudan ve aynı koşulla (anlatım biçimi) yayar;
// toplayıcı yokken okuma yapılmaz.
func TestLoopFirstExplainTraceForwardsEvidenceCard(t *testing.T) {
	const tid = "0123456789abcdef0123456789abcdef"
	reads := 0
	traceExplainInputSeam = func(_ context.Context, id string) (traceExplainInput, error) {
		reads++
		return traceExplainInput{View: &traceEvidenceView{Spans: 41, LogState: id}}, nil
	}
	t.Cleanup(func() { traceExplainInputSeam = nil })
	s, _ := newLoopTestServer(t, noLLM(t), "u-lf")
	h := s.lfExplainTrace(func(context.Context, json.RawMessage) (any, error) { return map[string]any{"found": true}, nil })
	if _, err := h(context.Background(), json.RawMessage(`{"trace_id":"`+tid+`"}`)); err != nil || reads != 0 {
		t.Fatalf("toplayıcı yokken kart okunmamalı: reads=%d err=%v", reads, err)
	}
	lt := &lfTurn{}
	if _, err := h(withLFTurn(context.Background(), lt), json.RawMessage(`{"trace_id":"`+tid+`"}`)); err != nil {
		t.Fatal(err)
	}
	emit, _, archive := lfParityChain()
	lt.drainTo(emit, nil)
	if fr := archive.snapshot(); len(fr) != 1 || fr[0].Type != blocks.TypeTraceEvidence || !bytes.Contains(fr[0].Payload, []byte(tid)) {
		t.Fatalf("trace_evidence bloğu bekleniyordu: %+v", fr)
	}
}

// Uçtan uca, v2 akışı: model service_health çağırır; sarılan demetin görsel
// olayları (burada demetin yerine geçen sahte yürütücü aynı kayıt yolunu
// kullanır) istemci akışına blok olarak, cevap özet kartı ve takip çipleriyle
// gider.
func TestLoopFirstTurnForwardsVisualsOnV2Stream(t *testing.T) {
	route := guidedRoute{Intent: guidedServiceHealth, Service: "checkout"}
	facts := guidedSummaryFacts{Scope: "checkout", Verdict: healthverdict.LabelHealthy, REDKnown: true, ErrorRatePct: 0.4, P99Ms: 210}
	run := func() string {
		l := newSplitLLM(t, func(_ string, n int, _ map[string]any) (int, map[string]any) {
			if n == 0 {
				return 200, toolCallMsg([2]string{mcptools.LFServiceHealthName, `{"service":"checkout"}`})
			}
			return 200, answerMsg("checkout iyi görünüyor.")
		})
		s, _ := splitServer(t, l, nil, false)
		setCosreV2(t, s, true)
		chatLoopHandlerSeam = func(name string, h mcp.ToolHandler) mcp.ToolHandler {
			if name != mcptools.LFServiceHealthName {
				return h
			}
			return func(ctx context.Context, _ json.RawMessage) (any, error) {
				var rec lfRecorder
				for _, v := range lfGuidedVisuals {
					v.emit(rec.emit)
				}
				lfTurnFrom(ctx).add(lfOut{events: rec.events, links: guidedAnswerLinks(route, linkWindow{}), route: route, facts: facts})
				return lfResult{Tool: name, Service: "checkout", WindowS: 1800, Evidence: "checkout: hata oranı %0,4, p99 210 ms."}, nil
			}
		}
		t.Cleanup(func() { chatLoopHandlerSeam = nil })
		raw, _ := json.Marshal(map[string]any{"messages": []map[string]any{{"role": "user", "text": "checkout sağlığı nasıl?"}}})
		r := httptest.NewRequest(http.MethodPost, "/api/cosre/v2/chat", bytes.NewReader(raw))
		r = r.WithContext(auth.ContextWithClaims(context.Background(), &auth.Claims{UserID: "u1", Email: "u1@example.test", Role: auth.RoleViewer}))
		w := serveV2(s, r)
		if w.Code != http.StatusOK {
			t.Fatalf("status %d: %s", w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	stream := run()
	for _, typ := range []string{blocks.TypeEvidence, blocks.TypeTraceList, blocks.TypeServiceReport, blocks.TypeTopology, blocks.TypeTraceEvidence, blocks.TypeChart, blocks.TypeTable} {
		if !strings.Contains(stream, `"type":"data-block-`+typ+`"`) {
			t.Errorf("v2 akışında %q bloğu yok", typ)
		}
	}
	for _, w := range []string{"Sağlık durumu", "checkout iyi görünüyor."} {
		if !strings.Contains(stream, w) {
			t.Errorf("v2 akışında %q yok (özet kartı / cevap)", w)
		}
	}
}
