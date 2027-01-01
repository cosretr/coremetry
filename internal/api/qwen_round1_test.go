package api

// Sohbet turu 1 (2027-01-01) bulgularının SAF testleri: yönlendirme, kapsam, metin.

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

const pastedLockError = "org.example.dao.CannotAcquireLockException: could not execute\n\tat com.acme.Repo.save(Repo.java:12)\nCaused by: java.sql.SQLException: ORA-00054: resource busy\nUPDATE ORDERS SET X=1"

func TestPastedErrorAskAndGroupPick(t *testing.T) {
	if !pastedErrorAsk(pastedLockError) || pastedErrorAsk("NullPointerException nedir?") || pastedErrorAsk("checkout hata alıyor mu?") {
		t.Fatal("yapıştırma ayrımı")
	}
	terms := pastedSearchTerms(pastedLockError)
	if len(terms) < 2 || terms[0] != "ORA-00054" || !containsFold(terms, "CannotAcquireLockException") {
		t.Fatalf("terimler: %v", terms)
	}
	g, ok := pickPastedGroup(pastedLockError, []chstore.ExceptionGroup{
		{Fingerprint: "a", Type: "TimeoutException", Message: "ORA-00054", Occurrences: 900},
		{Fingerprint: "b", Type: "org.example.dao.CannotAcquireLockException", Message: "resource busy", Occurrences: 3}})
	if !ok || g.Fingerprint != "b" {
		t.Fatalf("grup: %+v", g)
	}
	if _, ok := pickPastedGroup("x", nil); ok {
		t.Fatal("grup yokken seçim yok")
	}
}

func TestMessagingTopicOf(t *testing.T) {
	fz := func(ops ...string) opMatch { return opMatch{Kind: "fuzzy", Ops: ops} }
	for _, c := range []struct {
		name, q string
		m       opMatch
		want    string
	}{
		{"yayın + tüketim", "stock.daily neden yavaş", fz("stock.daily publish", "kafka.consume <stock.daily>"), "stock.daily"},
		{"iki ayrı topic", "stock neden yavaş", fz("stock.daily publish", "stock.weekly publish"), ""},
		{"mesajlaşma değil", "redis session yavaş", fz("redis GET session", "redis SET session"), ""},
		{"operasyon soruldu", "stock.daily operasyonu", fz("stock.daily publish", "stock.daily consume"), ""},
		{"tam eşleşme", "stock.daily publish", opMatch{Kind: "exact", Ops: []string{"stock.daily publish", "stock.daily consume"}}, ""},
	} {
		if got := messagingTopicOf(c.q, c.m); got != c.want {
			t.Errorf("%s: %q, %q bekleniyordu", c.name, got, c.want)
		}
	}
	if m := dropNavigationOps("risk sayfası", fz("Navigation: /risk", "risk publish")); len(m.Ops) != 1 || m.Ops[0] != "risk publish" {
		t.Errorf("sayfa geçişi düşmedi: %v", m.Ops)
	}
	if m := dropNavigationOps("navigation: /risk", fz("Navigation: /risk", "risk publish")); len(m.Ops) != 2 {
		t.Errorf("sorulan sayfa geçişi düştü: %v", m.Ops)
	}
}

func TestSubjectPrefetchPlan(t *testing.T) {
	all := func(string) bool { return true }
	for _, c := range []struct {
		name string
		in   subjectPrefetchIn
		tool string
		args string
	}{
		{"topic", subjectPrefetchIn{Question: "stock.daily neden yavaş", Topic: "stock.daily", RangeS: 10800, Offered: all}, mcptools.MessagingFlowName, `"topic":"stock.daily"`},
		{"dış hedefler", subjectPrefetchIn{Question: "dis servislerden hata donen var mi", Service: "checkout", Offered: all}, mcptools.LFDependenciesName, `"view":"outbound"`},
		{"servis yavaş", subjectPrefetchIn{Question: "neden yavaş peki", Service: "checkout", RangeS: 10800, Offered: all}, mcptools.LFProblemsName, `"range_s":10800`},
		{"süre soruda", subjectPrefetchIn{Question: "checkout son 2 saatte neden yavaş", Service: "checkout", RangeS: 10800, Offered: all}, mcptools.LFProblemsName, `"range_s":7200`},
		{"sayfanın servisi", subjectPrefetchIn{Question: "neden yavaş", PageService: "checkout", Offered: all}, mcptools.LFProblemsName, `"service":"checkout"`},
		{"tanınmayan ad", subjectPrefetchIn{Question: "orders-api neden yavaş?", PageService: "checkout", Offered: all}, "", ""},
		{"servis yok", subjectPrefetchIn{Question: "neden yavaş", Offered: all}, "", ""},
		{"veritabanı", subjectPrefetchIn{Question: "veritabanı neden yavaş", Service: "checkout", Offered: all}, "", ""},
		{"sağlık", subjectPrefetchIn{Question: "checkout nasıl", Service: "checkout", Offered: all}, "", ""},
		{"yol tarifi", subjectPrefetchIn{Question: "dış servis hatalarını nasıl görebilirim", Offered: all}, "", ""},
		{"kapalı", subjectPrefetchIn{Question: "neden yavaş", Service: "checkout", Blocked: true, Offered: all}, "", ""},
		{"araç yok", subjectPrefetchIn{Question: "neden yavaş", Service: "checkout", Offered: func(string) bool { return false }}, "", ""},
	} {
		tool, args, ok := subjectPrefetchPlan(c.in)
		if ok != (c.tool != "") || tool != c.tool || !strings.Contains(string(args), c.args) {
			t.Errorf("%s: %q %s", c.name, tool, args)
		}
		if c.name == "dış hedefler" && strings.Contains(string(args), "checkout") {
			t.Errorf("soruda anılmayan servis daralttı: %s", args)
		}
	}
}

func TestExternalHostsText(t *testing.T) {
	rows := []chstore.ExternalHost{
		{Host: "mail.example.net", Calls: 5000, P99Ms: 20, CallerNames: []string{"notify"}, Callers: 1},
		{Host: "psp.example.net", Calls: 200, Errors: 40, ErrorRate: 20, P99Ms: 3100, CallerNames: []string{"payments"}, Callers: 1}}
	got := externalHostsTextTR(rows, "", "")
	if !strings.Contains(got, "2 hedef, 5.200 çağrı, 40 hata") || !strings.Contains(got, "1. psp.example.net: 200 çağrı, 40 hata") {
		t.Errorf("filo: %s", got)
	}
	got = externalHostsTextTR(rows, "notify", "prod")
	if strings.Contains(got, "psp.example.net") || !strings.Contains(got, "Hata dönen dış hedef yok") || !strings.Contains(got, "uygulanmadı") {
		t.Errorf("servis: %s", got)
	}
	if got = externalHostsTextTR(nil, "", ""); !strings.Contains(got, "kaydı yok") {
		t.Errorf("boş: %s", got)
	}
	c, err := lfPlanDependencies(mcptools.LFDependenciesArgs{View: "outbound"})
	if err != nil || c.Answer != lfAnswerExternalHosts {
		t.Errorf("hedefsiz outbound: %+v %v", c, err)
	}
	if _, err = lfPlanDependencies(mcptools.LFDependenciesArgs{}); err == nil {
		t.Error("topoloji servissiz koşmamalı")
	}
}

func TestPageScopeInjection(t *testing.T) {
	schema := map[string]any{"properties": map[string]any{"service": map[string]any{}, "range_s": map[string]any{"maximum": 604800}}}
	now := time.Unix(1_800_000_000, 0)
	run := func(tool, args string, sc toolScreenScope) map[string]any {
		out, _ := applyScreenContext(tool, json.RawMessage(args), schema, sc, now)
		m := map[string]any{}
		_ = json.Unmarshal(out, &m)
		return m
	}
	if m := run("list_deploys", `{}`, toolScreenScope{Service: "checkout", PageServiceAsked: true}); m["service"] != "checkout" {
		t.Errorf("sayfa servisi konmadı: %v", m)
	}
	if m := run("list_deploys", `{}`, toolScreenScope{Service: "checkout"}); m["service"] != nil {
		t.Errorf("geniş soru daraldı: %v", m)
	}
	sc := toolScreenScope{RangeS: 10800, ScreenWindow: true}
	if m := run("list_deploys", `{"range_s":3600}`, sc); m["range_s"] != float64(10800) {
		t.Errorf("şema varsayılanı ekranı ezdi: %v", m)
	}
	if m := run("list_deploys", `{"range_s":900}`, sc); m["range_s"] != float64(900) {
		t.Errorf("modelin seçtiği süre değişti: %v", m)
	}
	if m := run(mcptools.LFCompareWindowsName, `{"range_s":3600}`, sc); m["range_s"] != float64(3600) {
		t.Errorf("kıyas penceresi değişti: %v", m)
	}
	if !screenWindowHolds(10800, false, "durum ne") || screenWindowHolds(10800, false, "son 1 saatte durum ne") || screenWindowHolds(10800, true, "durum ne") {
		t.Error("pencere sahipliği")
	}
	if scopeWiderThanPage("son deploy ne zaman") || !scopeWiderThanPage("takımımın problemleri") || !scopeWiderThanPage("hangi servisler hata alıyor") {
		t.Error("sayfa genişliği")
	}
}

func TestStateCarriesExceptionAndCriticalStep(t *testing.T) {
	id := strings.Repeat("ab", 16)
	svc, rows := exceptionSampleRows("get_exception_samples", `{"service":"orders","samples":[{"trace_id":"`+id+`","span_name":"save"},{"trace_id":"`+id+`"},{"trace_id":"x"}]}`)
	if svc != "orders" || len(rows) != 1 || rows[0].ID != id || rows[0].Kind != rowKindTrace {
		t.Errorf("%q %+v", svc, rows)
	}
	if svc, _ := exceptionSampleRows("find_traces", `{"service":"orders"}`); svc != "" {
		t.Error("başka araç özne yazmamalı")
	}
	fs := ledgerFacts(mcptools.ExplainTraceName, "", "", `{"count":3,"critical_path":[{"service":"gateway","self_on_path_ms":1},{"service":"payments","name":"settle","self_on_path_ms":1609,"top":true}]}`)
	if len(fs) != 1 || fs[0].Name != "kritik adım: payments settle" || fs[0].Value != 1609 {
		t.Errorf("defter: %+v", fs)
	}
}

func TestGuideResultLinkAndOneProblem(t *testing.T) {
	if l, ok := buildLinkResultLink("product_guide", `{"guide":{"links":[{"label":"x","href":"//evil"},{"label":"Alarmlar","href":"/alerts"}]}}`); !ok || l.Href != "/alerts" {
		t.Errorf("%+v %v", l, ok)
	}
	for q, want := range map[string]bool{"bu problemin nedeni ne": true, "ilk sorunun kök nedeni": true, "açık problemlerin kök nedeni?": false, "bu problemlerin nedeni ne": false} {
		if asksOneProblem(q) != want {
			t.Errorf("%q", q)
		}
	}
}

func TestNextStepsSkipYesterdayCompare(t *testing.T) {
	has := func(cs []chatFollowup) bool {
		for _, c := range cs {
			if c.Kind == nsCompareYesterday {
				return true
			}
		}
		return false
	}
	in := nextStepIn{Called: []string{mcptools.LFServiceHealthName}, Service: "checkout"}
	if !has(nextStepChips(in)) {
		t.Fatal("kıyas çipi bekleniyordu")
	}
	in.Prior = okStepTools([]string{mcptools.LFCompareWindowsName + " · ok · 2 pencere", "x · hata"})
	if len(in.Prior) != 1 || has(nextStepChips(in)) {
		t.Errorf("önceki turda bakılan kıyas yinelendi: %v", in.Prior)
	}
	if nextStepRowOf("get_exception_samples") != nsRowErrors {
		t.Error("istisna aracı satırı")
	}
}

func TestPlainTurkishFormats(t *testing.T) {
	if trThousands(1234567) != "1.234.567" || trThousands(999) != "999" {
		t.Error("binlik")
	}
	if got := fmtRangeTR(1417 * 60); got != "son 23 saat 37 dakika" {
		t.Errorf("süre: %q", got)
	}
	for text, retry := range map[string]bool{"Bunu bilemem, o veriyi okuyamıyorum.": false} {
		if honestInabilityRe.MatchString(text) == retry {
			t.Errorf("dürüst yanıt: %q", text)
		}
	}
	if honestInabilityRe.MatchString("Son bir saatte deploy yok.") {
		t.Error("araçsız iddia dürüst yanıt sanıldı")
	}
}

func TestDataStepAndThanks(t *testing.T) {
	step := func(tool string, ok bool) map[string]any { return map[string]any{"tool": tool, "ok": ok} }
	if dataStep(step("product_guide", true)) || dataStep(step(mcptools.FindTracesName, false)) || !dataStep(step(mcptools.FindTracesName, true)) {
		t.Error("veri adımı ayrımı")
	}
	if normalizeGuidedMsg("tesekkurler") != normalizeGuidedMsg("teşekkürler") {
		t.Errorf("harfsiz teşekkür: %q", normalizeGuidedMsg("tesekkurler"))
	}
}

func TestProblemRuleNameAndByteUnits(t *testing.T) {
	if got := problemRuleNameTR("p99 > 1s sustained 10 min"); got != "p99 > 1s 10 dk boyunca" {
		t.Errorf("kural adı: %q", got)
	}
	if got := problemRuleNameTR("errors over 5 min"); got != "errors 5 dk içinde" {
		t.Errorf("kural adı: %q", got)
	}
	// Araç bayt verir, cevap MB yazar: onluk ve ikilik okuma kanıta uyar, uydurma uymaz.
	run := func(model string) string {
		x := &answerVerifyTurn{loc: time.UTC, catalog: []string{"checkout"}}
		x.addTool("get_pod_health", nil, `{"service":"checkout","mem_bytes":536870912}`)
		x.setAnswer(verifyTierLoop, model)
		o, ok := x.finish()
		if !ok {
			t.Fatal("doğrulama koşmadı")
		}
		return o.Compact
	}
	if a, b := run("checkout 512 MB kullanıyor."), run("checkout 900 MB kullanıyor."); !strings.Contains(a, "number=1/1/0/0") || strings.Contains(b, "number=1/1/0/0") {
		t.Errorf("bayt: doğru %q, yanlış %q", a, b)
	}
}
