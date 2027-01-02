package api

// Elle sınama 2027-01-02, bulgular 20–49 (on üçüncü tur).

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	agentctx "github.com/cilcenk/coremetry/internal/ai/agent/context"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// 20, 21 — "veriden kontrol et" yalnız ölçüm iddiasında.
func TestRecheckChipOnlyForMeasures(t *testing.T) {
	m := seamWithRecheckFollowup(map[string]any{}, []verifyClaim{{Kind: verifyKindTime, Text: "15:48"}, {Kind: verifyKindName, Text: "orders-x"}})
	if m["followups"] != nil {
		t.Fatalf("saat ve ad için çip: %v", m)
	}
	m = seamWithRecheckFollowup(map[string]any{}, []verifyClaim{{Kind: verifyKindTime, Text: "15:48"}, {Kind: verifyKindDuration, Text: "120 ms"}})
	if fu := m["followups"].([]chatFollowup); len(fu) != 1 || strings.Contains(fu[0].Text, "15:48") || !strings.Contains(fu[0].Text, "120 ms") {
		t.Fatalf("%v", m)
	}
	note := seamWithEnforceNote("cevap", []verifyClaim{{Kind: verifyKindName, Text: "orders-x"}})
	if strings.Contains(note, "yeniden sorgulanabilir") || stripEnforceNote(note) != "cevap" {
		t.Fatalf("%q", note)
	}
	if c := verifyNumberClaims("Trace kimliği 32 karakterli olmalı", false); len(c) != 0 {
		t.Fatalf("biçim bilgisi ölçüm sayıldı: %+v", c)
	}
	if c := verifyNumberClaims("son saatte 32 hata", false); len(c) != 1 {
		t.Fatalf("gerçek ölçüm kaçtı: %+v", c)
	}
}

func fleetTurn(q string) *chatStateTurn {
	return &chatStateTurn{st: &chatContextState{}, question: q, svcNames: []string{"atm-service", "loan-service"}}
}

// 22 — filo sorusunda modelin baktığı servis konuşmanın servisi olmaz.
func TestFleetAskDoesNotPinService(t *testing.T) {
	read := func(tn *chatStateTurn, svcs ...string) string {
		for _, s := range svcs {
			tn.noteTool("get_operation_health", json.RawMessage(`{"service":"`+s+`"}`), `{"rows":[]}`, false)
		}
		return tn.st.ctx.Service
	}
	for _, q := range []string{"en çok hata veren 5 endpoint hangisi", "Hangi endpoint'ler kötüleşti?"} {
		if got := read(fleetTurn(q), "atm-service"); got != "" {
			t.Errorf("%q → %q", q, got)
		}
	}
	if got := read(fleetTurn("hatalar neden arttı"), "atm-service"); got != "atm-service" {
		t.Errorf("tek servis okunduğunda konu o servis: %q", got)
	}
	if got := read(fleetTurn("hatalar neden arttı"), "atm-service", "loan-service", "loan-service"); got != "" {
		t.Errorf("iki servis okunduğunda konu tek servis değil: %q", got)
	}
}

// 35 — "evet" modelin gerçekten önerdiği işe gider.
func TestOfferAskKeepsTheProposedWork(t *testing.T) {
	svcs := []string{"archive-service", "checkout"}
	ask := offerAskText("Yavaşlık net.\n\nİstersen o iki sorgunun çalıştığı anların trace'lerine bakıp bloklayıp bloklatmadığını netleştireyim.", svcs)
	if !strings.Contains(ask, "iki sorgunun") {
		t.Fatalf("öneri cümlesi taşınmadı: %q", ask)
	}
	o := &chatOffer{Kind: "traces", Ask: ask}
	if p := offerPrompt(*o); !strings.Contains(p, "iki sorgunun") || offerChipLabelTR(o) != "Evet, önerdiğine bak" {
		t.Fatalf("%q / %q", p, offerChipLabelTR(o))
	}
	for _, plain := range []string{"İstersen checkout loglarına bakayım.", "İstersen son 24 saatin hatalarına da bakabilirim.", "checkout'un yavaş trace'lerini göstereyim mi? İstersen bakayım."} {
		if got := offerAskText(plain, svcs); got != "" {
			t.Errorf("hazır öneri serbest metne döndü: %q → %q", plain, got)
		}
	}
	b, _ := json.Marshal(chatStateWireOf(ChatContext{Service: "checkout", Offer: o}, time.Now(), time.UTC))
	if strings.Contains(string(b), "sorgunun") {
		t.Fatalf("öneri metni istemciye gitti: %s", b)
	}
}

// 25, 45, 36 — filo endpoint ve sunucu soruları ilk turda tek okumayla.
func TestFleetAndHostQuestionsPlanned(t *testing.T) {
	plan := func(q string) fixedQuestion {
		f, _ := fixedQuestionPlan(subjectPrefetchIn{Question: q}, "", 3600)
		return f
	}
	for q, sort := range map[string]string{"en çok hata veren 5 endpoint hangisi": "errors", "Hangi endpoint'ler kötüleşti?": "worsened", "en yavaş endpoint'ler": "p99"} {
		if f := plan(q); f.Tool != opHealthToolName || f.Args["sort"] != sort || !f.Narrate || f.Args["service"] != nil {
			t.Errorf("%q → %+v", q, f)
		}
	}
	if f, _ := fixedQuestionPlan(subjectPrefetchIn{Question: "en yavaş endpoint'ler"}, "orders-api", 3600); f.Args["service"] != "orders-api" {
		t.Errorf("servis sayfasında servis düştü: %+v", f)
	}
	if f := plan("windows sunucuların diski dolmuş mu"); f.Tool != mcptools.ListHostsName || f.Args["os"] != "windows" || f.Args["metric"] != "disk" {
		t.Errorf("sunucu sorusu: %+v", f)
	}
	for _, q := range []string{"takımımın en çok hata veren endpoint'leri", "endpoint nasıl eklenir", "sunucunun sahibi kim", "orders-api'nin en yavaş endpoint'i", "bu endpoint neden yavaş"} {
		if f := plan(q); f.Tool == opHealthToolName || f.Tool == mcptools.ListHostsName {
			t.Errorf("%q filo okumasına gitti: %+v", q, f)
		}
	}
	if l, ok := toolCallLinkTarget(opHealthToolName, toolLinkArgs{}); !ok || l.Href != "/endpoints" {
		t.Errorf("bağlantı %+v %v", l, ok)
	}
}

// 36 — sayfanın üç okuması tek satırda; ölçülmeyen alan boş kalır.
func TestHostFacts(t *testing.T) {
	r := hostFacts(HostList{Hosts: []chstore.HostRow{{Host: "w1", Up: true, HasCPU: true, CPUPct: 12}, {Host: "p1"}}, Gaps: []string{hostsGapMemory}},
		[]HostAttention{{Host: "w1", Kind: "windows", DiskRead: true, TopDisk: "D:", TopDiskPct: 91, Items: []HostAttentionItem{{Kind: "disk_full", Name: "D:", Pct: 91}}}},
		HostKinds{Hosts: []HostKind{{Host: "p1", PodMatches: 1}}}, nil)
	w := r.Hosts[0]
	if len(r.UnreadMetrics) != 1 || r.UnreadMetrics[0] != "memory" {
		t.Errorf("eksik ölçü %v", r.UnreadMetrics)
	}
	if w.OS != "windows" || *w.DiskPct != 91 || w.MemPct != nil || *w.CPUPct != 12 || w.Attention[0] != "disk D: %91 dolu" || !r.Hosts[1].Pod || r.Unread[0] != "bellek" || r.DiskWarnPct != hostDiskWarnPct {
		t.Fatalf("%+v", r)
	}
}

// 32 — okuma yokken iddia taşıyan metin ekrana akmaz; giriş cümlesi akar.
func TestUnreadClaimsAreHeld(t *testing.T) {
	run := func(on bool, parts ...string) string {
		var b strings.Builder
		emit := holdUnreadClaims(func(k string, v any) {
			if k == "delta" {
				m := v.(map[string]any)
				if m["reset"] == true {
					b.Reset()
				}
				b.WriteString(m["text"].(string))
			}
		}, on)
		for _, p := range parts {
			emit("delta", chatDeltaPayload(copilot.TextDelta{Text: p}))
		}
		return b.String()
	}
	if got := run(true, "Buna ", "bakalım. ", "15:", "48'de pod rest", "art oldu. Hikari logları var."); got != "Buna bakalım. " {
		t.Errorf("iddia aktı: %q", got)
	}
	if got := run(true, "Hangi servisi ", "kastediyorsun? ", "Adını yazar mısın? "); got != "Hangi servisi kastediyorsun? Adını yazar mısın? " {
		t.Errorf("soru akmadı: %q", got)
	}
	if got := run(false, "15:48'de restart"); got != "15:48'de restart" {
		t.Errorf("kapı kapalıyken aynen: %q", got)
	}
	if !nothingRead([]string{"resolve_entity"}) || nothingRead([]string{"find_traces"}) {
		t.Error("ad çözümü okuma değildir, trace araması okumadır")
	}
}

// 48 — model tabloyu kendisi yazdıysa satırlar sorulan ölçüye göre dizilir.
func TestRankTableIsResorted(t *testing.T) {
	in := "Sıralama:\n\n| Sıra | Servis | Hata oranı | Hata adedi |\n| --- | --- | ---: | ---: |\n| 1 | a | %2,80 | 1.325 |\n| 2 | b | %1,62 | 168 |\n| 3 | c | %2,53 | 83 |\n| 4 | d | %0,86 | 125 |\n\nson"
	want := strings.Replace(strings.Replace(in, "| 3 | c | %2,53 | 83 |\n| 4 | d | %0,86 | 125 |", "| 3 | d | %0,86 | 125 |\n| 4 | c | %2,53 | 83 |", 1), "", "", 1)
	if got := resortRankTables("en çok hata veren servisler hangileri?", in); got != want {
		t.Fatalf("%s", got)
	}
	if got := resortRankTables("en az hata veren servisler hangileri?", in); got != in {
		t.Fatalf("en az sorusu ters çevrildi: %s", got)
	}
	if got := resortRankTables("servisleri listele", in); got != in {
		t.Fatal("sıralama sorulmadıysa aynen")
	}
}

// 28, 30, 34, 39, 40 — kural yalnız sorunun şekli gerektirince.
func TestQuestionRules(t *testing.T) {
	has := func(q, prev string, r copilot.QuestionRule) bool {
		for _, x := range questionRulesFor(q, prev) {
			if x == r {
				return true
			}
		}
		return false
	}
	for _, c := range []struct {
		q, prev string
		r       copilot.QuestionRule
	}{{"loan-service ile card-service hangisi daha kötü", "", copilot.RuleCompareWords}, {"saçma, bence 200 ms altında", "", copilot.RuleThreshold},
		{"bugün aynı saatte de olur mu", "", copilot.RuleRepeat}, {"peki ikincisi niye öyle", "loan-service gecikmede çok daha kötü", copilot.RuleSlowTrace},
		{"card-service'i kim deploy etti", "", copilot.RuleWhoDeployed}} {
		if !has(c.q, c.prev, c.r) {
			t.Errorf("%q: kural %d yok", c.q, c.r)
		}
	}
	p := v2SubsetPlan(stepInput{V2: &v2LoopPlan{Rules: []copilot.QuestionRule{copilot.RuleWhoDeployed}}}, stepPlan{})
	if !strings.Contains(p.SystemAddendum, "tutulmaz") {
		t.Errorf("kural isteme girmedi: %q", p.SystemAddendum)
	}
	if r := questionRulesFor("checkout nasıl", ""); len(r) != 0 || copilot.QuestionRules(r) != "" {
		t.Errorf("düz soruda kural: %v", r)
	}
	if ms := askedThresholdMs("2 saniyenin üstünde mi"); ms != 2000 {
		t.Errorf("eşik %v", ms)
	}
	if has("hatalar neden arttı", "gecikme", copilot.RuleSlowTrace) {
		t.Error("hata sorusunda yavaş trace kuralı")
	}
}

// Araçlar yalnız okuma sorunun tamamını karşılıyorsa kapanır.
func TestNarrateOnlyWhenTheReadCoversTheQuestion(t *testing.T) {
	plan := func(q string) (fixedQuestion, bool) {
		return fixedQuestionPlan(subjectPrefetchIn{Question: q, Team: "team-orion", Env: "prod"}, "", 3600)
	}
	for _, q := range []string{
		// sunucu
		"sunuculardaki cpu artışı neden oldu", "cpu'su yüksek sunucularda hangi uygulamalar çalışıyor", "host bazında cpu grafiği çiz", "sunucu başına kaç cpu var",
		"oracle veritabanı sunucusunun cpu'su dolu olduğu için mi sorgular yavaş", "sunucuların cpu'su dün aynı saatte de yüksek miydi, tekrar eder mi",
		// endpoint
		"en yavaş endpointi kim çağırıyor", "en yavaş endpointlerin veritabanı sorguları neler", "en yavaş endpointin kodunu incele", "kötüleşen endpointlerin pod'larında bellek yüksek mi",
		"dün en çok hata veren endpointlerle bugünküleri karşılaştır", "gRPC servislerinde en yavaş endpointler", "prod'da en çok hata veren endpointler hangileri",
		// daraltan söz
		"test ortamındaki en yavaş servisler", "çözülen problemlerin kök nedeni ne", "kritik problemlerin nedeni", "dünkü problemlerin nedeni", "takımımın çözülen problemleri",
		"en yavaş kafka servisleri", "en yavaş batch servisler", "ödeme alanındaki en sorunlu servisler hangileri",
	} {
		if f, _ := plan(q); f.Narrate {
			t.Errorf("%q: araçlar kapandı: %+v", q, f)
		}
	}
	for _, q := range []string{"Açık problemlerin kök nedeni?", "Takımımın servisleri nasıl?", "Takımımın açık problemleri?", "Takımımın exception'ları?", "Takımımın en hatalı servisleri?",
		"team-orion takımının en çok hata veren servisleri hangileri?", "Şu an en sorunlu servisler hangileri?", "en çok hata veren servisler hangileri?", "En yavaş servisler?",
		"prod ortamındaki en yavaş servisler", "Hangi endpoint'ler kötüleşti?", "son 3 saatte en yavaş endpoint'ler", "windows sunucuların diski dolmuş mu", "belleği yüksek sunucular hangileri"} {
		if f, ok := plan(q); !ok || !f.Narrate {
			t.Errorf("%q: hazır soru önden okunup anlatılmalı: %+v", q, f)
		}
	}
	if f, _ := plan("en yavaş servisler"); f.Args["env"] != "prod" {
		t.Errorf("ortam okumaya geçmeli: %+v", f.Args)
	}
	for _, q := range []string{"en az hata veren servisler hangileri?", "en az hata veren 5 endpoint hangisi?", "en az yavaş endpoint", "takımımın en az hata veren servisleri"} {
		if f, ok := plan(q); ok {
			t.Errorf("%q: azalan sıra okundu: %+v", q, f)
		}
	}
}

func TestTraceConceptQuestionIsNotAList(t *testing.T) {
	p := &agentctx.PageContext{Page: "traces"}
	for q, want := range map[string]bool{"trace nedir": false, "trace örnekleme oranı kaç": false, "trace'ler neden gecikmeli geliyor": false,
		"en yavaş trace'ler": true, "bu penceredeki yavaş trace'lerin ortak noktası ne?": true, "en yavaş trace nedir": true} {
		if _, ok := tracesPagePlan(p, q, 3600); ok != want {
			t.Errorf("%q: okuma %v", q, ok)
		}
	}
}
