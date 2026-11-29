package api

// chat_next_steps_test.go — v0.10.2501: döngü-önce cevabın sonraki adım
// çipleri. Pinler: kural tablosu, deterministik üretim, mevcut çiplerle
// birleşim, önyüz kataloğuyla eşitlik ve "followUps kapalı = akış aynı".

import (
	"net/http"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func setFollowUps(t *testing.T, on bool) {
	t.Helper()
	prev := chstore.CurrentCosreConversation()
	c := prev
	c.FollowUps = on
	chstore.SetCosreConversation(c)
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
}

func nsKinds(chips []chatFollowup) []string {
	out := make([]string, 0, len(chips))
	for _, c := range chips {
		out = append(out, c.Kind)
	}
	return out
}

const nsTrace = "0123456789abcdef0123456789abcdef"

// Kural tablosu: tetikleyici = en son yürüyen veri aracı; aday sırası sabit;
// cevaplayacak aracı zaten yürümüş, öznesi durumda olmayan ve daha önce
// sorulmuş çip düşer; en çok üç.
func TestNextStepChipRules(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   nextStepIn
		want []string
	}{
		{"servis sağlığı", nextStepIn{Called: []string{"resolve_entity", mcptools.LFServiceHealthName}, Service: "checkout"},
			[]string{nsCompareYesterday, nsFailingTraces, nsDependencies}},
		{"sağlık + kıyas yürüdü", nextStepIn{Called: []string{mcptools.LFCompareWindowsName, mcptools.LFServiceHealthName}, Service: "checkout"},
			[]string{nsFailingTraces, nsDependencies}},
		{"takım bakışı (servissiz)", nextStepIn{Called: []string{mcptools.LFTeamOverviewName}}, []string{nsTopErrors}},
		{"takım bakışı (servis var)", nextStepIn{Called: []string{mcptools.LFTeamOverviewName}, Service: "checkout"}, []string{nsTopErrors, nsProblems}},
		{"en çok hata verenler", nextStepIn{Called: []string{mcptools.LFTopErrorsName}, Service: "checkout"}, []string{nsFailingTraces, nsErrorLogs, nsDeploys}},
		{"problemler", nextStepIn{Called: []string{mcptools.LFProblemsName}, Service: "checkout"}, []string{nsErrorLogs, nsDeploys, nsDependencies}},
		{"trace arama", nextStepIn{Called: []string{mcptools.FindTracesName}, Service: "checkout", Trace: nsTrace}, []string{nsTraceLogs, nsErrorLogs, nsDependencies}},
		{"trace arama (trace yok)", nextStepIn{Called: []string{mcptools.FindTracesName}, Service: "checkout"}, []string{nsErrorLogs, nsDependencies}},
		{"trace açıklama", nextStepIn{Called: []string{mcptools.ExplainTraceName}, Service: "checkout", Trace: nsTrace}, []string{nsTraceLogs, nsDependencies, nsCompareYesterday}},
		{"log arama", nextStepIn{Called: []string{mcptools.SearchLogsV2Name}, Service: "orders"}, []string{nsFailingTraces, nsDeploys, nsProblems}},
		{"metrik", nextStepIn{Called: []string{mcptools.LFMetricChartName}, Service: "orders"}, []string{nsCompareYesterday, nsDeploys, nsProblems}},
		{"pencere kıyası", nextStepIn{Called: []string{mcptools.LFCompareWindowsName}, Service: "orders"}, []string{nsFailingTraces, nsErrorLogs, nsProblems}},
		{"bağımlılık", nextStepIn{Called: []string{mcptools.LFDependenciesName}, Service: "orders"}, []string{nsFailingTraces, nsProblems, nsCompareYesterday}},
		{"uzman araç (skill alanı)", nextStepIn{Called: []string{"get_log_histogram"}, Service: "orders"}, []string{nsFailingTraces, nsDeploys, nsProblems}},
		{"son araç tetikler", nextStepIn{Called: []string{mcptools.LFServiceHealthName, mcptools.SearchLogsV2Name}, Service: "orders"}, []string{nsFailingTraces, nsDeploys, nsProblems}},
		{"bilgi araması", nextStepIn{Called: []string{"search_knowledge"}, Service: "orders"}, nil},
		{"araç yok", nextStepIn{Service: "orders"}, nil},
		{"yalnız ad çözümü", nextStepIn{Called: []string{"resolve_entity", mcptools.LoadSkillToolName}, Service: "orders"}, nil},
		{"servis yok", nextStepIn{Called: []string{mcptools.LFServiceHealthName}}, nil},
		{"güvensiz servis adı", nextStepIn{Called: []string{mcptools.LFServiceHealthName}, Service: "a b; rm"}, nil},
		{"sorulmuş çip düşer", nextStepIn{Called: []string{mcptools.LFServiceHealthName}, Service: "checkout", Asked: []string{"checkout bugün düne göre nasıl?"}},
			[]string{nsFailingTraces, nsDependencies}},
	} {
		got := nextStepChips(tc.in)
		if !reflect.DeepEqual(nsKinds(got), tc.want) && len(got)+len(tc.want) > 0 {
			t.Errorf("%s: %v, beklenen %v", tc.name, nsKinds(got), tc.want)
		}
		if len(got) > nextStepMax {
			t.Errorf("%s: %d çip > %d", tc.name, len(got), nextStepMax)
		}
		if !reflect.DeepEqual(got, nextStepChips(tc.in)) {
			t.Errorf("%s: aynı girdi aynı çipleri vermeli", tc.name)
		}
		for _, c := range got {
			if c.Label == "" || c.Text == "" || strings.Contains(c.Text, nextStepSubject) || !isQuestionChip(c) {
				t.Errorf("%s: çip eksik ya da yer tutucu dolmamış: %+v", tc.name, c)
			}
		}
	}
	chips := nextStepChips(nextStepIn{Called: []string{mcptools.LFServiceHealthName}, Service: "checkout"})
	if chips[0].Text != "checkout bugün düne göre nasıl?" || chips[0].Label != "Dünle kıyasla" || chips[0].Subject != "checkout" ||
		chips[1].Text != "checkout hatalı trace'lerini göster" || chips[2].Text != "checkout bağımlılıklarına bak" {
		t.Errorf("servis sağlığı çipleri: %+v", chips)
	}
	// Her satır bilinen kurallardan kurulur; her kuralın aracı döngü-önce
	// tablosundadır; her döngü-önce veri aracının bir satırı vardır.
	for row, kinds := range nextStepRows {
		if len(kinds) == 0 || len(kinds) > nextStepMax {
			t.Errorf("%s: %d aday", row, len(kinds))
		}
		for _, k := range kinds {
			r, ok := nextStepRules[k]
			if !ok || r.Kind != k || !mcptools.IsLoopFirstTool(r.Tool) || r.Label == "" {
				t.Errorf("%s: kural %q eksik / aracı tablo dışı", row, k)
			}
		}
	}
	for _, tool := range mcptools.LoopFirstOrder() {
		if row := nextStepRowOf(tool); row == "" && tool != "resolve_entity" && tool != "search_knowledge" {
			t.Errorf("%s: tetikleyici satırı yok", tool)
		}
	}
	// Çipin sorusu bir sonraki turda doğru skill'i seçtirir (sunucu seçimi).
	for kind, want := range map[string]string{nsCompareYesterday: mcptools.SkillChanges, nsFailingTraces: mcptools.SkillTraces,
		nsDependencies: mcptools.SkillTopology, nsErrorLogs: mcptools.SkillLogs, nsDeploys: mcptools.SkillChanges,
		nsProblems: mcptools.SkillProblems, nsTopErrors: mcptools.SkillHealth, nsTraceLogs: mcptools.SkillLogs} {
		q := strings.ReplaceAll(nextStepRules[kind].Ask, nextStepSubject, "checkout")
		if got := rankChatSkills(skillSelectIn{Question: q}); !containsString(got, want) {
			t.Errorf("%s: %q sorusu %s skill'ini seçtirmeli: %v", kind, q, want, got)
		}
	}
}

// Birleşim: kural çipleri önce; soru olmayan mevcut çipler aynen; mevcut soru
// çipleri yalnız boş yere; toplam soru çipi ≤ 3. Kapalıyken (nil) olay aynen.
func TestNextStepsApply(t *testing.T) {
	st := &chatContextState{ctx: ChatContext{Service: "checkout"}}
	n := &nextSteps{stt: &chatStateTurn{st: st}}
	n.note(mcptools.LFProblemsName, true) // hata dönen araç tetiklemez
	n.note("resolve_entity", false)
	n.note(mcptools.LFServiceHealthName, false)
	link := chatFollowup{Text: "grubu aç", Kind: "exception_group", Href: "/problems?exc=abc"}
	old := chatFollowup{Text: "checkout en hatalı operasyonları?", Label: "Operasyonları göster", Kind: "operations"}
	ans := map[string]any{"text": "checkout iyi görünüyor.", "followups": []chatFollowup{old, link}, "suggestions": []string{old.Text}}
	n.apply(ans, nil)
	got, _ := ans["followups"].([]chatFollowup)
	if want := []string{nsCompareYesterday, nsFailingTraces, nsDependencies, "exception_group"}; !reflect.DeepEqual(nsKinds(got), want) {
		t.Fatalf("çipler %v, beklenen %v", nsKinds(got), want)
	}
	if sug, _ := ans["suggestions"].([]string); len(sug) != 3 || sug[0] != "checkout bugün düne göre nasıl?" {
		t.Errorf("eski istemcinin metin çipleri yeni soru çipleri olmalı: %v", sug)
	}
	// İki kural çipi: boş kalan tek yer mevcut soru çipiyle dolar.
	n2 := &nextSteps{stt: &chatStateTurn{st: st}}
	n2.note(mcptools.LFCompareWindowsName, false)
	n2.note(mcptools.LFServiceHealthName, false)
	ans2 := map[string]any{"text": "checkout iyi.", "followups": []chatFollowup{old, {Text: "checkout teknik hataları?", Kind: "exceptions"}}}
	n2.apply(ans2, nil)
	if got, _ := ans2["followups"].([]chatFollowup); !reflect.DeepEqual(nsKinds(got), []string{nsFailingTraces, nsDependencies, "operations"}) {
		t.Errorf("boş yer mevcut soru çipiyle dolmalı: %v", nsKinds(got))
	}
	// Kural çipi yok → olay aynen; boş cevap → aynen; nil alıcı → aynen.
	for name, run := range map[string]func(map[string]any){
		"kural yok": func(m map[string]any) { (&nextSteps{stt: &chatStateTurn{st: st}}).apply(m, nil) },
		"nil alıcı": func(m map[string]any) { (*nextSteps)(nil).apply(m, nil) },
		"boş cevap": func(m map[string]any) { m["text"] = ""; n.apply(m, nil) },
	} {
		m := map[string]any{"text": "tamam", "followups": []chatFollowup{old}, "suggestions": []string{old.Text}}
		run(m)
		if fu, _ := m["followups"].([]chatFollowup); len(fu) != 1 || fu[0].Kind != "operations" {
			t.Errorf("%s: mevcut çipler aynen kalmalı: %+v", name, m["followups"])
		}
	}
	(*nextSteps)(nil).note("x", false)
	// Ayar kapısı.
	setFollowUps(t, false)
	if newNextSteps(nil) != nil {
		t.Error("followUps kapalı: toplayıcı nil olmalı")
	}
	setFollowUps(t, true)
	if newNextSteps(nil) == nil {
		t.Error("followUps açık: toplayıcı kurulmalı")
	}
}

// Tel üstünde: açıkken döngü-önce cevabın takip çipleri kuraldan gelir;
// kapalıyken istek gövdeleri aynı kalır (model çağrısı eklenmez) ve akışta
// kural çipi yoktur.
func TestNextStepsOnTheWire(t *testing.T) {
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	call := &[2]string{mcptools.LFServiceHealthName, `{"service":"checkout"}`}
	const q = "checkout sağlığı nasıl?"
	setFollowUps(t, false)
	off := lfV2Exchange(t, auth.RoleViewer, q, call)
	setFollowUps(t, true)
	on := lfV2Exchange(t, auth.RoleViewer, q, call)
	if !reflect.DeepEqual(lfDigests(on.bodies), lfDigests(off.bodies)) {
		t.Fatal("çipler model isteğini değiştirmemeli (ek model çağrısı / istem eki yok)")
	}
	if strings.Contains(off.stream, `"next_`) {
		t.Errorf("followUps kapalı: akışta kural çipi olmamalı")
	}
	if on.stream == off.stream {
		t.Fatal("followUps açık: akış sonraki adım çiplerini taşımalı")
	}
	for _, want := range []string{`"kind":"next_compare_yesterday"`, `"label":"Dünle kıyasla"`, `"subject":"checkout"`} {
		if !strings.Contains(on.stream, want) {
			t.Errorf("akışta %s yok", want)
		}
	}
}

// Önyüz kataloğu: her kuralın etiketi ve sorusu TR kataloğunda sunucudaki
// metinle AYNI; EN kataloğunda aynı anahtarlar dolu ve yer tutucu korunmuş.
func TestNextStepCatalogInSync(t *testing.T) {
	read := func(path string) map[string]string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, m := range regexp.MustCompile(`(?m)^\s*'(cosre\.next\.[a-z_.]+)':\s*'((?:[^'\\]|\\.)*)',`).FindAllStringSubmatch(string(b), -1) {
			out[m[1]] = strings.ReplaceAll(m[2], `\'`, `'`)
		}
		return out
	}
	tr, en := read("../../frontend/src/lib/i18n.tr.ts"), read("../../frontend/src/lib/i18n.en.ts")
	if len(tr) != 2*len(nextStepRules) || len(en) != len(tr) {
		t.Fatalf("katalog anahtarı: tr %d, en %d; beklenen %d", len(tr), len(en), 2*len(nextStepRules))
	}
	for kind, r := range nextStepRules {
		key := "cosre.next." + strings.TrimPrefix(kind, "next_")
		if tr[key] != r.Label || tr[key+".ask"] != r.Ask {
			t.Errorf("%s: TR katalog sunucu metniyle aynı değil: %q / %q", kind, tr[key], tr[key+".ask"])
		}
		if en[key] == "" || en[key+".ask"] == "" || strings.Contains(r.Ask, nextStepSubject) != strings.Contains(en[key+".ask"], nextStepSubject) {
			t.Errorf("%s: EN katalog eksik ya da yer tutucu farklı: %q / %q", kind, en[key], en[key+".ask"])
		}
	}
}

// PUT / GET / audit; alan yokken varsayılan açık, yazılı false saklanır.
func TestCosreFollowUpsPutGetAudit(t *testing.T) {
	c, _ := cache.NewNoop()
	s := &Server{cache: c, l1: newL1Cache(16), stats: newCacheStats(), auditQ: make(chan chstore.AuditEntry, 16)}
	st := &conversationFakeStore{}
	prevStore := cosreConversationStoreOf
	cosreConversationStoreOf = func(*Server) cosreConversationStore { return st }
	t.Cleanup(func() { cosreConversationStoreOf = prevStore })
	if !chstore.DefaultCosreConversation().FollowUps {
		t.Fatal("varsayılan açık olmalı")
	}
	setFollowUps(t, true)
	mux := http.NewServeMux()
	s.registerCosreConversationRoutes(mux)
	if w := rulesDo(mux, "GET", "/api/ai/cosre-conversation", "", auth.RoleViewer, ""); !strings.Contains(w.Body.String(), `"followUps":true`) {
		t.Fatalf("GET: %s", w.Body)
	}
	if w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"followUps":false}`, auth.RoleEditor, ""); w.Code != http.StatusForbidden {
		t.Fatalf("editor %d", w.Code)
	}
	w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"followUps":false}`, auth.RoleAdmin, "")
	if w.Code != http.StatusOK || chstore.CurrentCosreConversation().FollowUps || st.saved.FollowUps {
		t.Fatalf("PUT %d: %s", w.Code, w.Body)
	}
	_ = nextAudit(t, s) // ortak satır
	if a := nextAudit(t, s); a.Details != `{"before":{"followUps":true},"after":{"followUps":false}}` {
		t.Fatalf("followUps audit = %+v", a)
	}
}
