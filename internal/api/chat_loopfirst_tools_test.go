package api

// chat_loopfirst_tools_test.go — v0.10.2497 (loop-first audit dilim 3):
// döngü-önce kataloğunun boy pini, argüman → rota eşlemesi ve "bu commit hiçbir
// modele bu araçları sunmaz" kanıtı.

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// loopFirstTestCatalog — bugünkü v2 sohbet listesinden kurulan döngü-önce listesi.
func loopFirstTestCatalog(t *testing.T) []mcp.Tool {
	t.Helper()
	s, _ := newLoopTestServer(t, noLLM(t), "u-lf")
	d := s.mcpDeps()
	chat := mcptools.V2MergeTools(toolsForRole(mcptools.ChatToolListFor(d, "full"), "viewer"), toolsForRole(mcptools.V2OnlyTools(d), "viewer"))
	return s.loopFirstCatalog(chat, "viewer")
}

// loopFirstSpecs — modele giden spec listesi, copilot_chat.go'daki kurulumla aynı.
func loopFirstSpecs(tools []mcp.Tool, guided bool) []copilot.ToolSpec {
	specs := make([]copilot.ToolSpec, 0, len(tools))
	for _, tl := range tools {
		specs = append(specs, copilot.ToolSpec{Name: tl.Name, Description: chatToolSpecDescription(tl, false, guided),
			InputSchema: mcp.RenderSchemaToolsetMarkers(tl.InputSchema, false)})
	}
	return specs
}

// Katalog ratchet'i (audit Bölüm 3, "Dilim planı" satır 3): en çok 12 araç ve
// 12.288 B; sayım chat_loop_catalog.go'nun sayımıdır (specCatalogSize), iki
// açıklama görünümünde (toolDescriptions v1 ve v2).
func TestLoopFirstCatalogCeiling(t *testing.T) {
	tools := loopFirstTestCatalog(t)
	names := make([]string, 0, len(tools))
	for _, tl := range tools {
		names = append(names, tl.Name)
	}
	if !reflect.DeepEqual(names, mcptools.LoopFirstOrder()) {
		t.Fatalf("katalog tablo sırasında ve tam değil:\n got %v\nwant %v", names, mcptools.LoopFirstOrder())
	}
	for _, guided := range []bool{false, true} {
		specs := loopFirstSpecs(tools, guided)
		size := specCatalogSize(specs)
		for _, sp := range specs {
			one := specCatalogSize([]copilot.ToolSpec{sp})
			t.Logf("toolDescriptions v2=%v %-16s %5d B (açıklama %d + şema %d)", guided, sp.Name, one.Bytes(), one.DescBytes, one.SchemaBytes)
		}
		t.Logf("toolDescriptions v2=%v TOPLAM %d araç, %d B", guided, size.Tools, size.Bytes())
		if size.Tools > mcptools.LoopFirstMaxTools {
			t.Errorf("döngü-önce kataloğu %d araç > tavan %d", size.Tools, mcptools.LoopFirstMaxTools)
		}
		if size.Bytes() > mcptools.LoopFirstMaxBytes {
			t.Errorf("döngü-önce kataloğu (toolDescriptions v2=%v) %d B > tavan %d B — açıklamayı ya da şemayı kısalt", guided, size.Bytes(), mcptools.LoopFirstMaxBytes)
		}
	}
}

// Yedi yeni araç: açıklama + ne zaman / ne zaman değil dolu, rol kapısı yok,
// her enum kapalı, range_s tavanlı; argüman yapısı şemanın birebir aynası.
func TestLoopFirstNewToolContracts(t *testing.T) {
	s, _ := newLoopTestServer(t, noLLM(t), "u-lf")
	tools := s.loopFirstNewTools()
	if got := len(tools); got != len(mcptools.LoopFirstNewNames()) {
		t.Fatalf("%d yeni araç, %d bekleniyordu", got, len(mcptools.LoopFirstNewNames()))
	}
	argTypes := map[string]any{
		mcptools.LFServiceHealthName: mcptools.LFServiceHealthArgs{}, mcptools.LFTeamOverviewName: mcptools.LFTeamOverviewArgs{},
		mcptools.LFProblemsName: mcptools.LFProblemsArgs{}, mcptools.LFTopErrorsName: mcptools.LFTopErrorsArgs{},
		mcptools.LFMetricChartName: mcptools.LFMetricChartArgs{}, mcptools.LFCompareWindowsName: mcptools.LFCompareWindowsArgs{},
		mcptools.LFDependenciesName: mcptools.LFDependenciesArgs{},
	}
	for _, tl := range tools {
		if tl.ShortDescription == "" || tl.WhenToUse == "" || tl.WhenNot == "" || tl.Handler == nil {
			t.Errorf("%s: açıklama / ne zaman / ne zaman değil / yürütücü boş", tl.Name)
		}
		if tl.MinRole != "" || tl.Approval {
			t.Errorf("%s: sarılan guided rota rol kapısı taşımaz", tl.Name)
		}
		props, _ := tl.InputSchema["properties"].(map[string]any)
		rs, _ := props["range_s"].(map[string]any)
		if rs["maximum"] == nil {
			t.Errorf("%s: range_s tavansız", tl.Name)
		}
		want := map[string]bool{}
		rt := reflect.TypeOf(argTypes[tl.Name])
		for i := 0; i < rt.NumField(); i++ {
			want[strings.Split(rt.Field(i).Tag.Get("json"), ",")[0]] = true
		}
		for k, v := range props {
			if !want[k] {
				t.Errorf("%s: şemada %q var, argüman yapısında yok", tl.Name, k)
			}
			delete(want, k)
			p, _ := v.(map[string]any)
			if p["description"] == nil {
				t.Errorf("%s.%s: açıklamasız argüman", tl.Name, k)
			}
		}
		for k := range want {
			t.Errorf("%s: argüman yapısında %q var, şemada yok", tl.Name, k)
		}
	}
	// Metrik ailesi enum'u guided şablon kataloğuyla aynı küme.
	var ids []string
	for _, tpl := range metricChartCatalogue {
		ids = append(ids, tpl.ID)
	}
	if !reflect.DeepEqual(ids, mcptools.LFMetricFamilies) {
		t.Errorf("metric enum'u şablon kataloğundan saptı:\n got %v\nwant %v", mcptools.LFMetricFamilies, ids)
	}
}

// Bu commit hiçbir modele bu araçları sunmaz: kayıt defteri, v1 ve v2 sohbet
// görünümleri ve dış MCP sunucusu yedi adı taşımaz (mevcut istek gövdeleri bu
// listelerden kurulur; altın dosyalar ve katalog pinleri ayrıca değişmeden geçer).
func TestLoopFirstToolsAreNotInAnyExistingCatalogue(t *testing.T) {
	s, _ := newLoopTestServer(t, noLLM(t), "u-lf")
	d := s.mcpDeps()
	// Dış MCP sunucusu yalnız kayıt defterinden kaydeder (mcptools.Register):
	// defterde olmayan ad sunucuda da olamaz.
	srv := mcp.New("coremetry", "test")
	mcptools.Register(srv, d)
	if srv.ToolCount() == 0 || srv.ToolCount() > len(mcptools.ToolList(d)) {
		t.Fatalf("dış MCP sunucusu kayıt defterinin dışından araç kaydetti: %d > %d", srv.ToolCount(), len(mcptools.ToolList(d)))
	}
	views := map[string][]string{}
	for name, list := range map[string][]mcp.Tool{
		"kayıt defteri (dış MCP'nin tek kaynağı)": mcptools.ToolList(d), "v1 sohbeti (full)": mcptools.ChatToolListFor(d, "full"), "v1 sohbeti (simple)": mcptools.ChatToolListFor(d, "simple"),
		"v2 görünümü (full)": mcptools.V2ToolList(d, "full"), "v2 görünümü (simple)": mcptools.V2ToolList(d, "simple"), "v2 ekleri": mcptools.V2OnlyTools(d),
	} {
		for _, tl := range list {
			views[name] = append(views[name], tl.Name)
		}
	}
	for view, names := range views {
		if len(names) == 0 {
			t.Fatalf("%s boş okundu", view)
		}
		for _, n := range mcptools.LoopFirstNewNames() {
			if containsString(names, n) {
				t.Errorf("%s döngü-önce aracını taşıyor: %s", view, n)
			}
		}
	}
}

func TestLoopFirstPlans(t *testing.T) {
	type want struct {
		intent guidedIntent
		answer lfAnswerKind
		view   string
	}
	check := func(name string, c lfCall, err error, w want) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if c.Route.Intent != w.intent || c.Answer != w.answer || c.View != w.view {
			t.Errorf("%s: rota %q cevap %q görünüm %q; beklenen %q %q %q", name, c.Route.Intent, c.Answer, c.View, w.intent, w.answer, w.view)
		}
	}
	for aspect, w := range map[string]want{
		"": {guidedServiceHealth, lfAnswerNone, "general"}, "pods": {guidedPodHealth, lfAnswerNone, "pods"},
		"database": {guidedDBHealth, lfAnswerNone, "database"}, "messaging": {guidedMessagingHealth, lfAnswerNone, "messaging"},
		"resources": {guidedResourceInvestigation, lfAnswerNone, "resources"}, "checklist": {guidedServiceHealthcheck, lfAnswerHealthcheck, "checklist"},
		"report": {guidedServiceReport, lfAnswerNone, "report"},
	} {
		c, err := lfPlanServiceHealth(mcptools.LFServiceHealthArgs{Service: " checkout ", Aspect: aspect, Env: "prod"})
		check("service_health/"+aspect, c, err, w)
		if c.Route.Service != "checkout" || c.Route.Env != "prod" || c.RangeS != 3600 {
			t.Errorf("service_health/%s: kapsam %+v pencere %d", aspect, c.Route.Service, c.RangeS)
		}
	}
	c, err := lfPlanServiceHealth(mcptools.LFServiceHealthArgs{Service: "checkout", Others: []string{"payments", "checkout", " ", "a", "b", "c", "d"}})
	check("service_health/others", c, err, want{guidedFamilyHealth, lfAnswerNone, "general"})
	if !reflect.DeepEqual(c.Route.Family, []string{"checkout", "payments", "a", "b", "c"}) {
		t.Errorf("servis kümesi tekil ve en çok 5 olmalı: %v", c.Route.Family)
	}
	for view, in := range map[string]guidedIntent{"": guidedMyServices, "problems": guidedMyProblems, "exceptions": guidedMyExceptions, "top_errors": guidedMyTopErrors} {
		c, err := lfPlanTeamOverview(mcptools.LFTeamOverviewArgs{View: view})
		check("team_overview/own/"+view, c, err, want{in, lfAnswerNone, firstNonEmpty(view, "services")})
	}
	for view, in := range map[string]guidedIntent{"services": guidedTeamServices, "exceptions": guidedTeamExceptions, "top_errors": guidedTeamTopErrors} {
		c, err := lfPlanTeamOverview(mcptools.LFTeamOverviewArgs{Team: "platform", View: view})
		check("team_overview/named/"+view, c, err, want{in, lfAnswerNone, view})
		if c.Route.Team != "platform" {
			t.Errorf("takım rotaya yazılmadı: %+v", c.Route.Team)
		}
	}
	c, err = lfPlanProblems(mcptools.LFProblemsArgs{})
	check("problems/open", c, err, want{guidedProblems, lfAnswerNone, "open"})
	c, err = lfPlanProblems(mcptools.LFProblemsArgs{View: "root_cause", Service: "checkout"})
	check("problems/root_cause/service", c, err, want{guidedRootCause, lfAnswerNone, "root_cause"})
	c, err = lfPlanProblems(mcptools.LFProblemsArgs{View: "root_cause"})
	check("problems/root_cause/fleet", c, err, want{guidedProblems, lfAnswerNone, "root_cause"})
	if !c.Route.ProblemsRootCause {
		t.Error("servissiz kök neden problems_root_cause demetine gitmeli")
	}
	c, err = lfPlanProblems(mcptools.LFProblemsArgs{View: "window_events"})
	check("problems/window_events", c, err, want{guidedShiftSummary, lfAnswerNone, "window_events"})
	if c.RangeS != lfShiftDefaultRangeS {
		t.Errorf("pencere olayları varsayılanı 12 sa olmalı: %d", c.RangeS)
	}
	c, err = lfPlanTopErrors(mcptools.LFTopErrorsArgs{})
	check("top_errors/fleet", c, err, want{guidedTopErrorServices, lfAnswerNone, "services"})
	c, err = lfPlanTopErrors(mcptools.LFTopErrorsArgs{Service: "checkout"})
	check("top_errors/operations", c, err, want{guidedTopErrorOps, lfAnswerNone, "operations"})
	c, err = lfPlanTopErrors(mcptools.LFTopErrorsArgs{Service: "checkout", Breakdown: "exceptions"})
	check("top_errors/exceptions", c, err, want{guidedServiceExceptions, lfAnswerNone, "exceptions"})
	c, err = lfPlanMetricChart(mcptools.LFMetricChartArgs{Service: "checkout", Metric: "cpu", GroupBy: "pod", Env: "prod"})
	check("metric_chart/family", c, err, want{guidedMetricChart, lfAnswerNone, "cpu"})
	if c.Route.ChartTemplate != "cpu" || c.Route.ChartGroupBy != "pod" || !c.Route.ChartEnvAsked {
		t.Errorf("metric_chart rotası: %+v", c.Route)
	}
	c, err = lfPlanMetricChart(mcptools.LFMetricChartArgs{PromQL: " up{job=\"x\"} ", Metric: "cpu"})
	check("metric_chart/promql", c, err, want{guidedMetricChart, lfAnswerNone, "promql"})
	if c.Route.ChartPromQL != `up{job="x"}` || c.Route.ChartTemplate != "" {
		t.Errorf("yapıştırılan PromQL kazanmalı: %+v", c.Route)
	}
	c, err = lfPlanCompareWindows(mcptools.LFCompareWindowsArgs{Service: "checkout", Baseline: "deploy"})
	check("compare_windows/deploy", c, err, want{guidedDeployImpact, lfAnswerNone, "deploy"})
	c, err = lfPlanCompareWindows(mcptools.LFCompareWindowsArgs{Service: "checkout"})
	check("compare_windows/previous", c, err, want{guidedWindowCompare, lfAnswerNone, "previous"})
	if c.Baseline != "previous" {
		t.Errorf("taban penceresi plana yazılmadı: %q", c.Baseline)
	}
	c, err = lfPlanDependencies(mcptools.LFDependenciesArgs{Service: "checkout"})
	check("dependencies/topology", c, err, want{guidedServiceTopology, lfAnswerTopology, "topology"})
	c, err = lfPlanDependencies(mcptools.LFDependenciesArgs{Service: "checkout", View: "outbound", Target: "/v1/pay"})
	check("dependencies/outbound/path", c, err, want{guidedOutboundCall, lfAnswerOutbound, "outbound"})
	if c.ProbePath != "/v1/pay" || c.Route.OutboundPeer != "" {
		t.Errorf("yol sondaya gitmeli: %+v", c)
	}
	c, err = lfPlanDependencies(mcptools.LFDependenciesArgs{Service: "checkout", View: "outbound", Target: "gateway.example.test"})
	check("dependencies/outbound/host", c, err, want{guidedOutboundCall, lfAnswerOutbound, "outbound"})
	if c.Route.OutboundPeer != "gateway.example.test" || c.ProbePath != "" {
		t.Errorf("host rotaya yazılmalı: %+v", c)
	}
	c, err = lfPlanDependencies(mcptools.LFDependenciesArgs{Service: "checkout", View: "fanout", Target: "payments", Then: "ledger"})
	check("dependencies/fanout", c, err, want{guidedFanout, lfAnswerNone, "fanout"})
	if c.Route.PairFrom != "checkout" || c.PairTarget != "payments" || c.FanoutTarget != "ledger" {
		t.Errorf("fanout düğümleri: %+v", c)
	}
	c, err = lfPlanDependencies(mcptools.LFDependenciesArgs{Service: "checkout", View: "call_period", Target: "payments"})
	check("dependencies/call_period", c, err, want{guidedCallPeriod, lfAnswerNone, "call_period"})
}

// Kapalı küme dışı değer ve eksik zorunlu alan adlandırılmış hata döner
// (model sınıfı ve ipucunu görür); hiçbir demet koşmaz.
func TestLoopFirstPlanRejectsOpenValues(t *testing.T) {
	for name, err := range map[string]error{
		"aspect":            second(lfPlanServiceHealth(mcptools.LFServiceHealthArgs{Service: "a", Aspect: "everything"})),
		"servis yok":        second(lfPlanServiceHealth(mcptools.LFServiceHealthArgs{})),
		"others + aspect":   second(lfPlanServiceHealth(mcptools.LFServiceHealthArgs{Service: "a", Others: []string{"b"}, Aspect: "pods"})),
		"takım problemleri": second(lfPlanTeamOverview(mcptools.LFTeamOverviewArgs{Team: "platform", View: "problems"})),
		"view":              second(lfPlanProblems(mcptools.LFProblemsArgs{View: "closed"})),
		"operations servis": second(lfPlanTopErrors(mcptools.LFTopErrorsArgs{Breakdown: "operations"})),
		"metric":            second(lfPlanMetricChart(mcptools.LFMetricChartArgs{Metric: "disk"})),
		"metric boş":        second(lfPlanMetricChart(mcptools.LFMetricChartArgs{Service: "a"})),
		"baseline":          second(lfPlanCompareWindows(mcptools.LFCompareWindowsArgs{Service: "a", Baseline: "last_year"})),
		"outbound hedefsiz": second(lfPlanDependencies(mcptools.LFDependenciesArgs{Service: "a", View: "outbound"})),
		"fanout eksik":      second(lfPlanDependencies(mcptools.LFDependenciesArgs{Service: "a", View: "fanout", Target: "b"})),
	} {
		var te mcp.ToolErrorer
		if !errors.As(err, &te) || te.ToolError().Error != mcp.ToolErrBadArgs || te.ToolError().Hint == "" {
			t.Errorf("%s: adlandırılmış bad_args + ipucu bekleniyordu: %v", name, err)
		}
	}
}

func second[T any](_ T, err error) error { return err }

func TestLoopFirstCompareWindows(t *testing.T) {
	to := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	from := to.Add(-time.Hour)
	for base, shift := range map[string]time.Duration{"previous": time.Hour, "yesterday": 24 * time.Hour, "last_week": 7 * 24 * time.Hour} {
		w := lfCompareWindows(base, from, to, 3600, nil)
		if len(w) != 2 || !w[1].From.Equal(from) || !w[1].To.Equal(to) || !w[0].From.Equal(from.Add(-shift)) || !w[0].To.Equal(to.Add(-shift)) {
			t.Errorf("%s: pencereler %+v", base, w)
		}
	}
}

// Grafik çitleri modele giden metinden ayrılır ve sunucunun kendi biçimiyle
// toplayıcıya yazılır; toplayıcı bir kez boşalır.
func TestLoopFirstChartsAndLinksGoToTheCollector(t *testing.T) {
	fence := chartFence(guidedChartSpec{Title: "checkout · error_rate", Service: "checkout", Agg: "error_rate", RangeS: 3600})
	text, charts := lfSplitCharts("RED özeti\n" + fence + "Açık problem yok.\n")
	if strings.Contains(text, "```") || !strings.Contains(text, "RED özeti") || !strings.Contains(text, "Açık problem yok.") {
		t.Fatalf("metin çitsiz ve eksiksiz olmalı: %q", text)
	}
	if len(charts) != 1 || charts[0] != fence {
		t.Fatalf("çit sunucu biçimiyle korunmalı: %q", charts)
	}
	lt := &lfTurn{}
	ctx := withLFTurn(context.Background(), lt)
	noEmit := func(string, any) {}
	lfTurnFrom(ctx).add(lfOut{charts: charts, links: []guidedAnswerLink{{Label: "Servis", Href: "/service?name=checkout"}}})
	gotC, gotL := lt.drainTo(noEmit, nil)
	if len(gotC) != 1 || len(gotL) != 1 {
		t.Fatalf("toplayıcı: %v %v", gotC, gotL)
	}
	if c2, l2 := lt.drainTo(noEmit, nil); len(c2)+len(l2) != 0 {
		t.Fatal("toplayıcı ikinci kez boş dönmeli")
	}
	lfTurnFrom(context.Background()).add(lfOut{charts: charts}) // toplayıcı yok → no-op
}

// Uçtan uca yürütücü (demet konuşma kipinin sahtesinden): gövde kısa alanlarla
// başlar, kanıt metni çitsizdir, çit ve rota bağlantısı toplayıcıya gider;
// sahte veride gerçek depoya telemetri okuması yapılmaz.
func TestLoopFirstHandlerWrapsTheGuidedBundle(t *testing.T) {
	s, _ := newLoopTestServer(t, noLLM(t), "u-lf")
	fence := chartFence(guidedChartSpec{Title: "checkout · error_rate", Service: "checkout", Agg: "error_rate", RangeS: 3600})
	stub, _ := json.Marshal("checkout: hata oranı %0,4, p95 210 ms.\n" + fence + "Açık problem yok.")
	conv := &evalConvTurn{State: &chatContextState{}, Stubs: map[string]json.RawMessage{string(guidedServiceHealth): stub}}
	lt := &lfTurn{}
	ctx := withLFTurn(withChatEvalMode(context.Background(), &chatEvalMode{Conversation: conv}), lt)
	var h mcp.ToolHandler
	for _, tl := range s.loopFirstNewTools() {
		if tl.Name == mcptools.LFServiceHealthName {
			h = tl.Handler
		}
	}
	out, err := h(ctx, json.RawMessage(`{"service":"checkout","env":"prod","range_s":60}`))
	if err != nil {
		t.Fatal(err)
	}
	res, ok := out.(lfResult)
	if !ok {
		t.Fatalf("gövde lfResult değil: %T", out)
	}
	if res.Tool != mcptools.LFServiceHealthName || res.View != "general" || res.Service != "checkout" || res.Env != "prod" || res.WindowS != 300 {
		t.Errorf("kısa alanlar: %+v", res)
	}
	if strings.Contains(res.Evidence, "```") || !strings.Contains(res.Evidence, "p95 210 ms") || !strings.Contains(res.Evidence, "Açık problem yok.") {
		t.Errorf("kanıt çitsiz ve eksiksiz olmalı: %q", res.Evidence)
	}
	if res.Telemetry != "" {
		t.Errorf("sahte veride telemetri okuması yapılmamalı: %q", res.Telemetry)
	}
	b, _ := json.Marshal(res)
	if i, j := strings.Index(string(b), `"window_s"`), strings.Index(string(b), `"evidence"`); i < 0 || j < i {
		t.Errorf("kısa alanlar kanıttan önce gelmeli: %s", b)
	}
	charts, links := lt.drainTo(func(string, any) {}, nil)
	if len(charts) != 1 || charts[0] != fence {
		t.Errorf("grafik çiti toplayıcıda olmalı: %q", charts)
	}
	if len(links) == 0 || len(links) > lfMaxLinks {
		t.Errorf("rota bağlantıları (guidedAnswerLinks) toplayıcıda olmalı: %+v", links)
	}
	if calls := conv.snapshot(); len(calls) != 1 || calls[0].Name != string(guidedServiceHealth) {
		t.Errorf("demet guided dağıtımından bir kez okunmalı: %+v", calls)
	}
}

// explain_trace görünümü: trace_id kayıt defterindeki yürütücüye AYNEN gider;
// birden çok ya da hiç kimlik adlandırılmış hata.
func TestLoopFirstExplainTraceDelegatesTraceID(t *testing.T) {
	s, _ := newLoopTestServer(t, noLLM(t), "u-lf")
	var got json.RawMessage
	h := s.lfExplainTrace(func(_ context.Context, raw json.RawMessage) (any, error) {
		got = raw
		return map[string]any{"found": true}, nil
	})
	in := json.RawMessage(`{"trace_id":"0123456789abcdef0123456789abcdef","services":["checkout"]}`)
	if _, err := h(context.Background(), in); err != nil || string(got) != string(in) {
		t.Fatalf("trace_id argümanı aynen iletilmeli: %s (%v)", got, err)
	}
	for _, bad := range []string{`{}`, `{"trace_id":"0123456789abcdef0123456789abcdef","span_id":"0123456789abcdef"}`, `{"span_id":"kısa"}`} {
		_, err := h(context.Background(), json.RawMessage(bad))
		var te mcp.ToolErrorer
		if !errors.As(err, &te) || te.ToolError().Error != mcp.ToolErrBadArgs {
			t.Errorf("%s: bad_args bekleniyordu: %v", bad, err)
		}
	}
}
