package api

// chat_loopfirst_hints_test.go — v0.10.2497: döngü-önce turda hata sinyali
// ipucu, tıkanma ipucu, skill gölgesi ve kimlik satırı.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	agenttools "github.com/cilcenk/coremetry/internal/ai/agent/tools"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func lfBody(t *testing.T, r lfResult) string {
	t.Helper()
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Hata sinyali ipucunun araç tablosu yedi yeni aracı tanır: service_health
// gövdesindeki yapısal error_rate_pct sinyaldir; mesaj taşıyan görünümler
// (top_errors / team_overview exceptions, service_health report) "okundu"
// sayılır ve ipucunu bastırır; aynı araçların sayısal görünümleri bastırmaz.
func TestLoopFirstErrorSignalToolTable(t *testing.T) {
	rate := 25.0
	signal := lfBody(t, lfResult{Tool: mcptools.LFServiceHealthName, View: "general", Service: "checkout", WindowS: 1800, ErrorRatePct: &rate, Evidence: "hata oranı %25"})
	newHint := func() *chatErrorSignalHint {
		return &chatErrorSignalHint{det: agenttools.NewErrorSignalDetector(agenttools.ErrorSignalDefaultThreshold)}
	}
	h := newHint()
	if got := h.annotate(mcptools.LFServiceHealthName, signal, false, signal); got == signal || len(h.det.Fired()) != 1 {
		t.Fatalf("service_health hata oranı ipucu üretmeliydi: %s", got)
	}
	low := 0.4
	calm := lfBody(t, lfResult{Tool: mcptools.LFServiceHealthName, View: "general", WindowS: 1800, ErrorRatePct: &low, Evidence: "hata oranı %0,4"})
	if h = newHint(); h.annotate(mcptools.LFServiceHealthName, calm, false, calm) != calm {
		t.Error("eşik altındaki oran ipucu üretmemeli")
	}
	for tool, view := range map[string]string{mcptools.LFTopErrorsName: "exceptions", mcptools.LFTeamOverviewName: "exceptions", mcptools.LFServiceHealthName: "report"} {
		h = newHint()
		read := lfBody(t, lfResult{Tool: tool, View: view, WindowS: 1800, Evidence: "NullPointerException: order is null"})
		if h.annotate(tool, read, false, read) != read {
			t.Errorf("%s/%s okuması ipucu üretmemeli", tool, view)
		}
		if h.annotate(mcptools.LFServiceHealthName, signal, false, signal) != signal {
			t.Errorf("%s/%s hata mesajını okudu; ipucu bastırılmalıydı", tool, view)
		}
	}
	for tool, view := range map[string]string{mcptools.LFTopErrorsName: "operations", mcptools.LFTeamOverviewName: "services", mcptools.LFProblemsName: "open",
		mcptools.LFMetricChartName: "cpu", mcptools.LFCompareWindowsName: "previous", mcptools.LFDependenciesName: "topology"} {
		h = newHint()
		body := lfBody(t, lfResult{Tool: tool, View: view, WindowS: 1800, Evidence: "sayılar"})
		h.annotate(tool, body, false, body)
		if h.annotate(mcptools.LFServiceHealthName, signal, false, signal) == signal {
			t.Errorf("%s/%s mesaj taşımaz; ipucu çıkmalıydı", tool, view)
		}
	}
	for name := range lfErrorMessageViews {
		if !containsString(mcptools.LoopFirstNewNames(), name) {
			t.Errorf("tabloda döngü-önce aracı olmayan ad: %s", name)
		}
	}
}

// Tıkanma ipucu eşdeğerliği: kanıtsız ya da telemetrisiz gövde yapısal olarak
// boştur (returned: 0), dolu gövde değildir; art arda iki boş çağrı ve farklı
// argümanla aynı boş sonuç mevcut dedektörü tetikler.
func TestLoopFirstEmptyResultIsStructurallyEmpty(t *testing.T) {
	s, _ := newLoopTestServer(t, noLLM(t), "u-lf")
	var h mcp.ToolHandler
	for _, tl := range s.loopFirstNewTools() {
		if tl.Name == mcptools.LFServiceHealthName {
			h = tl.Handler
		}
	}
	run := func(evidence string) string {
		stub, _ := json.Marshal(evidence)
		conv := &evalConvTurn{State: &chatContextState{}, Stubs: map[string]json.RawMessage{string(guidedServiceHealth): stub}}
		out, err := h(withChatEvalMode(context.Background(), &chatEvalMode{Conversation: conv}), json.RawMessage(`{"service":"checkout"}`))
		if err != nil {
			t.Fatal(err)
		}
		return lfBody(t, out.(lfResult))
	}
	empty, full := run(""), run("checkout: hata oranı %0,4, p95 210 ms.")
	if !agenttools.IsEmptyToolResult(empty) || !strings.Contains(empty, `"returned":0`) {
		t.Errorf("kanıtsız gövde boş sayılmalı: %s", empty)
	}
	if agenttools.IsEmptyToolResult(full) || strings.Contains(full, `"returned"`) {
		t.Errorf("dolu gövde boş sayılmamalı: %s", full)
	}
	d := agenttools.NewStuckDetector()
	d.Observe(mcptools.LFServiceHealthName, json.RawMessage(`{"service":"checkout"}`), empty, false)
	got := d.Observe(mcptools.LFServiceHealthName, json.RawMessage(`{"service":"checkout","range_s":86400}`), empty, false)
	if !containsString(got, agenttools.StuckSameResult) || !containsString(got, agenttools.StuckEmptyStreak) {
		t.Errorf("iki boş çağrı tıkanma nedenlerini üretmeliydi: %v", got)
	}
}

// Skill gölgesi döngü-önce turda kapalıdır (skill listeleri eski kataloğun
// adları); eski turda aynen sürer.
func TestLoopFirstTurnSwitchesSkillShadowOff(t *testing.T) {
	prev := chstore.CurrentCosreConversation()
	c := prev
	c.SkillShadow = true
	chstore.SetCosreConversation(c)
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
	ctx := withCosreV2Loop(context.Background())
	if !skillShadowOn(ctx) {
		t.Fatal("eski turda gölge açık kalmalı")
	}
	if skillShadowOn(withLFTurn(ctx, &lfTurn{})) {
		t.Error("döngü-önce turda gölge kapalı olmalı")
	}
	if h := newChatSkillShadow(withLFTurn(ctx, &lfTurn{}), nil, nil, skillSelectIn{Question: "checkout logları"}, nil); h != nil {
		t.Error("döngü-önce turda gölge kaydı kurulmamalı")
	}
}

// Kimlik satırı: kip açıkken sunucu yapılandırmadaki model adını isteme yazar;
// kapalıyken boş (istem bayt aynı).
func TestLoopFirstSelfMetaLine(t *testing.T) {
	s, _ := newLoopTestServer(t, noLLM(t), "u-lf")
	ctx := context.Background()
	if got := s.loopFirstSelfMetaLine(ctx, loopFirstTurn{}); got != "" {
		t.Fatalf("kip kapalıyken satır boş olmalı: %q", got)
	}
	model := s.copilot.ModelFor(ctx)
	got := s.loopFirstSelfMetaLine(ctx, loopFirstTurn{On: true})
	if model == "" || !strings.Contains(got, "`"+model+"`") || !strings.Contains(got, "CoSRE") || strings.Count(strings.TrimSpace(got), "\n") != 0 {
		t.Fatalf("tek satır ve model adı bekleniyordu (model %q): %q", model, got)
	}
	if (&Server{}).loopFirstSelfMetaLine(ctx, loopFirstTurn{On: true}) != "" {
		t.Error("asistan yapılandırılmamışken satır boş olmalı")
	}
}
