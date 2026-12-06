package api

// ai_evalset_lfmap_test.go — v0.10.2506: döngü-önce yolun doğru ölçümü.
//
// Modelsiz kanıt: eşleme tablosu gömülü kümelerin bütün araç adlarını kapsar
// ve yalnız 12 araca (ve şemalarındaki değerlere) işaret eder; döngü-önce
// yoldan cevaplanan vakada klasik beklenti karşılığıyla karşılanır, klasik
// yolda puanlama aynı kalır; karşılığı olmayan beklenti uygulanamaz sayılır;
// çağrı tavanı ve metin kapıları iki yolda aynıdır; rapor ve karne yolu vaka
// ve özet düzeyinde yazar.

import (
	"context"
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/copilot/evalset"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// evalSetToolNames — gömülü üç kümenin (tek çağrı + ajan, konuşma, gerçek
// soru tohumu) araç beklentilerinde geçen bütün adlar.
func evalSetToolNames(t *testing.T) map[string]bool {
	t.Helper()
	names := map[string]bool{}
	add := func(lists ...[]string) {
		for _, l := range lists {
			for _, n := range l {
				names[n] = true
			}
		}
	}
	single, err := loadEvalsetCases()
	if err != nil {
		t.Fatal(err)
	}
	seed, err := evalRealSeedLoader()
	if err != nil {
		t.Fatal(err)
	}
	conv, err := loadEvalConversationFS(evalset.ConversationFS)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range append(append(single, seed...), conv...) {
		add(c.Expect.ExpectedTools, c.Expect.AnyOfTools, c.Expect.ForbiddenTools)
		for _, a := range c.Expect.ExpectArgs { // v0.10.2533 — detay soruları gömülü kümede
			add(a.Tools)
		}
		for _, tr := range c.Turns {
			add(tr.Expect.AnyOfCalls, tr.Expect.ForbiddenCalls)
		}
	}
	if len(names) < 40 {
		t.Fatalf("kümelerden yalnız %d araç adı okundu", len(names))
	}
	return names
}

// Kümelerde geçen her ad ya döngü-önce aracıdır, ya tabloda karşılığıyla, ya
// da "karşılığı yok" gerekçesiyle durur; tabloda kümelerde geçmeyen satır yok.
func TestEvalLoopFirstToolMapCoversEvalSets(t *testing.T) {
	names := evalSetToolNames(t)
	var unmapped []string
	for n := range names {
		if _, ok := evalLFRow(n); !ok && !mcptools.IsLoopFirstTool(n) {
			unmapped = append(unmapped, n)
		}
	}
	sort.Strings(unmapped)
	if len(unmapped) > 0 {
		t.Fatalf("eşleme tablosunda olmayan araç adları (karşılığını ya da \"karşılığı yok\" gerekçesini ekle): %v", unmapped)
	}
	seen := map[string]bool{}
	for _, r := range evalLoopFirstToolMap {
		switch {
		case seen[r.Legacy]:
			t.Errorf("%s: tabloda iki kez", r.Legacy)
		case mcptools.IsLoopFirstTool(r.Legacy):
			t.Errorf("%s: zaten döngü-önce aracı, satır gereksiz", r.Legacy)
		case !names[r.Legacy]:
			t.Errorf("%s: gömülü kümelerde geçmiyor (bayat satır)", r.Legacy)
		case len(r.Alts) == 0 && strings.TrimSpace(r.Why) == "":
			t.Errorf("%s: karşılığı yok ama gerekçe boş", r.Legacy)
		case len(r.Alts) > 0 && r.Why != "":
			t.Errorf("%s: hem karşılık hem \"karşılığı yok\" gerekçesi", r.Legacy)
		}
		seen[r.Legacy] = true
	}
}

// Karşılıklar yalnız 12 araca işaret eder; argüman ve değerleri aracın
// şemasındaki kapalı kümedendir ("" = argüman verilmemiş).
func TestEvalLoopFirstToolMapTargetsCatalog(t *testing.T) {
	enums := map[string]map[string][]string{}
	for _, tl := range mcptools.LoopFirstNewTools(func(string) mcp.ToolHandler {
		return func(context.Context, json.RawMessage) (any, error) { return nil, nil }
	}) {
		props, _ := tl.InputSchema["properties"].(map[string]any)
		enums[tl.Name] = map[string][]string{}
		for arg, raw := range props {
			if p, ok := raw.(map[string]any); ok {
				if vals, ok := p["enum"].([]string); ok {
					enums[tl.Name][arg] = vals
				}
			}
		}
	}
	if len(enums) != len(mcptools.LoopFirstNewNames()) {
		t.Fatalf("şema okunamadı: %d araç", len(enums))
	}
	for _, r := range evalLoopFirstToolMap {
		for _, a := range r.Alts {
			if !mcptools.IsLoopFirstTool(a.Tool) {
				t.Errorf("%s → %s: döngü-önce aracı değil", r.Legacy, a.Tool)
				continue
			}
			if a.Arg == "" {
				if len(a.Vals) > 0 {
					t.Errorf("%s → %s: argümansız karşılıkta değer listesi", r.Legacy, a.Tool)
				}
				continue
			}
			allowed, ok := enums[a.Tool][a.Arg]
			if !ok {
				t.Errorf("%s → %s: %q şemada kapalı değerli argüman değil", r.Legacy, a.Tool, a.Arg)
				continue
			}
			if len(a.Vals) == 0 {
				t.Errorf("%s → %s[%s]: değer listesi boş", r.Legacy, a.Tool, a.Arg)
			}
			for _, v := range a.Vals {
				if v != "" && !evalNameIn(v, allowed) {
					t.Errorf("%s → %s[%s]: %q şemada yok (%v)", r.Legacy, a.Tool, a.Arg, v, allowed)
				}
			}
		}
	}
}

// Eşleme hiçbir gömülü beklentiyi çelişkiye düşürmez: beklenen ve yasak
// okumayı birlikte taşıyan her vaka / tur için, döngü-önce yolda beklentiyi
// karşılayan ve yasağa takılmayan en az bir çağrı vardır.
func TestEvalLoopFirstToolMapNoExpectForbidConflict(t *testing.T) {
	candidates := func(name string) []evalLFCall {
		if mcptools.IsLoopFirstTool(name) {
			return []evalLFCall{{Name: name, Args: `{}`}}
		}
		r, _ := evalLFRow(name)
		var out []evalLFCall
		for _, a := range r.Alts {
			if a.Arg == "" {
				out = append(out, evalLFCall{Name: a.Tool, Args: `{}`})
				continue
			}
			for _, v := range a.Vals {
				args, _ := json.Marshal(map[string]string{a.Arg: v})
				out = append(out, evalLFCall{Name: a.Tool, Args: string(args)})
			}
		}
		return out
	}
	check := func(where string, anyOf, forbidden []string) {
		if len(anyOf) == 0 || len(forbidden) == 0 || evalLFNotApplicable(evalPathLoopFirst, nil, anyOf) != "" {
			return
		}
		for _, n := range anyOf {
			for _, call := range candidates(n) {
				clean := true
				for _, f := range forbidden {
					if _, hit := evalLFSatisfiedBy(f, []evalLFCall{call}); hit || f == call.Name {
						clean = false
					}
				}
				if clean {
					return
				}
			}
		}
		t.Errorf("%s: döngü-önce yolda beklenen %v yasak %v ile çelişiyor", where, anyOf, forbidden)
	}
	single, _ := loadEvalsetCases()
	seed, _ := evalRealSeedLoader()
	conv, _ := loadEvalConversationFS(evalset.ConversationFS)
	n := 0
	for _, c := range append(append(single, seed...), conv...) {
		check(c.ID, append(append([]string{}, c.Expect.ExpectedTools...), c.Expect.AnyOfTools...), c.Expect.ForbiddenTools)
		for i, tr := range c.Turns {
			check(c.ID+"/tur "+string(rune('1'+i)), tr.Expect.AnyOfCalls, tr.Expect.ForbiddenCalls)
			n++
		}
	}
	if n == 0 {
		t.Fatal("hiç tur denetlenmedi")
	}
}

func lfStep(name, args string) chstore.CosreTool {
	return chstore.CosreTool{Name: name, Args: args, OK: true}
}

// Ajan vakası: döngü-önce yolda klasik beklenti karşılığıyla karşılanır
// (argüman duyarlı); klasik yolda aynı iz bugünkü ihlali üretir.
func TestScoreEvalAgentCaseLoopFirstMapping(t *testing.T) {
	seven := make([]chstore.CosreTool, 7)
	for i := range seven {
		seven[i] = lfStep(mcptools.LFServiceHealthName, `{"service":"checkout"}`)
	}
	for _, tc := range []struct {
		name  string
		e     evalExpect
		tools []chstore.CosreTool
		lf    []string // döngü-önce yolun ihlalleri
		leg   []string // klasik yolun ihlalleri (bugünkü metin)
	}{
		{"expected: varsayılan görünüm karşılar", evalExpect{ExpectedTools: []string{"list_problems"}},
			[]chstore.CosreTool{lfStep(mcptools.LFProblemsName, `{"service":"checkout"}`)},
			nil, []string{"missing tool: list_problems"}},
		{"expected: yanlış görünüm karşılamaz", evalExpect{ExpectedTools: []string{"list_problems"}},
			[]chstore.CosreTool{lfStep(mcptools.LFProblemsName, `{"view":"root_cause"}`)},
			[]string{"missing tool: list_problems (döngü-önce karşılığı problems[view=varsayılan|open] | team_overview[view=problems] da çağrılmadı)"},
			[]string{"missing tool: list_problems"}},
		{"expected: argüman duyarlı (veritabanı yönü)", evalExpect{ExpectedTools: []string{"get_db_health"}},
			[]chstore.CosreTool{lfStep(mcptools.LFServiceHealthName, `{"service":"checkout","aspect":"database"}`)},
			nil, []string{"missing tool: get_db_health"}},
		{"expected: genel sağlık veritabanı sağlığını karşılamaz", evalExpect{ExpectedTools: []string{"get_db_health"}},
			[]chstore.CosreTool{lfStep(mcptools.LFServiceHealthName, `{"service":"checkout"}`)},
			[]string{"missing tool: get_db_health (döngü-önce karşılığı service_health[aspect=database] da çağrılmadı)"},
			[]string{"missing tool: get_db_health"}},
		{"anyOf: listeden birinin karşılığı yeter", evalExpect{AnyOfTools: []string{"list_exception_groups", "get_exception_samples"}},
			[]chstore.CosreTool{lfStep(mcptools.LFTopErrorsName, `{"service":"checkout","breakdown":"exceptions"}`)},
			nil, []string{"missing any of tools: [list_exception_groups get_exception_samples]"}},
		{"anyOf: karşılık çağrılmadı", evalExpect{AnyOfTools: []string{"endpoint_metrics"}},
			[]chstore.CosreTool{lfStep(mcptools.LFServiceHealthName, `{"service":"checkout"}`)},
			[]string{"missing any of tools: [endpoint_metrics] (döngü-önce yol; karşılıklar da çağrılmadı)"},
			[]string{"missing any of tools: [endpoint_metrics]"}},
		{"başarısız çağrı karşılamaz", evalExpect{ExpectedTools: []string{"get_topology"}},
			[]chstore.CosreTool{{Name: mcptools.LFDependenciesName, Args: `{"service":"checkout"}`, Error: "timeout"}},
			[]string{"missing tool: get_topology (döngü-önce karşılığı dependencies da çağrılmadı)"},
			[]string{"missing tool: get_topology"}},
		{"yasak: karşılığı da yasak", evalExpect{ForbiddenTools: []string{"get_service_health"}},
			[]chstore.CosreTool{lfStep(mcptools.LFServiceHealthName, `{"service":"checkout"}`)},
			[]string{"forbidden tool: get_service_health (döngü-önce karşılığı service_health)"}, nil},
		// v0.10.2570 (operatör 2026-12-05) — döngü-önce yolda çağrı tavanı düşürmez; klasik yolda düşürür.
		{"çağrı tavanı yalnız klasik yolda", evalExpect{AnyOfTools: []string{"get_service_health"}, MaxToolCalls: intp(6)}, seven,
			nil, []string{"missing any of tools: [get_service_health]", "tool calls 7 > 6"}},
		{"servis adı kapısı gevşemez", evalExpect{AnyOfTools: []string{"get_service_health"}, MustContain: []string{"checkout"}},
			[]chstore.CosreTool{lfStep(mcptools.LFServiceHealthName, `{"service":"checkout"}`)},
			[]string{"missing: checkout"}, []string{"missing any of tools: [get_service_health]", "missing: checkout"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := agentCase("x", tc.e)
			o := evalAgentOutcome{Tier: "loop", Status: "ok", Answer: "sonuç hazır", Tools: tc.tools}
			o.Route = loopFirstRoute
			if got, _ := scoreEvalAgentCase(c, o, evalAgentStats{}, ""); !reflect.DeepEqual(got, tc.lf) {
				t.Errorf("döngü-önce: %q, beklenen %q", got, tc.lf)
			}
			o.Route = ""
			if got, _ := scoreEvalAgentCase(c, o, evalAgentStats{}, ""); !reflect.DeepEqual(got, tc.leg) {
				t.Errorf("klasik: %q, beklenen %q", got, tc.leg)
			}
		})
	}
}

// Karşılığı olmayan beklenti döngü-önce yolda uygulanamaz (atlanır, kaldı
// değil); klasik yolda vaka bugünkü gibi puanlanır. Yol sonuca yazılır.
func TestEvalAgentCaseNotApplicableOnLoopFirst(t *testing.T) {
	agent := func(route string) evalAgentFn {
		return func(context.Context, evalCase) (evalAgentOutcome, evalAgentStats, error) {
			return evalAgentOutcome{Tier: "loop", Route: route, Status: "ok", Answer: "kod çözülemedi",
				Tools: []chstore.CosreTool{lfStep("resolve_entity", `{"name":"x"}`)}}, evalAgentStats{Rounds: 1}, nil
		}
	}
	c := agentCase("na", evalExpect{ExpectedTools: []string{"resolve_business_code"}})
	out := runEvalAgentCase(context.Background(), agent(loopFirstRoute), c, "full")
	if !out.Skipped || out.LoopPath != evalPathLoopFirst || len(out.Fails) != 0 ||
		!strings.HasPrefix(out.SkipReason, "döngü-önce yolda uygulanamaz: ") || !strings.Contains(out.SkipReason, "resolve_business_code") {
		t.Fatalf("döngü-önce: %+v", out)
	}
	res := evalCaseResultFrom(c, out, "", "")
	if res.OK || !res.Skipped || res.LoopPath != evalPathLoopFirst || evalCasePath(res) != evalPathLoopFirst {
		t.Fatalf("panel satırı: %+v", res)
	}
	out = runEvalAgentCase(context.Background(), agent("service_health"), c, "full")
	if out.Skipped || out.LoopPath != evalPathLegacy || !reflect.DeepEqual(out.Fails, []string{"missing tool: resolve_business_code"}) {
		t.Fatalf("klasik: %+v", out)
	}
	// anyOf: tek bir karşılanabilir ad vakayı uygulanır kılar; hiçbiri yoksa uygulanamaz.
	if na := evalLFNotApplicable(evalPathLoopFirst, nil, []string{"read_source_code", "search_logs"}); na != "" {
		t.Errorf("karşılanabilir ad varken uygulanamaz dendi: %s", na)
	}
	if na := evalLFNotApplicable(evalPathLoopFirst, nil, []string{"read_source_code", "tabloda_olmayan"}); !strings.Contains(na, "eşleme tablosunda yok") || !strings.Contains(na, "kod turu") {
		t.Errorf("gerekçe: %q", na)
	}
	if na := evalLFNotApplicable(evalPathLegacy, []string{"resolve_business_code"}, nil); na != "" {
		t.Errorf("klasik yolda uygulanamaz kararı olmaz: %s", na)
	}
}

// Döngü sondası: 12 araçlık katalogda klasik ad sunulmaz; karşılığı
// sunuluyorsa kurulum farkı sayılmaz (klasik denetim aynı kalır).
func TestEvalLFHarnessGap(t *testing.T) {
	c := agentCase("gap", evalExpect{ExpectedTools: []string{"list_problems"}, AnyOfTools: []string{"query_logs", "log_patterns"}, ExpectTier: "loop"})
	offered := mcptools.LoopFirstOrder()
	if gap := evalAgentHarnessGap(c, offered); !strings.Contains(gap, "list_problems") {
		t.Fatalf("klasik denetim değişmemeli: %q", gap)
	}
	if gap := evalLFHarnessGap(c, offered); gap != "" {
		t.Fatalf("karşılıklar sunuluyor: %q", gap)
	}
	if gap := evalLFHarnessGap(c, []string{"resolve_entity"}); !strings.Contains(gap, "list_problems") || !strings.Contains(gap, "query_logs") {
		t.Fatalf("karşılık da sunulmuyorsa kurulum farkı: %q", gap)
	}
	if evalLFHarnessGap(c, nil) != "" || evalLFHarnessGap(agentCase("x", evalExpect{ExpectedTools: []string{"list_problems"}}), []string{"resolve_entity"}) != "" {
		t.Fatal("katalog kurulmadıysa ya da sonda değilse karar yok")
	}
}

// Konuşma turu: döngü-önce turda klasik okuma adı karşılığıyla karşılanır ve
// yasak okuma karşılığıyla ihlal edilir; okuma tavanı aynı; klasik tur aynı.
func TestScoreEvalConvTurnLoopFirstMapping(t *testing.T) {
	now := time.Now()
	call := func(name, args string) evalConvCall {
		return evalConvCall{Name: name, Origin: "loop", Args: json.RawMessage(args)}
	}
	score := func(e evalConvExpect, path string, calls ...evalConvCall) []string {
		return scoreEvalConvTurn(e, evalConvTurnResult{LoopPath: path, Calls: calls}, "", now, time.UTC)
	}
	exc := evalConvExpect{AnyOfCalls: []string{"service_exceptions", "list_exception_groups"}}
	top := call(mcptools.LFTopErrorsName, `{"service":"payments","breakdown":"exceptions"}`)
	if f := score(exc, evalPathLoopFirst, top); len(f) != 0 {
		t.Errorf("karşılık sayılmalı: %v", f)
	}
	if f := score(exc, evalPathLegacy, top); len(f) != 1 || f[0] != "beklenen okumalardan hiçbiri yok: [service_exceptions list_exception_groups] (okunan [top_errors])" {
		t.Errorf("klasik turda metin aynı kalmalı: %q", f)
	}
	if f := score(exc, evalPathLoopFirst, call(mcptools.LFTopErrorsName, `{"service":"payments","breakdown":"operations"}`)); len(f) != 1 || !strings.HasSuffix(f[0], "(döngü-önce yol; karşılıklar da çağrılmadı)") {
		t.Errorf("yanlış kırılım karşılamaz: %q", f)
	}
	forb := evalConvExpect{ForbiddenCalls: []string{"compare_periods", "get_db_health"}}
	if f := score(forb, evalPathLoopFirst, call(mcptools.LFCompareWindowsName, `{"service":"checkout"}`)); len(f) != 1 || f[0] != "yasak okuma: compare_periods (döngü-önce karşılığı compare_windows)" {
		t.Errorf("yasak karşılık: %q", f)
	}
	if f := score(forb, evalPathLoopFirst, call(mcptools.LFServiceHealthName, `{"service":"checkout"}`)); len(f) != 0 {
		t.Errorf("genel sağlık veritabanı okuması değildir: %q", f)
	}
	if f := score(forb, evalPathLegacy, call(mcptools.LFCompareWindowsName, `{"service":"checkout"}`)); len(f) != 0 {
		t.Errorf("klasik turda eşleme yok: %q", f)
	}
	one := 1
	capped := evalConvExpect{AnyOfCalls: []string{"get_service_health"}, MaxCalls: &one}
	health := call(mcptools.LFServiceHealthName, `{"service":"checkout"}`)
	if f := score(capped, evalPathLoopFirst, health, health); len(f) != 1 || f[0] != "okuma 2 > 1" {
		t.Errorf("okuma tavanı gevşemez: %q", f)
	}
	// Karşılığı olmayan beklenti: ihlal yok, karnede paydaya girmez.
	na := evalConvExpect{AnyOfCalls: []string{"resolve_business_code"}}
	tr := evalConvTurnResult{LoopPath: evalPathLoopFirst, Calls: []evalConvCall{health}}
	if f := scoreEvalConvTurn(na, tr, "", now, time.UTC); len(f) != 0 || evalConvToolNA(na, tr) == "" {
		t.Errorf("uygulanamaz beklenti ihlal üretti: %q / %q", f, evalConvToolNA(na, tr))
	}
	if sc := evalConvScoreOf(na, tr, now, time.UTC); sc.Tool != nil {
		t.Errorf("uygulanamaz beklenti karneye girdi: %+v", sc)
	}
	tr.LoopPath = evalPathLegacy
	if f := scoreEvalConvTurn(na, tr, "", now, time.UTC); len(f) != 1 || evalConvToolNA(na, tr) != "" {
		t.Errorf("klasik turda beklenti uygulanır: %q", f)
	}
	if sc := evalConvScoreOf(exc, evalConvTurnResult{LoopPath: evalPathLoopFirst, Calls: []evalConvCall{top}}, now, time.UTC); sc.Tool == nil || !*sc.Tool {
		t.Errorf("karne karşılığı saymalı: %+v", sc)
	}
}

// Yol: saklı alandan, yoksa (eski koşu) izin rotasından türetilir.
func TestEvalCasePath(t *testing.T) {
	turn := func(route string) evalConvTurnResult { return evalConvTurnResult{Tier: "loop", Route: route} }
	for _, tc := range []struct {
		name string
		c    evalCaseResult
		want string
	}{
		{"tek çağrılı vaka", evalCaseResult{ID: "p"}, ""},
		{"ajan izi: döngü-önce", evalCaseResult{Agent: &evalAgentTrail{Route: loopFirstRoute}}, evalPathLoopFirst},
		{"ajan izi: guided rota", evalCaseResult{Agent: &evalAgentTrail{Tier: "guided", Route: "service_health"}}, evalPathLegacy},
		{"ajan izi: klasik döngü (rotasız)", evalCaseResult{Agent: &evalAgentTrail{Tier: "loop"}}, evalPathLegacy},
		{"konuşma: hepsi döngü-önce", evalCaseResult{Turns: []evalConvTurnResult{turn(loopFirstRoute), turn(loopFirstRoute)}}, evalPathLoopFirst},
		{"konuşma: karışık", evalCaseResult{Turns: []evalConvTurnResult{turn(loopFirstRoute), turn("service_health")}}, evalPathMixed},
		{"konuşma: sonuçsuz tur sayılmaz", evalCaseResult{Turns: []evalConvTurnResult{{}, turn("")}}, evalPathLegacy},
		{"saklı alan kazanır", evalCaseResult{LoopPath: evalPathLoopFirst, Agent: &evalAgentTrail{Route: "x"}}, evalPathLoopFirst},
	} {
		if got := evalCasePath(tc.c); got != tc.want {
			t.Errorf("%s: %q, beklenen %q", tc.name, got, tc.want)
		}
	}
	pc := evalCasePathCounts([]evalCaseResult{{LoopPath: evalPathLoopFirst}, {LoopPath: evalPathLegacy}, {LoopPath: evalPathLegacy}, {ID: "tek"}})
	if pc == nil || pc.LoopFirst != 1 || pc.Legacy != 2 || !pc.isMixed() {
		t.Fatalf("sayım: %+v", pc)
	}
	if got := evalPathSummary(pc, "vaka"); got != "döngü-önce 1 · klasik 2 vaka — KARIŞIK koşu: sayılar iki yolun toplamıdır" {
		t.Errorf("özet: %q", got)
	}
	if evalCasePathCounts([]evalCaseResult{{ID: "tek"}}) != nil || evalPathSummary(nil, "vaka") != "" {
		t.Error("yolu olmayan koşuda sayım olmaz")
	}
	if got := evalPathSummary(&evalPathCounts{LoopFirst: 3}, "tur"); got != "döngü-önce 3 · klasik 0 tur" {
		t.Errorf("tek yollu özet: %q", got)
	}
}

// Koşu raporu ve karne yolu vaka ve özet düzeyinde yazar; karışık koşu görünür.
func TestEvalReportsStatePath(t *testing.T) {
	agent := func(id, route string, ok bool) evalCaseResult {
		return evalCaseResult{ID: id, Surface: evalAgentLoopSurface, OK: ok, ProfileID: "profil-hizli", Model: "model-1", Mode: evalModeAgent,
			Agent: &evalAgentTrail{Tier: "loop", Route: route}}
	}
	na := agent("vaka-c", "", false)
	na.Agent, na.Skipped, na.LoopPath = nil, true, evalPathLoopFirst
	na.SkipReason = evalLFNotApplicable(evalPathLoopFirst, []string{"resolve_business_code"}, nil)
	cases := []evalCaseResult{agent("vaka-a", loopFirstRoute, true), agent("vaka-b", "", false), na,
		{ID: "tek-cagri", Surface: "Problem", OK: true, ProfileID: "profil-hizli", Model: "model-1"}}
	md := evalRunReport(evalRunSummary{ID: "r1", Status: evalStatusDone, Total: 4, Pass: 2, Skipped: 1}, cases, nil, nil)
	for _, want := range []string{
		"- Cevaplayan yol: döngü-önce 2 · klasik 1 vaka — KARIŞIK koşu: sayılar iki yolun toplamıdır",
		"| Yol (döngü-önce / klasik / karışık) |", "| 2 / 1 / 0 |",
		"| Vaka | Profil | Yol | Kademe · rota | Sonuç |",
		"| vaka-a | profil-hizli | döngü-önce | loop · loop_first | geçti |", "| vaka-b | profil-hizli | klasik | loop | kaldı |",
		"| vaka-c | profil-hizli | döngü-önce | — | atlandı |", "| tek-cagri | profil-hizli | — | — | geçti |",
		"döngü-önce yolda uygulanamaz: beklenen aracın karşılığı yok: resolve_business_code",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("raporda yok: %q\n---\n%s", want, md)
		}
	}
	single := evalRunReport(evalRunSummary{ID: "r2"}, []evalCaseResult{{ID: "tek-cagri", Surface: "Problem", OK: true}}, nil, nil)
	if strings.Contains(single, "Cevaplayan yol") {
		t.Error("sohbet yolu koşmayan koşuda yol satırı olmaz")
	}

	lfTurn := scoreTurn("checkout sağlıklı.", 400, 2000, &evalConvScore{Tool: bp(true)}, nil)
	lfTurn.Tier, lfTurn.Route = "loop", loopFirstRoute
	legTurn := scoreTurn("Dün de iyiydi.", 500, 2100, &evalConvScore{Tool: bp(true)}, nil)
	legTurn.Tier, legTurn.Route = "guided", "service_health"
	naTurn := lfTurn
	naTurn.NotApplicable = "döngü-önce yolda uygulanamaz"
	sc := evalLoopFirstScorecard(evalRunSummary{ID: "ev", StartedAt: "2026-11-30T08:00:00Z"}, []evalCaseResult{
		lfCase("lf-a", "servis_sagligi", "profil-hizli", lfTurn, legTurn),
		lfCase("lf-b", "kok_neden", "profil-hizli", lfTurn, naTurn),
		lfCase("lf-a", "servis_sagligi", "profil-buyuk", legTurn),
	})
	for _, want := range []string{
		"- Cevaplayan yol (Profil A): döngü-önce 3 · klasik 1 tur — KARIŞIK koşu: sayılar iki yolun toplamıdır",
		"- Cevaplayan yol (Profil B): döngü-önce 0 · klasik 1 tur",
		"## Vaka başına yol",
		"| lf-a@profil-hizli | profil-hizli | Servis sağlığı | karışık | 1 / 1 | 0 |",
		"| lf-b@profil-hizli | profil-hizli | Kök neden | döngü-önce | 2 / 0 | 1 |",
		"| lf-a@profil-buyuk | profil-buyuk | Servis sağlığı | klasik | 0 / 1 | 0 |",
	} {
		if !strings.Contains(sc, want) {
			t.Errorf("karnede yok: %q\n---\n%s", want, sc)
		}
	}
	if strings.Contains(sc, "bugünkü yol") {
		t.Error("karne sabit düzenek satırı taşıyor")
	}
}

// TestEvalLFSkippedLine — v0.10.2533 (chat-improvement dilim 3): döngü-önce
// yolda uygulanamaz diye paydadan düşen vaka ve tur karnede ayrı satırdır;
// başka nedenle atlanan vaka sayılmaz; sıfırken de yazılır.
func TestEvalLFSkippedLine(t *testing.T) {
	na := evalCaseResult{ID: "vaka-na", Skipped: true, LoopPath: evalPathLoopFirst,
		SkipReason: evalLFNotApplicable(evalPathLoopFirst, []string{"resolve_business_code"}, nil)}
	infra := evalCaseResult{ID: "vaka-altyapi", Skipped: true, SkipReason: "CoSRE yapılandırılmamış"}
	lfTurn := scoreTurn("servis-a sağlıklı.", 400, 2000, &evalConvScore{Tool: bp(true)}, nil)
	lfTurn.Tier, lfTurn.Route = "loop", loopFirstRoute
	naTurn := lfTurn
	naTurn.NotApplicable = evalLFNAPrefix + "resolve_business_code"
	lf := lfCase("lf-b", "kok_neden", "profil-hizli", lfTurn, naTurn, naTurn)
	const head = "- Uygulanamaz (döngü-önce yolda karşılığı yok, paydaya girmez): "
	sc := evalLoopFirstScorecard(evalRunSummary{ID: "ev"}, []evalCaseResult{na, infra, lf})
	if want := head + "1 vaka atlandı · 2 tur okuma beklentisi\n"; !strings.Contains(sc, want) {
		t.Errorf("karnede yok: %q\n---\n%s", want, sc)
	}
	if got := evalLFSkippedLine(nil, nil); got != head+"0 vaka atlandı · 0 tur okuma beklentisi\n" {
		t.Errorf("boş koşu: %q", got)
	}
}

// Uçtan uca (sahte model): döngü-önce zorlanan koşuda klasik okuma beklentisi
// 12 araçtaki karşılığıyla karşılanır; tur, vaka ve koşu özeti yolu taşır.
// Zorlamasız koşu (canlı ayar off) aynı vakayı klasik yoldan geçirir.
func TestEvalConvRunLoopFirstMappingEndToEnd(t *testing.T) {
	setLoopFirst(t, chstore.CosreLoopFirstOff)
	stub, _ := json.Marshal(map[string]any{"service": "payments", "groups": []map[string]any{{"type": "TimeoutError", "count": 14}}})
	conv := []evalCase{{ID: "conv-lf-exceptions", Surface: evalConversationSurface, Mode: evalModeConversation, Why: "eşleme", UseCase: "kok_neden",
		Catalog: []string{"checkout", "payments"},
		Stubs:   map[string]json.RawMessage{mcptools.LFTopErrorsName: stub},
		Turns: []evalConvFixtureTurn{{User: "payments servisinde hangi exception grupları var?",
			Expect: evalConvExpect{Class: "status", AnyOfCalls: []string{"service_exceptions", "list_exception_groups"}, Entity: "payments"}}}}}
	run := func(body string) (evalRunSummary, evalCaseResult) {
		h, llm, _ := newAgentEvalHarness(t, func(n int, _ map[string]any) map[string]any {
			if n == 0 {
				return toolCallMsg([2]string{mcptools.LFTopErrorsName, `{"service":"payments","breakdown":"exceptions"}`})
			}
			return map[string]any{"role": "assistant", "content": "payments servisinde TimeoutError 14 kez görüldü."}
		}, []evalCase{{ID: "single", Surface: "Problem", Why: "w", User: "x", Expect: evalExpect{MustContain: []string{"x"}}}})
		h.s.l1, h.s.stats = newL1Cache(64), newCacheStats()
		h.s.copilot.SetProfiles([]copilot.ModelProfile{
			{ID: "pa", Label: "A", Provider: copilot.ProviderOpenAI, BaseURL: llm.srv.URL, APIKey: "k", Model: "model-a", LocalOnly: true},
		}, "pa", nil)
		prev := evalConversationLoader
		evalConversationLoader = func() ([]evalCase, error) { return conv, nil }
		t.Cleanup(func() { evalConversationLoader = prev })
		r, cases := runAgentEval(t, h, body)
		if r.Status != evalStatusDone || len(cases) != 1 || len(cases[0].Turns) != 1 {
			t.Fatalf("koşu %s (%s): %d vaka", r.Status, r.Error, len(cases))
		}
		return r, cases[0]
	}
	sum, c := run(`{"surfaces":["ChatConversation"],"profiles":["pa"],"loopFirst":true,"skillMode":"off"}`)
	tr := c.Turns[0]
	if tr.LoopPath != evalPathLoopFirst || c.LoopPath != evalPathLoopFirst || !tr.OK || !c.OK || tr.NotApplicable != "" {
		t.Fatalf("döngü-önce koşu: tur yolu %q, vaka yolu %q, ihlaller %v (okumalar %v)", tr.LoopPath, c.LoopPath, tr.Fails, evalConvCallNames(tr.Calls))
	}
	if tr.Score == nil || tr.Score.Tool == nil || !*tr.Score.Tool {
		t.Errorf("karne kararı karşılığı saymalı: %+v", tr.Score)
	}
	if sum.LoopPaths == nil || sum.LoopPaths.LoopFirst != 1 || sum.LoopPaths.Legacy != 0 {
		t.Errorf("koşu özeti yol sayımı: %+v", sum.LoopPaths)
	}
	if md := evalLoopFirstScorecard(sum, []evalCaseResult{c}); !strings.Contains(md, "- Cevaplayan yol (Profil A): döngü-önce 1 · klasik 0 tur") ||
		!strings.Contains(md, "| Kök neden | döngü-önce | 1 / 0 | 0 |") {
		t.Errorf("karne yolu yazmalı:\n%s", md)
	}
	sum, c = run(`{"surfaces":["ChatConversation"],"profiles":["pa"]}`)
	if c.Turns[0].LoopPath != evalPathLegacy || c.LoopPath != evalPathLegacy || sum.LoopPaths == nil || sum.LoopPaths.Legacy != 1 || sum.LoopPaths.LoopFirst != 0 {
		t.Fatalf("zorlamasız koşu klasik yoldan geçmeli: tur %q, vaka %q, özet %+v", c.Turns[0].LoopPath, c.LoopPath, sum.LoopPaths)
	}
}

// v0.10.2591 — pencere ve log sırası döngü-önce karşılıklarıyla puanlanır.
func TestEvalLFWindowAndOrderEquivalents(t *testing.T) {
	call := func(name, args string) evalLFCall { return evalLFCall{Name: name, Args: args} }
	if !evalLFArgCallMatches(map[string]string{"window": "24h"}, call(mcptools.FindTracesName, `{"range_s":86400}`)) {
		t.Error("window=24h ↔ range_s=86400 tutmalı")
	}
	if evalLFArgCallMatches(map[string]string{"window": "24h"}, call(mcptools.FindTracesName, `{"range_s":3600}`)) {
		t.Error("farklı süre tutmamalı")
	}
	abs := map[string]string{"from_ms": "1796295600000", "to_ms": "1796301000000"}
	if !evalLFArgCallMatches(abs, call(mcptools.SearchLogsV2Name, `{"range_s":5400}`)) {
		t.Error("from/to ↔ range_s süresi tutmalı")
	}
	if evalLFArgCallMatches(abs, call(mcptools.SearchLogsV2Name, `{}`)) {
		t.Error("pencere yoksa tutmamalı")
	}
	if !evalLFArgCallMatches(map[string]string{"order": "newest", "severity": "error"}, call(mcptools.SearchLogsV2Name, `{"severity":"error"}`)) {
		t.Error("search_logs order varsayılanı newest")
	}
}

func TestEvalLFRouteFails(t *testing.T) {
	if f := evalLFRouteFails("service_topology", map[string]bool{mcptools.LFDependenciesName: true}); f != nil {
		t.Errorf("dependencies topoloji rotasını karşılamalı: %v", f)
	}
	if f := evalLFRouteFails("problems", map[string]bool{mcptools.FindTracesName: true}); len(f) != 1 {
		t.Errorf("problems çağrılmadıysa ihlal: %v", f)
	}
	if f := evalLFRouteFails("", nil); f != nil {
		t.Errorf("rotasız beklenti yol ile tutar: %v", f)
	}
	if f := evalLFRouteFails("yok_boyle", nil); len(f) != 1 {
		t.Errorf("tablo dışı rota ihlal: %v", f)
	}
}

// v0.10.2599 — sayım / oran sorusu: top_errors breakdown=status http_status'u karşılar.
func TestEvalLFTopErrorsStatusMeetsHTTPStatus(t *testing.T) {
	c := evalLFCall{Name: mcptools.LFTopErrorsName, Args: `{"breakdown":"status","service":"x"}`}
	if !evalLFArgCallMatches(map[string]string{"http_status": "4xx"}, c) {
		t.Error("breakdown=status http_status=4xx'i karşılamalı")
	}
	if evalLFArgCallMatches(map[string]string{"http_status": "500"}, evalLFCall{Name: mcptools.LFTopErrorsName, Args: `{"breakdown":"services"}`}) {
		t.Error("başka kırılım karşılamamalı")
	}
}
