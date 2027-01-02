package api

// QA turu (2027-01-02) — canlı soruların sunucu tarafındaki düzeltmeleri.

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func allOffered(string) bool { return true }

func TestAnswersFixedPlans(t *testing.T) {
	plan := func(in subjectPrefetchIn) (string, map[string]any) {
		in.Offered = allOffered
		tool, raw, ok := subjectPrefetchPlan(in)
		if !ok {
			return "", nil
		}
		m := map[string]any{}
		_ = json.Unmarshal(raw, &m)
		return tool, m
	}
	// 96 — "düne göre" kıyası endpoint okumasını düşürmez.
	tool, a := plan(subjectPrefetchIn{Question: "Düne göre en çok bozulan endpointler hangileri?", Baseline: "yesterday"})
	if tool != opHealthToolName || a["sort"] != "worsened" {
		t.Errorf("96: %s %v", tool, a)
	}
	if f, _ := fixedQuestionPlan(subjectPrefetchIn{Question: "Düne göre en çok bozulan endpointler hangileri?", Baseline: "yesterday"}, "", 3600); !f.Narrate {
		t.Error("96: okuma sorunun tamamını karşılıyor")
	}
	// Öteki sıralarda taban taşınmaz: okuma kıyas sorusunun cevabı değildir.
	if tool, _ = plan(subjectPrefetchIn{Question: "düne göre en yavaş endpointler", Baseline: "yesterday"}); tool == opHealthToolName {
		t.Error("96: kıyassız sıra kıyas sorusuna verildi")
	}
	// 97 — en az hata veren servisler artan sırayla.
	for q, n := range map[string]float64{"En az hata veren 5 servis hangisi?": 5, "en az hata veren servisler hangileri?": fleetSlowShown} {
		tool, a = plan(subjectPrefetchIn{Question: q})
		if tool != "list_services" || a["limit"] != n || serviceSortAsk(q) != "error_rate asc" {
			t.Errorf("97 %q: %s %v sıra=%q", q, tool, a, serviceSortAsk(q))
		}
	}
	// "en az N" alt sınırdır, "en az hata veren" değil: sıra ters dönmez.
	for _, q := range []string{"En az 100 hata veren servisler hangileri?", "en az bir hata veren servisler", "hata oranı en az %5 olan servisler"} {
		if serviceSortAsk(q) != "error_rate" {
			t.Errorf("alt sınır %q: sıra=%q", q, serviceSortAsk(q))
		}
		if !(&chatStateTurn{question: q}).fleetAsk() {
			t.Errorf("alt sınır %q: filo sorusudur", q)
		}
		in := subjectPrefetchIn{Question: q, Offered: allOffered}
		if f, ok := fixedQuestionPlan(in, "", 3600); ok && (f.Tool == "list_services" || f.Narrate) {
			// Eşiği sunucu bütün servislerde uygular (service_threshold.go); sıra
			// tersine dönmez, tavan konmaz, araçlar kapanmaz.
			if _, thr := mcptools.ServiceThresholdAsk(q); thr && f.Tool == "list_services" && f.Args["limit"] == nil && !f.Narrate {
				continue
			}
			t.Errorf("alt sınır %q: %+v", q, f)
		}
	}
	// 88, 94 — geçmiş sorusu problem geçmişini okur.
	for _, q := range []string{"bu daha önce yaşandı mı?", "buna benzer problem daha önce oldu mu", "bu sorun daha önce de olmuş muydu"} {
		tool, a = plan(subjectPrefetchIn{Question: q, Service: "orders-api"})
		if tool != mcptools.LFProblemsName || a["view"] != "window_events" || a["range_s"] != float64(604800) || a["service"] != "orders-api" {
			t.Errorf("88 %q: %s %v", q, tool, a)
		}
	}
	for _, q := range []string{"bu exception daha önce oldu mu", "daha önce söylediğin servis hangisiydi", "POST /pay daha önce yavaş mıydı"} {
		if tool, a = plan(subjectPrefetchIn{Question: q, Service: "orders-api"}); a["view"] == "window_events" {
			t.Errorf("88 %q: %s %v", q, tool, a)
		}
	}
	if tool, _ = plan(subjectPrefetchIn{Question: "bu daha önce yaşandı mı?"}); tool != "" {
		t.Error("88: öznesiz soruda okuma yapıldı")
	}
	// 84 — cluster × namespace dökümü.
	for q, want := range map[string]bool{"hangi cluster ve namespace'lerde çalışan servislerimiz var?": true, "servislerimiz hangi namespace'lerde çalışıyor": true,
		"takımımın servisleri hangi namespace'lerde": false, "checkout-api hangi namespace'te": false, "hangi namespace'lerde en çok hata var": false, "cluster nedir": false} {
		in := subjectPrefetchIn{Question: q, Offered: allOffered}
		f, _ := fixedQuestionPlan(in, "", 3600)
		if f.Places != want || want && (f.Tool != "list_services" || !f.Narrate) {
			t.Errorf("84 %q: %+v", q, f)
		}
	}
}

func TestPathAsk(t *testing.T) {
	services := []string{"mobile-bff", "orders-api", "ledger-api"}
	for q, want := range map[string][2]string{
		"mobile-bff'ten gelen bir istek oracle'a hangi yoldan ulaşıyor": {"mobile-bff", "oracle"},
		"mobile-bff'ten ledger-api'ye hangi yoldan gidiliyor":           {"mobile-bff", "ledger-api"},
		"istek ledger-api'ye mobile-bff'ten hangi yoldan geliyor":       {"mobile-bff", "ledger-api"},
		"orders-api kafkaya hangi servisler üzerinden gidiyor":          {"orders-api", "kafka"},
		"orders-api oracle'a hangi ara servisler üzerinden gidiyor":     {"orders-api", "oracle"},
		// "üzerinden" başka bir şeyi soruyorsa ya da yön tüketimse yol sorusu değildir.
		"orders-api hangi kafka topic üzerinden mesaj alıyor?":        {},
		"ledger-api oracle'a hangi IP üzerinden bağlanıyor?":          {},
		"ledger-api üzerinden oracle'a giden hangi sorgular yavaş":    {},
		"orders-api'nin redis'e hangi pod üzerinden hatası var":       {},
		"orders-api kafka'dan hangi servisler üzerinden mesaj alıyor": {},
		"mobile-bff nasıl":                          {},
		"mobile-bff oracle'a bağlanıyor mu":         {},
		"oracle'a hangi yoldan gidiliyor":           {},
		"mobile-bff'i hangi yoldan izleyebilirim":   {},
		"mobile-bff'te oracle hatası nasıl çözülür": {},
		"mobile-bff ile ledger-api'yi karşılaştır ": {},
	} {
		if from, to := pathAsk(q, services); from != want[0] || to != want[1] {
			t.Errorf("%q: %q → %q", q, from, to)
		}
	}
}

// Yol sorusuna ikinci iş eklendiyse araçlar kapanmaz.
func TestPathSeededLocksOnlyPathAsk(t *testing.T) {
	args := json.RawMessage(`{"service":"mobile-bff","view":"topology","target":"oracle"}`)
	for q, want := range map[string]bool{
		"mobile-bff oracle'a hangi yoldan gidiyor":                  true,
		"mobile-bff oracle'a hangi yoldan gidiyor ve neden yavaş":   false,
		"mobile-bff oracle'a hangi yoldan gidiyor, hata var mı":     false,
		"mobile-bff oracle'a hangi yoldan gidiyor, sorguları neler": false,
	} {
		if got := pathSeeded(q, mcptools.LFDependenciesName, args); got != want {
			t.Errorf("%q: %v", q, got)
		}
	}
}

func TestDependenciesPathPlan(t *testing.T) {
	c, err := lfPlanDependencies(mcptools.LFDependenciesArgs{Service: "mobile-bff", Target: "oracle"})
	if err != nil || c.Answer != lfAnswerPath || c.PathTarget != "oracle" {
		t.Errorf("hedefli topoloji yol arar: %+v %v", c, err)
	}
	c, _ = lfPlanDependencies(mcptools.LFDependenciesArgs{Service: "mobile-bff", View: "outbound", Target: "/"})
	if c.Answer != lfAnswerExternalHosts {
		t.Errorf("target=/ hedefsizdir: %+v", c)
	}
	yes, no := outboundMissNoteTR(true, "/pay"), outboundMissNoteTR(false, "/pay")
	if yes == no || !strings.Contains(yes, "/pay") || !strings.Contains(no, "okunamadı") || strings.Contains(yes, " ya da okuyucu") {
		t.Errorf("iki neden tek cümlede: %q / %q", yes, no)
	}
}

func TestStepFailureEmit(t *testing.T) {
	for _, err := range []error{nil, errors.New("x")} {
		failed := false
		emit := stepFailureEmit(&failed)
		n := emitGuidedStep(emit, outboundProbeTool, "{}")
		emitGuidedStepResult(emit, n, outboundProbeTool, "metin", err)
		if failed != (err != nil) {
			t.Errorf("%v → %v", err, failed)
		}
	}
}

func TestDependencyPathTextTR(t *testing.T) {
	p := mcptools.PathSearch{Service: "a-api", Target: "oracle", Depth: 4, Paths: []mcptools.FoundPath{
		{Nodes: []string{"a-api", "b-api", "db:oracle@ORD"}, Calls: []uint64{120, 40}}}}
	s := dependencyPathTextTR(p)
	for _, w := range []string{"a-api → b-api → oracle@ORD", "120", "40", "tek bir isteğin"} {
		if !strings.Contains(s, w) {
			t.Errorf("%q yok: %s", w, s)
		}
	}
	miss := dependencyPathTextTR(mcptools.PathSearch{Service: "a-api", Target: "oracle", Depth: 4})
	cut := dependencyPathTextTR(mcptools.PathSearch{Service: "a-api", Target: "oracle", Depth: 4, Truncated: true})
	if !strings.Contains(miss, "bulunamadı") || !strings.Contains(cut, "kesildi") || miss == cut {
		t.Errorf("yok / kesildi ayrı yazılmalı: %q / %q", miss, cut)
	}
}

// 90 — bir penceresi boş kıyas: yüzde de "trafik yeni" de yazılmaz.
func TestEmptyWindowCompareTR(t *testing.T) {
	loc := time.UTC
	at := func(h int) time.Time { return time.Date(2026, 8, 8, h, 0, 0, 0, loc) }
	wins := []absWindow{{at(4), at(5)}, {at(8), at(9)}}
	s, ok := emptyWindowCompareTR("orders-api", wins, []aiRED{{}, {Spans: 50, Rate: 0.5, ErrorRate: 1.5, P99Ms: 20}}, loc)
	if !ok || !strings.Contains(s, "Pencere 1") || !strings.Contains(s, "veri yok") || strings.Contains(s, "0.00") || strings.Contains(s, "Fark (") || !strings.Contains(s, "50 span") {
		t.Errorf("%v %s", ok, s)
	}
	for _, r := range [][]aiRED{{{Spans: 1}, {Spans: 2}}, {{}, {}}} {
		if _, ok := emptyWindowCompareTR("orders-api", wins, r, loc); ok {
			t.Errorf("yalnız tek boş pencerede: %v", r)
		}
	}
}

// 91 — tavanı az aşan sonuç bütün verilir; yüz karakter için ayrı tur gitmez.
func TestSlightOverflowIsNotStored(t *testing.T) {
	v2 := &v2LoopPlan{Budget: loopBudget{ToolTextBytes: 2048}}
	m := newChatStoredResults(true)
	near, far := strings.Repeat("a", 2048+104), strings.Repeat("a", 2048+600)
	if got := m.clampForLoop(v2, "x", near, 1); got != near || m.storedBytes() != 0 {
		t.Errorf("104 karakterlik kuyruk kesildi: %d", len(got))
	}
	if got := m.clampForLoop(v2, "x", far, 1); got == far || m.storedBytes() == 0 {
		t.Error("büyük sonuç kesilip saklanmalı")
	}
	if got := newChatStoredResults(true).clampForLoop(nil, "x", strings.Repeat("a", chatToolResultMaxRunes+50), 1); !strings.Contains(got, "ref") {
		t.Error("v1 değişmez")
	}
}

// 98 — anlatım turunda gelen araç çağrısı koşulmaz; ikinci istek araçsız gider.
func TestNarrateOnlyIgnoresToolCalls(t *testing.T) {
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	setSkillMode(t, chstore.CosreSkillModeOff)
	r := lfV2Exchange(t, auth.RoleViewer, "Açık problemlerin kök nedeni?", &[2]string{mcptools.LFTopErrorsName, `{"breakdown":"services"}`})
	if n := len(lfCallsOf(r.tools, mcptools.LFTopErrorsName)); n != 0 {
		t.Errorf("anlatım turunda araç koştu: %d", n)
	}
	if len(r.bodies) != 2 {
		t.Fatalf("istek sayısı %d", len(r.bodies))
	}
	if got := lfOfferedTools(t, r.bodies[1]); len(got) != 0 {
		t.Errorf("ikinci istek araç taşıdı: %v", got)
	}
}

func TestChatQuestionHint(t *testing.T) {
	q := chatQuestionHint("soru", true, 7200, "yesterday", time.UTC)
	if q.Window != 2*time.Hour || q.EndpointShift != 24*time.Hour || q.Text != "soru" {
		t.Errorf("%+v", q)
	}
	if q = chatQuestionHint("soru", false, 7200, "previous", time.UTC); q.Window != 0 || q.EndpointShift != 0 {
		t.Errorf("söylenmeyen pencere taşındı: %+v", q)
	}
}

func TestProblemsThenAsk(t *testing.T) {
	for q, want := range map[string]int64{
		"dün bu saatlerde kaç problem vardı":            86400,
		"Geçen hafta bu saatte hangi problemler açıktı": 604800,
		"dün kaç problem vardı":                         0,
		"dün bu saatte hata oranı kaçtı":                0,
		"dün bu saatte neden problem açıldı, kaç tane":  0,
	} {
		if got := problemsThenAsk(q, guidedTokens(normalizeGuidedMsg(q))); got != want {
			t.Errorf("%q: %d, beklenen %d", q, got, want)
		}
	}
}
