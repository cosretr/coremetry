package api

// chat_skill_mode_test.go — v0.10.2501 (docs/cosre/loop-first-spec.md Bölüm 1):
// döngü-önce turun skill kipi. Pinler: tur başına tavan (16 araç, 16.384 B),
// her salt-okur sohbet aracının bir pencerede görünmesi, durumla seçim,
// load_skill tablosu, ıska kuralı, kayıt anahtarları ve "off = bayt aynı".

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	agentctx "github.com/cilcenk/coremetry/internal/ai/agent/context"
	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/cosrelearn"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func setSkillMode(t *testing.T, mode string) {
	t.Helper()
	prev := chstore.CurrentCosreConversation()
	c := prev
	c.SkillMode = mode
	chstore.SetCosreConversation(c)
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
}

// skillTestChat — bugünkü v2 sohbet listesi (durum açık: bağlam araçları yok).
func skillTestChat(t *testing.T, s *Server) []mcp.Tool {
	t.Helper()
	d := s.mcpDeps()
	return dropChatContextTools(mcptools.V2MergeTools(toolsForRole(mcptools.ChatToolListFor(d, "full"), "viewer"), toolsForRole(mcptools.V2OnlyTools(d), "viewer")))
}

// skillTestUniverse — kip etkin turun evreni, modele giden hâliyle (v2 alt
// kümesi uygulanmış) ve read_stored_result yardımcısıyla.
func skillTestUniverse(t *testing.T, guided bool) []copilot.ToolSpec {
	t.Helper()
	s, _ := newLoopTestServer(t, noLLM(t), "u-sk")
	chat := skillTestChat(t, s)
	tools := (&skillTurn{}).catalog(s.loopFirstCatalog(chat, "viewer"), chat)
	tools = append(tools, mcptools.ReadStoredResultTool(nil))
	return v2SubsetPlan(stepInput{Specs: loopFirstSpecs(tools, guided), V2: &v2LoopPlan{}}, stepPlan{}).Specs
}

func newSkillTurn(mode string, active ...string) *skillTurn {
	st := &skillTurn{Mode: mode, Active: active, cursor: map[string]int{}, sizes: map[string]int{}}
	if len(active) > 0 {
		st.Focus = active[0]
	}
	return st
}

func skillCheckCeiling(t *testing.T, label string, offer []copilot.ToolSpec) mcptools.CatalogSize {
	t.Helper()
	size := specCatalogSize(offer)
	if size.Tools > mcptools.SkillMaxTools || size.Bytes() > mcptools.SkillMaxBytes {
		t.Errorf("%s: %d araç, %d B > tavan %d araç, %d B: %v", label, size.Tools, size.Bytes(), mcptools.SkillMaxTools, mcptools.SkillMaxBytes, lfSpecNames(offer))
	}
	for _, core := range append(mcptools.LoopFirstNames(), mcptools.LoadSkillToolName, mcptools.ReadStoredResultToolName) {
		if !containsString(lfSpecNames(offer), core) {
			t.Errorf("%s: %s her turda sunulmalı", label, core)
		}
	}
	return size
}

// Katalog tavanı (skill kipi): tur başına en çok 24 araç ve 24.576 B, iki
// açıklama görünümünde (2026-12-13: 16 / 16.384'ten çıktı; 12 döngü-önce
// aracı her turda sunulur — skillCheckCeiling bunu her kümede denetler). Sunucunun seçebileceği HER küme (1..5 skill ve
// varsayılan) ve modelin açabileceği HER pencere tavanın içindedir; bir
// skill'in pencereleri uzman araçlarının tamamını gösterir (erişilebilirlik).
func TestSkillCatalogCeiling(t *testing.T) {
	if mcptools.SkillMaxTools != 24 || mcptools.SkillMaxBytes != 24576 {
		t.Fatalf("skill kipi tavanı 24 araç / 24.576 B olmalı: %d / %d", mcptools.SkillMaxTools, mcptools.SkillMaxBytes)
	}
	if mcptools.LoopFirstMaxTools != 12 || mcptools.LoopFirstMaxBytes != 13312 { // v0.10.2583 — 12288 → 13312
		t.Fatalf("skill'siz tavan 12 araç / 13.312 B kalmalı: %d / %d", mcptools.LoopFirstMaxTools, mcptools.LoopFirstMaxBytes)
	}
	names := mcptools.SkillNames()
	for _, guided := range []bool{false, true} {
		universe := skillTestUniverse(t, guided)
		by := map[string]copilot.ToolSpec{}
		for _, sp := range universe {
			by[sp.Name] = sp
		}
		us := specCatalogSize(universe)
		t.Logf("toolDescriptions v2=%v EVREN %d araç, %d B", guided, us.Tools, us.Bytes())
		// Varsayılan küme: uzman araç yok.
		def := planSkillTurn(skillPlanIn{Mode: chstore.CosreSkillModeServer})
		ds := skillCheckCeiling(t, "varsayılan", def.offer(universe, nil))
		t.Logf("toolDescriptions v2=%v varsayılan küme %d araç, %d B", guided, ds.Tools, ds.Bytes())
		// Sunucu seçimi: 1..5 skill'lik her sıralı olmayan küme (odak = ilki).
		var walk func(start int, cur []string)
		walk = func(start int, cur []string) {
			if len(cur) > 0 {
				skillCheckCeiling(t, "server "+strings.Join(cur, "+"), newSkillTurn(chstore.CosreSkillModeServer, cur...).offer(universe, nil))
			}
			if len(cur) == mcptools.SkillMaxActive {
				return
			}
			for i := start; i < len(names); i++ {
				walk(i+1, append(append([]string{}, cur...), names[i]))
			}
		}
		walk(0, nil)
		// Modelin açtığı skill: pencereler sırayla; birleşimi uzman araçların tamamı.
		for _, n := range names {
			st := newSkillTurn(chstore.CosreSkillModeModel)
			st.specs = universe
			seen := map[string]bool{}
			windows := 0
			for {
				content, isErr, ok := st.serveLoad(copilot.ToolCall{Name: mcptools.LoadSkillToolName, Input: json.RawMessage(`{"skill":"` + n + `"}`)}, false)
				if !ok || isErr {
					t.Fatalf("%s: load_skill %q", n, content)
				}
				if len(content) > mcptools.LoadSkillResultMaxBytes {
					t.Errorf("%s: load_skill sonucu %d B > %d B", n, len(content), mcptools.LoadSkillResultMaxBytes)
				}
				if strings.Contains(content, `"already":true`) || (windows > 0 && st.cursor[n] == 0) {
					break
				}
				offer := st.offer(universe, nil)
				size := skillCheckCeiling(t, "model "+n, offer)
				if windows == 0 {
					t.Logf("toolDescriptions v2=%v %-9s ilk pencere %2d araç, %5d B", guided, n, size.Tools, size.Bytes())
				}
				for _, sp := range offer {
					seen[sp.Name] = true
				}
				if windows++; windows > 8 {
					t.Fatalf("%s: pencere sayısı bitmiyor", n)
				}
			}
			sk, _ := mcptools.SkillByName(n)
			for _, tool := range append(append([]string{}, sk.ChatTools...), skillExtrasIn(n, by)...) {
				if !seen[tool] {
					t.Errorf("%s: %s hiçbir pencerede görünmedi (%d pencere)", n, tool, windows)
				}
			}
			t.Logf("toolDescriptions v2=%v %-9s %d pencere, %d uzman araç", guided, n, windows, len(skillExtrasIn(n, by)))
		}
	}
}

// Erişilebilirlik: bugünkü v2 sohbet listesindeki her salt-okur araç çekirdekte
// ya da bir skill'dedir. Dışarıda kalanlar yalnız v2'de gizli serbest-sorgu
// araçlarıdır; yan etkili hiçbir araç evrene girmez.
func TestSkillReachesEveryReadOnlyChatTool(t *testing.T) {
	s, _ := newLoopTestServer(t, noLLM(t), "u-sk")
	chat := skillTestChat(t, s)
	universe := map[string]bool{}
	for _, tl := range (&skillTurn{}).catalog(s.loopFirstCatalog(chat, "viewer"), chat) {
		universe[tl.Name] = true
		if tl.Approval || tl.MinRole != "" || mcptools.ConversationStateTools[tl.Name] || isSensitiveChatTool(tl.Name) {
			t.Errorf("%s: yan etkili / kapılı araç evrene girmemeli", tl.Name)
		}
	}
	var hidden []string
	for _, tl := range chat {
		switch {
		case universe[tl.Name]:
		case mcptools.V2Hidden(tl.Name):
			hidden = append(hidden, tl.Name)
		default:
			t.Errorf("%s: salt-okur sohbet aracı hiçbir skill'den erişilemiyor", tl.Name)
		}
	}
	t.Logf("sohbet listesi %d araç; evren %d araç (12 döngü-önce + load_skill + %d uzman); v2'de gizli, erişilmeyen: %v",
		len(chat), len(universe), len(mcptools.SkillExtras(chat)), hidden)
	if got := len(mcptools.SkillExtras(chat)); got < 60 {
		t.Errorf("uzman araç sayısı beklenenden az: %d", got)
	}
}

// Talimat belgesinde anılan uzman araç ilk pencerede görünür (model adını
// okuduğu aracı listede bulur).
func TestSkillDocToolsAreInFirstWindow(t *testing.T) {
	universe := skillTestUniverse(t, true)
	for _, n := range mcptools.SkillNames() {
		st := newSkillTurn(chstore.CosreSkillModeServer, n)
		offered := lfSpecNames(st.offer(universe, nil))
		sk, _ := mcptools.SkillByName(n)
		doc := mcptools.SkillDoc(n)
		for _, tool := range append(append([]string{}, sk.ChatTools...), sk.Extra...) {
			if strings.Contains(doc, tool) && !containsString(offered, tool) {
				t.Errorf("%s: belge %s aracını anıyor ama ilk pencerede yok: %v", n, tool, offered)
			}
		}
	}
}

// Servis değişiminde yalnız belge skill'i (knowledge) devralınır, önceki
// kümede varsa; telemetri skill'leri devralınmaz. Aynı serviste küme aynen
// devralınır; bayat durum ve devam olmayan tur hiçbir şey devralmaz.
func TestSkillInheritedServiceSwitch(t *testing.T) {
	sw := func(skills ...string) stateResolveOut {
		return stateResolveOut{Follow: true, ServiceSet: true, PrevService: "stock-svc",
			Next: ChatContext{Service: "order-svc", Skills: skills}}
	}
	same := func(skills ...string) stateResolveOut {
		return stateResolveOut{Follow: true, PrevService: "stock-svc",
			Next: ChatContext{Service: "stock-svc", Skills: skills}}
	}
	for _, tc := range []struct {
		name string
		in   stateResolveOut
		want []string
	}{
		{"değişim: knowledge kalır", sw(mcptools.SkillKnowledge), []string{mcptools.SkillKnowledge}},
		{"değişim: knowledge + logs → yalnız knowledge", sw(mcptools.SkillLogs, mcptools.SkillKnowledge), []string{mcptools.SkillKnowledge}},
		{"değişim: health düşer", sw(mcptools.SkillHealth), nil},
		{"değişim: traces düşer", sw(mcptools.SkillTraces), nil},
		{"değişim: logs düşer", sw(mcptools.SkillLogs), nil},
		{"değişim: health + traces düşer", sw(mcptools.SkillHealth, mcptools.SkillTraces), nil},
		{"aynı servis: küme aynen", same(mcptools.SkillLogs, mcptools.SkillKnowledge), []string{mcptools.SkillLogs, mcptools.SkillKnowledge}},
		{"değişim + bayat: hiçbiri", func() stateResolveOut { s := sw(mcptools.SkillKnowledge); s.Stale = true; return s }(), nil},
		{"değişim + devam değil: hiçbiri", func() stateResolveOut { s := sw(mcptools.SkillKnowledge); s.Follow = false; return s }(), nil},
	} {
		if got := skillInherited(tc.in); !reflect.DeepEqual(got, tc.want) && len(got)+len(tc.want) > 0 {
			t.Errorf("%s: %v, beklenen %v", tc.name, got, tc.want)
		}
	}
	// Sorunun kendi sinyali yine önce gelir; devralınan knowledge yanına eklenir.
	st := planSkillTurn(skillPlanIn{Mode: "server", Select: skillSelectIn{Question: "order-svc loglarında hata var mı"},
		State: sw(mcptools.SkillKnowledge, mcptools.SkillHealth)})
	if st == nil || len(st.Active) == 0 || st.Active[0] != mcptools.SkillLogs || !containsStr(st.Active, mcptools.SkillKnowledge) || containsStr(st.Inherited, mcptools.SkillHealth) {
		t.Errorf("sinyal + değişim: %+v", st)
	}
}

// Seçim: sorunun sinyali, devralma ("peki dün?", "hatalı olanlar?"), kabul
// edilen öneri, servis değişimi, bayat durum ve sinyalsiz varsayılan.
func TestSelectSkillsWithState(t *testing.T) {
	prev := stateResolveOut{Follow: true, PrevService: "checkout", Next: ChatContext{Service: "checkout", Skills: []string{mcptools.SkillLogs}}}
	for _, tc := range []struct {
		name   string
		in     skillPlanIn
		active []string
		focus  string
		sel    string
		own    []string
	}{
		{"sinyal", skillPlanIn{Mode: "server", Select: skillSelectIn{Question: "checkout loglarında hata var mı"}},
			[]string{mcptools.SkillLogs, mcptools.SkillHealth}, mcptools.SkillLogs, "signal", []string{mcptools.SkillLogs, mcptools.SkillHealth}},
		{"takip: peki dün", skillPlanIn{Mode: "server", Select: skillSelectIn{Question: "peki dün?"}, State: prev},
			[]string{mcptools.SkillChanges, mcptools.SkillLogs}, mcptools.SkillChanges, "signal+state", []string{mcptools.SkillChanges}},
		{"takip: sinyalsiz", skillPlanIn{Mode: "server", Select: skillSelectIn{Question: "devam et"}, State: prev},
			[]string{mcptools.SkillLogs}, mcptools.SkillLogs, "state", nil},
		{"takip: hatalı olanlar", skillPlanIn{Mode: "server", Select: skillSelectIn{Question: "hatalı olanlar?"}, State: prev},
			[]string{mcptools.SkillProblems, mcptools.SkillHealth, mcptools.SkillLogs}, mcptools.SkillProblems, "signal+state", []string{mcptools.SkillProblems, mcptools.SkillHealth}},
		{"kabul edilen öneri", skillPlanIn{Mode: "server", Select: skillSelectIn{Question: "evet"},
			State: stateResolveOut{Follow: true, Offer: &chatOffer{Kind: "deploys"}, Next: ChatContext{Skills: []string{mcptools.SkillHealth}}}},
			[]string{mcptools.SkillChanges, mcptools.SkillHealth}, mcptools.SkillChanges, "state+offer", []string{mcptools.SkillChanges}},
		{"servis değişimi", skillPlanIn{Mode: "server", Select: skillSelectIn{Question: "devam et"},
			State: stateResolveOut{Follow: true, ServiceSet: true, PrevService: "checkout", Next: ChatContext{Service: "payments", Skills: []string{mcptools.SkillLogs}}}},
			mcptools.SkillDefault, "", "default", nil},
		{"bayat durum", skillPlanIn{Mode: "server", Select: skillSelectIn{Question: "devam et"},
			State: stateResolveOut{Follow: true, Stale: true, Next: ChatContext{Skills: []string{mcptools.SkillLogs}}}},
			mcptools.SkillDefault, "", "default", nil},
		{"sinyalsiz varsayılan", skillPlanIn{Mode: "server", Select: skillSelectIn{Question: "selam"}},
			mcptools.SkillDefault, "", "default", nil},
		{"sayfa", skillPlanIn{Mode: "server", Select: skillSelectIn{Question: "buna bak", Page: &agentctx.PageContext{Page: "logs"}}},
			[]string{mcptools.SkillLogs}, mcptools.SkillLogs, "signal", []string{mcptools.SkillLogs}},
		{"model: yalnız devralınan", skillPlanIn{Mode: "model", Select: skillSelectIn{Question: "checkout loglarında hata var mı"}, State: prev},
			[]string{mcptools.SkillLogs}, mcptools.SkillLogs, "state", nil},
		{"model: boş başlar", skillPlanIn{Mode: "model", Select: skillSelectIn{Question: "checkout loglarında hata var mı"}}, nil, "", "", nil},
	} {
		st := planSkillTurn(tc.in)
		if st == nil {
			t.Fatalf("%s: plan nil", tc.name)
		}
		if !reflect.DeepEqual(st.Active, tc.active) && (len(st.Active)+len(tc.active) > 0) {
			t.Errorf("%s: etkin küme %v, beklenen %v", tc.name, st.Active, tc.active)
		}
		if st.Focus != tc.focus || strings.Join(st.Sel, "+") != tc.sel {
			t.Errorf("%s: odak %q sel %q; beklenen %q %q", tc.name, st.Focus, strings.Join(st.Sel, "+"), tc.focus, tc.sel)
		}
		if !reflect.DeepEqual(st.Own, tc.own) && (len(st.Own)+len(tc.own) > 0) {
			t.Errorf("%s: kendi kümesi %v, beklenen %v", tc.name, st.Own, tc.own)
		}
		if len(st.Active) > mcptools.SkillMaxActive || len(st.Docs) > mcptools.SkillDocsMax {
			t.Errorf("%s: küme / belge tavanı aşıldı", tc.name)
		}
		if tc.sel == "default" && (len(st.Docs) != 0 || st.addendum() != "") {
			t.Errorf("%s: varsayılan küme talimat belgesi taşımaz", tc.name)
		}
	}
	for _, mode := range []string{"", chstore.CosreSkillModeOff, "all"} {
		if planSkillTurn(skillPlanIn{Mode: mode, Select: skillSelectIn{Question: "checkout logları"}}) != nil {
			t.Errorf("kip %q: plan nil olmalı", mode)
		}
	}
	// Durum: kendi kümesi yazılır; boşsa devralınan aynen (küme birikmez).
	if got := planSkillTurn(skillPlanIn{Mode: "server", Select: skillSelectIn{Question: "peki dün?"}, State: prev}).stateSkills(); !reflect.DeepEqual(got, []string{mcptools.SkillChanges}) {
		t.Errorf("durum kümesi %v", got)
	}
	if got := planSkillTurn(skillPlanIn{Mode: "server", Select: skillSelectIn{Question: "devam et"}, State: prev}).stateSkills(); !reflect.DeepEqual(got, []string{mcptools.SkillLogs}) {
		t.Errorf("devralınan küme aynen yazılmalı: %v", got)
	}
	if got := (*skillTurn)(nil).stateSkills(); got != nil {
		t.Errorf("nil alıcı: %v", got)
	}
}

// v0.10.2525 — çok turlu zincir (çözücü → plan → durum yazımı): sinyalsiz
// ara tur ("kaç tane?") devralınan kümeyi aynen yazar, bu yüzden üçüncü
// turdaki "peki dün?" ilk turun logs kümesini hâlâ taşır; "hatalı olanlar?"
// kendi sinyaline (problems, health) önceki turun traces kümesini ekler.
// Başka servise geçen takip devralmaz.
func TestSkillInheritedAcrossTurns(t *testing.T) {
	svcs := []string{"basket", "ledger"}
	chain := func(qs ...string) *skillTurn {
		now := chatStateNow()
		var prev ChatContext
		var st *skillTurn
		for i, q := range qs {
			res := resolveChatState(stateResolveIn{Question: q, Prev: prev, HasPrior: i > 0, Now: now, Services: svcs})
			st = planSkillTurn(skillPlanIn{Mode: "server", Select: skillSelectIn{Question: q}, State: res})
			prev = res.Next
			prev.Skills, prev.UpdatedAt = st.stateSkills(), now.UnixNano()
		}
		return st
	}
	for _, tc := range []struct {
		name string
		qs   []string
		want string
		inh  bool
	}{
		{"ara tur sinyalsiz", []string{"basket loglarında son 1 saatte timeout geçen satırları bul", "kaç tane?", "peki dün?"}, mcptools.SkillLogs, true},
		{"hatalı olanlar: arama", []string{"ledger'da tenant.tier = gold olan istekleri göster", "hatalı olanlar?"}, mcptools.SkillTraces, true},
		{"hatalı olanlar: trace listesi", []string{"basket'te son 1 saatteki trace'leri göster", "hatalı olanlar?"}, mcptools.SkillTraces, true},
		{"başka servis", []string{"basket loglarında timeout geçen satırları bul", "ya ledger?"}, mcptools.SkillLogs, false},
	} {
		st := chain(tc.qs...)
		if got := containsStr(st.Inherited, tc.want); got != tc.inh {
			t.Errorf("%s: devralınan %v, %s beklenen=%v", tc.name, st.Inherited, tc.want, tc.inh)
		}
		if tc.inh && !containsStr(st.Active, tc.want) {
			t.Errorf("%s: etkin küme %v, %s içermeli", tc.name, st.Active, tc.want)
		}
	}
}

func skillLoad(st *skillTurn, skill string, last bool) map[string]any {
	content, _, _ := st.serveLoad(copilot.ToolCall{Name: mcptools.LoadSkillToolName, Input: json.RawMessage(`{"skill":"` + skill + `"}`)}, last)
	var m map[string]any
	_ = json.Unmarshal([]byte(content), &m)
	return m
}

// load_skill tablosu: yeni ad, pencere ilerlemesi, bilinmeyen ad, üçüncü yeni
// skill, son araçlı tur; ıska kuralı ve genişleme.
func TestSkillModeLoadAndMiss(t *testing.T) {
	universe := skillTestUniverse(t, true)
	st := planSkillTurn(skillPlanIn{Mode: chstore.CosreSkillModeModel})
	first := st.plan(stepInput{Specs: universe}, stepPlan{})
	got := lfSpecNames(first.Specs)
	for _, n := range got {
		if !mcptools.IsLoopFirstTool(n) && n != mcptools.LoadSkillToolName && n != mcptools.ReadStoredResultToolName {
			t.Fatalf("model kipinin ilk turunda uzman araç olmamalı (%s): %v", n, got)
		}
	}
	if len(got) != len(mcptools.LoopFirstNames())+2 {
		t.Fatalf("model kipinin ilk turu 12 döngü-önce aracı + iki yardımcı olmalı: %v", got)
	}
	if first.SystemAddendum != "" {
		t.Fatalf("yüklü skill yokken talimat eki olmamalı: %q", first.SystemAddendum)
	}
	if _, _, ok := st.serveLoad(copilot.ToolCall{Name: mcptools.LFServiceHealthName}, false); ok {
		t.Fatal("load_skill olmayan çağrı döngünün olağan yoluna gitmeli")
	}
	if m := skillLoad(st, "sql", false); m["error"] != "unknown_skill" || m["retryable"] != true {
		t.Errorf("bilinmeyen ad: %v", m)
	}
	if m := skillLoad(st, mcptools.SkillLogs, true); m["error"] != "round_budget" {
		t.Errorf("son araçlı tur: %v", m)
	}
	m := skillLoad(st, mcptools.SkillTraces, false)
	if m["loaded"] != mcptools.SkillTraces || m["more"] == nil || len(m["tools"].([]any)) < 3 {
		t.Fatalf("yeni skill: %v", m)
	}
	next := st.plan(stepInput{Specs: universe}, stepPlan{})
	names := lfSpecNames(next.Specs)
	for _, want := range []string{mcptools.FindTracesName, mcptools.ExplainTraceName, "trace_stats", mcptools.LoadSkillToolName} {
		if !containsString(names, want) {
			t.Errorf("yüklemeden sonraki turda %s yok: %v", want, names)
		}
	}
	if !strings.Contains(next.SystemAddendum, mcptools.SkillDocHeader(mcptools.SkillTraces)) || !strings.Contains(next.SystemAddendum, mcptools.SkillDoc(mcptools.SkillTraces)) {
		t.Errorf("talimat belgesi yalnız skill yüklüyken isteme girmeli: %q", next.SystemAddendum)
	}
	// Aynı skill yeniden: pencere ilerler, ilk pencerenin çağrılmamış araçları çıkar.
	m2 := skillLoad(st, mcptools.SkillTraces, false)
	after := lfSpecNames(st.plan(stepInput{Specs: universe}, stepPlan{}).Specs)
	if m2["loaded"] != mcptools.SkillTraces || containsString(after, "trace_stats") || reflect.DeepEqual(after, names) {
		t.Errorf("ikinci çağrı sıradaki pencereyi açmalı: %v → %v", m2, after)
	}
	if st.loads != 1 {
		t.Errorf("pencere ilerlemesi yeni yükleme sayılmaz: loads=%d", st.loads)
	}
	// Çağrılmış aracın tanımı pencere ilerlese de kalır.
	called := map[string]bool{"trace_stats": true}
	if !containsString(lfSpecNames(st.offer(universe, called)), "trace_stats") {
		t.Error("çağrılmış araç listeden düşmemeli")
	}
	skillLoad(st, mcptools.SkillLogs, false)
	if m := skillLoad(st, mcptools.SkillMetrics, false); m["error"] != "skill_limit" {
		t.Errorf("üçüncü yeni skill: %v", m)
	}
	if st.loads != 2 || st.loadErr != 3 {
		t.Errorf("sayaçlar: loads=%d loadErr=%d", st.loads, st.loadErr)
	}
	if got := st.stateSkills(); !reflect.DeepEqual(got, []string{mcptools.SkillTraces, mcptools.SkillLogs}) {
		t.Errorf("duruma bu alışverişte yüklenenler yazılır: %v", got)
	}
	// Tek pencerelik skill: ikinci çağrı "already".
	one := planSkillTurn(skillPlanIn{Mode: chstore.CosreSkillModeModel})
	one.plan(stepInput{Specs: universe}, stepPlan{})
	skillLoad(one, mcptools.SkillKnowledge, false)
	one.plan(stepInput{Specs: universe}, stepPlan{})
	if m := skillLoad(one, mcptools.SkillKnowledge, false); m["already"] != true {
		t.Errorf("bütün araçları açık skill: %v", m)
	}

	// Iska: sunulmayan evren aracı çağrılırsa kayda girer ve skill'i eklenir;
	// tavan turu son listeyi aynen taşır.
	sv := planSkillTurn(skillPlanIn{Mode: chstore.CosreSkillModeServer, Select: skillSelectIn{Question: "selam"}})
	sv.xch = &chatExchange{}
	p := sv.plan(stepInput{Specs: universe}, stepPlan{})
	if containsString(lfSpecNames(p.Specs), "get_log_histogram") || !containsString(lfSpecNames(p.Specs), mcptools.SearchLogsV2Name) {
		t.Fatalf("varsayılan küme: temel log aracı açık, uzman log aracı kapalı olmalı: %v", lfSpecNames(p.Specs))
	}
	sv.afterRound(p.Specs, copilot.ChatTurn{ToolCalls: []copilot.ToolCall{{Name: "get_log_histogram"}, {Name: "uydurma_arac"}, {Name: mcptools.LFServiceHealthName}}})
	if !reflect.DeepEqual(sv.misses, []string{"get_log_histogram"}) || sv.widen != 1 || !containsString(sv.Active, mcptools.SkillLogs) || sv.Focus != mcptools.SkillLogs {
		t.Errorf("ıska: misses=%v widen=%d active=%v focus=%q", sv.misses, sv.widen, sv.Active, sv.Focus)
	}
	capTurn := sv.plan(stepInput{Specs: universe, Kind: stepCap}, stepPlan{})
	if !reflect.DeepEqual(lfSpecNames(capTurn.Specs), lfSpecNames(p.Specs)) {
		t.Errorf("tavan turu son listeyi aynen taşımalı")
	}
	widened := lfSpecNames(sv.plan(stepInput{Specs: universe}, stepPlan{}).Specs)
	if !containsString(widened, "get_log_histogram") || !containsString(widened, "log_patterns") {
		t.Errorf("ıskadan sonraki turda skill'in uzman araçları sunulmalı: %v", widened)
	}
	d := cosrelearn.LoopStopDetail(sv.xch.loopShape)
	for _, want := range []string{" skill_mode=server", " skills=health+problems+logs", " sel=default", " widen=1", " misses=get_log_histogram", " peak_tools=", " peak_bytes="} {
		if !strings.Contains(d, want) {
			t.Errorf("künyede %q yok: %q", want, d)
		}
	}
	(*skillTurn)(nil).afterRound(nil, copilot.ChatTurn{}) // nil alıcı no-op
	(*skillTurn)(nil).sync()
}

// loop_stop ayrıntısı: anahtar sırası, gidiş-dönüş; kip kapalıyken künye aynı.
func TestLoopStopDetailSkillMode(t *testing.T) {
	l := cosrelearn.LoopShape{Stop: "stop", Rounds: 3, Calls: 2, LoopFirst: true, FastThinking: "1",
		SkillMode: "server", Skills: "logs+health", SkillSel: "signal+state", Loads: 1, LoadRounds: 1, LoadErr: 2, Widen: 1,
		Misses: "search_logs", PeakTools: 14, PeakBytes: 15021, DocBytes: 648}
	d := cosrelearn.LoopStopDetail(l)
	// v0.10.2532 — sıra: sabit boylu alanlar önce, listeler (skills sel misses) sonda.
	const want = "stop=stop rounds=3 calls=2 tools=0 schema_bytes=0 loop_first=1 fast_thinking=1 skill_mode=server " +
		"loads=1 load_rounds=1 load_err=2 widen=1 peak_tools=14 peak_bytes=15021 doc_bytes=648 skills=logs+health sel=signal+state misses=search_logs"
	if d != want {
		t.Fatalf("künye:\n got %q\nwant %q", d, want)
	}
	if got := cosrelearn.ParseLoopStopDetail(d); got != l {
		t.Fatalf("gidiş-dönüş: %+v", got)
	}
	// Kip kapalı: kip anahtarı ve sayaçları yok; listeler aynı sırada.
	// v0.10.2535 — gölge sayaçları (would_tools would_bytes route) kalktı.
	off := cosrelearn.LoopShape{Stop: "stop", Rounds: 1, Skills: "logs", Misses: "get_trace", LoopFirst: true}
	if got := cosrelearn.LoopStopDetail(off); got != "stop=stop rounds=1 calls=0 tools=0 schema_bytes=0 loop_first=1 skills=logs misses=get_trace" {
		t.Fatalf("kip kapalı künye değişti: %q", got)
	}
	if got := cosrelearn.LoopStopDetail(cosrelearn.LoopShape{Stop: "stop", SkillMode: "off", Loads: 3}); strings.Contains(got, "skill_mode") || strings.Contains(got, "loads") {
		t.Fatalf("geçersiz kip yazılmamalı: %q", got)
	}
}

// ── tel üstünde ─────────────────────────────────────────────────────────

// skV2Exchange — v2 ucunda bir alışveriş; script n'inci model çağrısının
// cevabını verir.
func skV2Exchange(t *testing.T, question string, script func(n int) map[string]any) lfRun {
	t.Helper()
	l := newSplitLLM(t, func(_ string, n int, _ map[string]any) (int, map[string]any) { return 200, script(n) })
	s, _ := splitServer(t, l, nil, false)
	setCosreV2(t, s, true)
	ft := &fakeTools{}
	ft.install(t)
	raw, _ := json.Marshal(map[string]any{"messages": []map[string]any{{"role": "user", "text": question}}})
	r := httptest.NewRequest(http.MethodPost, "/api/cosre/v2/chat", bytes.NewReader(raw))
	r = r.WithContext(auth.ContextWithClaims(context.Background(), &auth.Claims{UserID: "u1", Email: "u1@example.test", Role: auth.RoleViewer}))
	w := serveV2(s, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	return lfRun{bodies: l.bodies(), stream: lfStreamMask.ReplaceAllString(normalizeChatStream(w.Body.String()), "$1X"), tools: ft}
}

// "skillMode = off → bayt aynı": kip kapalıyken döngü-önce turun planı nil'dir
// ve bu sürümün eklediği hiçbir şey isteğe girmez — evren 12 araçlık tablo,
// load_skill yok, istem eki yok, yeni kayıt anahtarı yok, durum alanı yok.
// Taban commit'le aynı listeyi üreten tek yol budur (loopFirstOffer aynen);
// tel üstünde de off iken alan yokken (eski blob) ile açık "off" aynı baytı
// verir, server kipi ise farklı katalog görür (testin ısırdığının kanıtı).
func TestSkillModeOffBytes(t *testing.T) {
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	setSkillMode(t, chstore.CosreSkillModeOff)
	if chatSkillTurn(loopFirstTurn{On: true}, nil, skillSelectIn{Question: "checkout logları"}, nil, nil) != nil {
		t.Fatal("kip kapalı: plan nil olmalı")
	}
	lf := []mcp.Tool{{Name: "resolve_entity"}}
	if got := (*skillTurn)(nil).catalog(lf, []mcp.Tool{{Name: "get_trace"}}); !reflect.DeepEqual(got, lf) {
		t.Fatalf("kip kapalı: evren 12 araçlık liste aynen kalmalı: %v", got)
	}
	specs := loopFirstSpecs(loopFirstTestCatalog(t), true)
	in := stepInput{Specs: specs, V2: &v2LoopPlan{LoopFirst: loopFirstTurn{On: true}.step(nil, nil)}}
	if got := loopFirstPlan(in, stepPlan{}); !reflect.DeepEqual(got.Specs, loopFirstOffer(specs, nil, nil)) || got.SystemAddendum != "" {
		t.Fatal("kip kapalı: plan adımı taban listesini (loopFirstOffer) aynen vermeli")
	}
	if _, _, ok := (*skillTurn)(nil).serveLoad(copilot.ToolCall{Name: mcptools.LoadSkillToolName}, false); ok {
		t.Fatal("kip kapalı: load_skill çağrısı döngüce cevaplanmaz (bilinmeyen araç yolu)")
	}
	call := &[2]string{mcptools.LFServiceHealthName, `{"service":"checkout"}`}
	const q = "checkout sağlığı nasıl?"
	off := lfV2Exchange(t, auth.RoleViewer, q, call)
	if len(off.bodies) != 2 {
		t.Fatalf("araç turu + cevap turu bekleniyordu: %d", len(off.bodies))
	}
	for i, b := range off.bodies {
		offered := lfOfferedTools(t, b)
		if len(offered) > mcptools.LoopFirstMaxTools {
			t.Errorf("gövde %d: %d araç > 12", i, len(offered))
		}
		for _, n := range offered {
			if !mcptools.IsLoopFirstTool(n) && n != mcptools.ReadStoredResultToolName {
				t.Errorf("gövde %d: kip kapalıyken tablo dışı araç: %s", i, n)
			}
		}
		if strings.Contains(string(b), "SKILL TALİMATI") || strings.Contains(string(b), mcptools.LoadSkillToolName) {
			t.Errorf("gövde %d: kip kapalıyken skill izi var", i)
		}
	}
	if strings.Contains(off.stream, `"skills"`) || strings.Contains(off.stream, mcptools.LoadSkillToolName) {
		t.Error("kip kapalı: istemci akışında skill izi olmamalı")
	}
	setSkillMode(t, chstore.CosreSkillModeServer)
	on := lfV2Exchange(t, auth.RoleViewer, q, call)
	if reflect.DeepEqual(lfDigests(on.bodies), lfDigests(off.bodies)) {
		t.Fatal("server kipi farklı bir katalog göndermeliydi")
	}
	// v2 işareti taşımayan uç ve döngü-önce kapalı tur: üç değerde de aynı.
	setLoopFirst(t, chstore.CosreLoopFirstOff)
	var base lfRun
	for i, mode := range []string{chstore.CosreSkillModeOff, chstore.CosreSkillModeServer, chstore.CosreSkillModeModel} {
		setSkillMode(t, mode)
		got := lfV2Exchange(t, auth.RoleViewer, lfLoopQuestion, &[2]string{"compare_periods", `{"service":"checkout"}`})
		if i == 0 {
			base = got
			continue
		}
		if !reflect.DeepEqual(lfDigests(got.bodies), lfDigests(base.bodies)) || got.stream != base.stream {
			t.Errorf("döngü-önce kapalı tur skillMode=%s ile değişti", mode)
		}
	}
}

// server kipi tel üstünde: sorunun skill'i seçilir, tur ≤ 16 araç görür,
// talimat belgesi sistem isteminin sonundadır, load_skill sunulur ve model onu
// çağırınca sonraki turda yeni skill'in araçları açılır; load_skill araç
// yürütücüsüne inmez.
func TestSkillModeServerOnTheWire(t *testing.T) {
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	setSkillMode(t, chstore.CosreSkillModeServer)
	run := skV2Exchange(t, "checkout sağlığı nasıl?", func(n int) map[string]any {
		switch n {
		case 0:
			return toolCallMsg([2]string{mcptools.LoadSkillToolName, `{"skill":"logs"}`})
		case 1:
			return toolCallMsg([2]string{mcptools.SearchLogsV2Name, `{"service":"checkout","words":"timeout"}`})
		}
		return answerMsg("checkout p95 1830 ms.")
	})
	if len(run.bodies) != 3 {
		t.Fatalf("yükleme turu + araç turu + cevap turu bekleniyordu: %d model çağrısı", len(run.bodies))
	}
	first := lfOfferedTools(t, run.bodies[0])
	if len(first) > mcptools.SkillMaxTools {
		t.Fatalf("ilk turda %d araç > %d: %v", len(first), mcptools.SkillMaxTools, first)
	}
	for _, want := range []string{"resolve_entity", mcptools.LFServiceHealthName, mcptools.LoadSkillToolName, mcptools.LFTeamOverviewName, "get_operation_health"} {
		if !containsString(first, want) {
			t.Errorf("ilk turda %s yok: %v", want, first)
		}
	}
	if !containsString(first, mcptools.SearchLogsV2Name) || containsString(first, "get_log_histogram") {
		t.Errorf("ilk turda temel log aracı açık, seçilmeyen skill'in uzman aracı kapalı olmalı: %v", first)
	}
	sys := lfSystemPrompt(t, run.bodies[0])
	if !strings.Contains(sys, mcptools.SkillDocHeader(mcptools.SkillHealth)) || strings.Contains(sys, mcptools.SkillDocHeader(mcptools.SkillLogs)) {
		t.Error("ilk turda yalnız seçili skill'in belgesi isteme girmeli")
	}
	second := lfOfferedTools(t, run.bodies[1])
	if len(second) > mcptools.SkillMaxTools || !containsString(second, mcptools.SearchLogsV2Name) || !containsString(second, "get_log_histogram") {
		t.Errorf("yüklemeden sonraki turda logs araçları açılmalı (%d araç): %v", len(second), second)
	}
	if !strings.Contains(lfSystemPrompt(t, run.bodies[1]), mcptools.SkillDocHeader(mcptools.SkillLogs)) {
		t.Error("yüklenen skill'in belgesi sonraki turda isteme girmeli")
	}
	if calls := lfCallsOf(run.tools, mcptools.LoadSkillToolName); len(calls) != 0 {
		t.Errorf("load_skill araç yürütücüsüne inmemeli: %+v", calls)
	}
	if calls := lfCallsOf(run.tools, mcptools.SearchLogsV2Name); len(calls) != 1 {
		t.Errorf("search_logs bir kez yürümeliydi: %+v", run.tools.snapshot())
	}
	if !strings.Contains(run.stream, `\"loaded\":\"logs\"`) && !strings.Contains(run.stream, `"loaded":"logs"`) {
		t.Errorf("load_skill adımı akışta görünmeli")
	}
}

// PUT / GET / audit: bilinmeyen değer 400, admin dışı 403, değişim ayrı audit
// satırı; alan yokken varsayılan server.
func TestCosreSkillModePutGetAudit(t *testing.T) {
	c, _ := cache.NewNoop()
	s := &Server{cache: c, l1: newL1Cache(16), stats: newCacheStats(), auditQ: make(chan chstore.AuditEntry, 16)}
	st := &conversationFakeStore{}
	prevStore := cosreConversationStoreOf
	cosreConversationStoreOf = func(*Server) cosreConversationStore { return st }
	t.Cleanup(func() { cosreConversationStoreOf = prevStore })
	if got := chstore.DefaultCosreConversation().SkillMode; got != chstore.CosreSkillModeServer {
		t.Fatalf("varsayılan %q, beklenen server", got)
	}
	setSkillMode(t, chstore.CosreSkillModeServer)
	mux := http.NewServeMux()
	s.registerCosreConversationRoutes(mux)
	if w := rulesDo(mux, "GET", "/api/ai/cosre-conversation", "", auth.RoleViewer, ""); !strings.Contains(w.Body.String(), `"skillMode":"server"`) {
		t.Fatalf("GET: %s", w.Body)
	}
	if w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"skillMode":"auto"}`, auth.RoleAdmin, ""); w.Code != http.StatusBadRequest {
		t.Fatalf("geçersiz değer %d", w.Code)
	}
	if w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"skillMode":"off"}`, auth.RoleEditor, ""); w.Code != http.StatusForbidden {
		t.Fatalf("editor %d", w.Code)
	}
	w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"skillMode":"off"}`, auth.RoleAdmin, "")
	if w.Code != http.StatusOK || chstore.CurrentCosreConversation().SkillMode != chstore.CosreSkillModeOff || st.saved.SkillMode != chstore.CosreSkillModeOff {
		t.Fatalf("PUT %d: %s", w.Code, w.Body)
	}
	_ = nextAudit(t, s) // ortak satır
	if a := nextAudit(t, s); a.Details != `{"before":{"skillMode":"server"},"after":{"skillMode":"off"}}` {
		t.Fatalf("skillMode audit = %+v", a)
	}
}

// Durum: skill kipi etkin turda alışverişin kümesi tur sonunda yazılır; kip
// kapalıyken (skills nil) alan hiç yazılmaz ve var olan değere dokunulmaz.
func TestSkillModeWritesConversationState(t *testing.T) {
	st := &chatContextState{}
	on := &chatStateTurn{st: st, skills: func() []string { return []string{mcptools.SkillLogs} }}
	on.finalize()
	if !reflect.DeepEqual(st.ctx.Skills, []string{mcptools.SkillLogs}) || !st.dirty {
		t.Fatalf("durum kümesi yazılmalı: %+v dirty=%v", st.ctx.Skills, st.dirty)
	}
	raw, _ := json.Marshal(st.ctx)
	if !strings.Contains(string(raw), `"skills":["logs"]`) {
		t.Fatalf("durum blobu: %s", raw)
	}
	st.dirty = false
	(&chatStateTurn{st: st}).finalize()
	if !reflect.DeepEqual(st.ctx.Skills, []string{mcptools.SkillLogs}) || st.dirty {
		t.Fatal("kip kapalı tur durumdaki kümeye dokunmamalı")
	}
	if raw, _ := json.Marshal(ChatContext{Service: "checkout"}); strings.Contains(string(raw), "skills") {
		t.Fatalf("boş küme bloba yazılmamalı: %s", raw)
	}
	// Çözücü: devam sorusu Follow taşır, önceki servis ayrı alandadır.
	now := chatStateNow()
	res := resolveChatState(stateResolveIn{Question: "peki dün?", HasPrior: true, Now: now,
		Prev: ChatContext{Service: "checkout", Skills: []string{mcptools.SkillLogs}, UpdatedAt: now.UnixNano()}})
	if !res.Follow || res.PrevService != "checkout" || !reflect.DeepEqual(skillInherited(res), []string{mcptools.SkillLogs}) {
		t.Fatalf("devam sorusu önceki kümeyi devralmalı: %+v", res)
	}
	if res := resolveChatState(stateResolveIn{Question: "peki dün?", HasPrior: false, Now: now}); res.Follow {
		t.Fatal("ilk soru devralmaz")
	}
}
