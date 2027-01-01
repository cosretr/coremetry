package api

// chat_slots_test.go — sorudan yuva çıkarma, pod yuvasının devralınması,
// eksik argümanı kapsamdan doldurma ve argFill=off'ta eski davranış.
// Servis / pod adları uydurmadır.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	agentctx "github.com/cilcenk/coremetry/internal/ai/agent/context"
	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/cosrelearn"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func setArgFill(t *testing.T, v string) {
	t.Helper()
	prev := chstore.CurrentCosreConversation()
	c := prev
	c.ArgFill = v
	chstore.SetCosreConversation(c)
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
}

const slotTestPod = "kasa-api-7d9f8-x2k4p"

func podPage(page, svc string) *agentctx.PageContext {
	return &agentctx.PageContext{Page: page, Pod: slotTestPod, Service: svc}
}

// slotCase — ölçüm tablosunun satırı: soru (+ ekran) → beklenen skill'ler
// (seçimin alt kümesi olmalı) ve beklenen yuvalar (tam eşit).
type slotCase struct {
	q      string
	page   *agentctx.PageContext
	skills []string
	want   chatSlots
	pod    string
	// Dilim 8 (bağlam; slotTestNow sabit saatinde, argFill açık):
	// win — sorudan çözülen pencere etiketi ("" = denetlenmez; olumsuz
	// tarih satırında boş olmalı); qpod — sorudan entity'yle doğrulanan pod;
	// prev — önceki asistan cevabı, offer — q kabulüyle yürüyen öneri türü.
	win   string
	qpod  string
	prev  string
	offer string
	// neg — olumsuz satırın parçası: "tarih" | "pod" | "öneri".
	neg string
}

var slotDetailCases = []slotCase{
	{q: "kasa-api 5xx dönen istekleri göster", skills: []string{mcptools.SkillTraces}, want: chatSlots{HTTPStatus: "5xx"}},
	{q: "sepet-svc'de 404 dönen istekler hangi endpoint'te", skills: []string{mcptools.SkillTraces}, want: chatSlots{HTTPStatus: "404"}},
	{q: "odeme-gw 500 hatası veren trace'ler", skills: []string{mcptools.SkillTraces}, want: chatSlots{HTTPStatus: "500"}},
	{q: "show me 503 responses for kasa-api", skills: []string{mcptools.SkillTraces}, want: chatSlots{HTTPStatus: "503"}},
	{q: "kasa-api son 1 saatte HTTP 502 alan istekler", skills: []string{mcptools.SkillTraces}, want: chatSlots{HTTPStatus: "502"}},
	{q: "status 429 olan çağrılar", skills: []string{mcptools.SkillTraces}, want: chatSlots{HTTPStatus: "429"}},
	{q: "odeme-gw 504 gateway timeout veren istekler", skills: []string{mcptools.SkillTraces}, want: chatSlots{HTTPStatus: "504"}},
	{q: "returning 404 for odeme-gw?", skills: []string{mcptools.SkillTraces}, want: chatSlots{HTTPStatus: "404"}},
	{q: "4xx oranı kasa-api", skills: []string{mcptools.SkillTraces}, want: chatSlots{HTTPStatus: "4xx"}},
	{q: "kasa-api'de ilk hata ne zaman görüldü", skills: []string{mcptools.SkillLogs}, want: chatSlots{Order: "oldest", Severity: "error"}},
	{q: "sepet-svc loglarında ilk hata", skills: []string{mcptools.SkillLogs}, want: chatSlots{Order: "oldest", Severity: "error"}},
	{q: "when was the first error in odeme-gw logs", skills: []string{mcptools.SkillLogs}, want: chatSlots{Order: "oldest", Severity: "error"}},
	{q: "en eski log satırı hangisi", skills: []string{mcptools.SkillLogs}, want: chatSlots{Order: "oldest"}},
	{q: "earliest warning in sepet-svc logs", skills: []string{mcptools.SkillLogs}, want: chatSlots{Order: "oldest", Severity: "warn"}},
	{q: `kasa-api'de "NullPointerException" ilk ne zaman çıktı`, skills: []string{mcptools.SkillLogs}, want: chatSlots{Order: "oldest", Text: "NullPointerException"}},
	{q: `kasa-api loglarında "connection reset" geçen satırlar`, skills: []string{mcptools.SkillLogs}, want: chatSlots{Text: "connection reset"}},
	{q: "odeme-gw logs containing “insufficient funds”", skills: []string{mcptools.SkillLogs}, want: chatSlots{Text: "insufficient funds"}},
	{q: "sepet-svc uyarı logları", skills: []string{mcptools.SkillLogs}, want: chatSlots{Severity: "warn"}},
	{q: "kasa-api warn logs since morning", skills: []string{mcptools.SkillLogs}, want: chatSlots{Severity: "warn"}},
	{q: "kasa-api error logları", skills: []string{mcptools.SkillLogs}, want: chatSlots{Severity: "error"}},
	{q: "odeme-gw bağlantı havuzu doldu mu", skills: []string{mcptools.SkillMetrics}, want: chatSlots{Family: "db_pool"}},
	{q: "sepet-svc datasource kullanımı", skills: []string{mcptools.SkillMetrics}, want: chatSlots{Family: "db_pool"}},
	{q: "kasa-api hikari active connections", skills: []string{mcptools.SkillMetrics}, want: chatSlots{Family: "db_pool"}},
	{q: "connection pool exhausted on kasa-api?", skills: []string{mcptools.SkillMetrics}, want: chatSlots{Family: "db_pool"}},
	{q: "odeme-gw thread sayısı arttı mı", skills: []string{mcptools.SkillMetrics}, want: chatSlots{Family: "jvm_threads"}},
	{q: "how many threads does sepet-svc use", skills: []string{mcptools.SkillMetrics}, want: chatSlots{Family: "jvm_threads"}},
	{q: "hangi pod en çok 500 hatası veriyor", skills: []string{mcptools.SkillMetrics, mcptools.SkillTraces}, want: chatSlots{HTTPStatus: "500"}},
	{q: "kasa-api http 500 dönen çağrılar ve ilk hata logu", skills: []string{mcptools.SkillTraces, mcptools.SkillLogs}, want: chatSlots{HTTPStatus: "500", Order: "oldest", Severity: "error"}},
	{q: "bu pod'un logları", page: podPage("pod", ""), skills: []string{mcptools.SkillLogs}, pod: slotTestPod},
	{q: "hata var mı", page: podPage("entity", "kasa-api"), skills: []string{mcptools.SkillHealth}, pod: slotTestPod},
	{q: "son 5xx'ler", page: podPage("pod", "kasa-api"), skills: []string{mcptools.SkillTraces}, want: chatSlots{HTTPStatus: "5xx"}, pod: slotTestPod},
	{q: "thread durumu nasıl", page: podPage("entity", ""), skills: []string{mcptools.SkillMetrics}, want: chatSlots{Family: "jvm_threads"}, pod: slotTestPod},
	{q: "which pod has the most pool waits", skills: []string{mcptools.SkillMetrics}, want: chatSlots{Family: "db_pool"}},
	// dilim 8 — göreli tarih (slotTestNow: perşembe 03.12.2026 15:30, UTC+3)
	{q: "dün gece kasa-api'de hata var mıydı", win: "dün gece (22:00–06:00)"},
	{q: "bu sabah sepet-svc yavaş mıydı", win: "bu sabah (06:00–12:00)"},
	{q: "odeme-gw son 2 saatte ne oldu", win: "son 2 saat"},
	{q: "saat 14 ile 16 arası kasa-api", win: "03/12 perşembe 14:00–15:30"},
	{q: "geçen hafta sepet-svc'de deploy var mıydı", win: "geçen hafta"},
	{q: "geçen salı odeme-gw'de sorun var mıydı", win: "geçen salı (01.12)"},
	{q: "3 gün önce kasa-api nasıldı", win: "3 gün önce (30.11)"},
	{q: "geçen hafta sonu sepet-svc trafiği", win: "geçen hafta sonu (28.11–29.11)"},
	{q: "hafta sonu kasa-api'de bir şey oldu mu", win: "hafta sonu (28.11–29.11)"},
	{q: "önceki gün odeme-gw yavaş mıydı", win: "önceki gün (01.12)"},
	{q: "2 gün önce sabah kasa-api", win: "2 gün önce sabah (01.12 06:00–12:00)"},
	{q: "geçen cuma akşam sepet-svc", win: "geçen cuma akşam (27.11 18:00–00:00)"},
	{q: "geçen pazartesi kasa-api deploy'u", win: "geçen pazartesi (30.11)"},
	{q: "iki gün önceki odeme-gw hataları", win: "2 gün önce (01.12)"},
	// dilim 8 — sorudan pod (uydurma entity kaydı slotTestEntityPods)
	{q: "kasa-api-7d9f8-x2k4p pod'unda ne oluyor", qpod: "kasa-api-7d9f8-x2k4p"},
	{q: "sepet-svc-5c6b7d8f9-q2w4z yavaş mı", qpod: "sepet-svc-5c6b7d8f9-q2w4z"},
	{q: "odeme-gw-0 pod'u neden yeniden başladı", qpod: "odeme-gw-0"},
	{q: "log-ajani-b7x2q pod'unun durumu", qpod: "log-ajani-b7x2q"},
	{q: "KASA-API-7D9F8-X2K4P nasıl", qpod: "kasa-api-7d9f8-x2k4p"},
	{q: "son durum ne, kasa-api-7d9f8-x2k4p.", qpod: "kasa-api-7d9f8-x2k4p"},
	{q: "show pod sepet-svc-5c6b7d8f9-q2w4z", qpod: "sepet-svc-5c6b7d8f9-q2w4z"},
	{q: "sepet-svc-5c6b7d8f9-q2w4z'de bellek ne durumda", qpod: "sepet-svc-5c6b7d8f9-q2w4z"},
	// dilim 8 — soru biçimli öneri + kısa onay
	{q: "evet", prev: "sepet-svc'de son 1 saatte timeout yok; servis istek alıyor. Son 24 saate bakayım mı?", offer: offerKindWindow},
	{q: "olur", prev: "Bu pencerede bir deploy var: 14:40. O sürümün farkına bakayım mı?", offer: "deploys"},
	{q: "bak", prev: "Hata oranı %1,1. Hata loglarına bakayım mı?", offer: "logs"},
	{q: "tamam", prev: "CPU normal. Pod'ların durumuna bakalım mı?", offer: "pods"},
	{q: "evet", prev: "p95 2.840 ms. Yavaş trace'lere de bakmamı ister misin?", offer: "traces"},
	{q: "evet lütfen", prev: "Exception'lara bakmamı ister misiniz?", offer: "errors"},
	{q: "evet göster", prev: "Deploy geçmişini göstereyim mi?", offer: "deploys"},
	{q: "olur", prev: "Son 1 saatte kayıt yok. Son 7 güne genişleteyim mi?", offer: offerKindWindow},
	{q: "evet", prev: "Deploy yok.\n\nİstersen loglarına bakayım.", offer: "logs"},
}

// slotNegativeCases — yuva ÇIKMAMASI gereken sorular (sayı, süre, adet,
// metinde pod adı, tek tırnak, pod sayfası olmayan ekran).
var slotNegativeCases = []slotCase{
	{q: "kasa-api p99 500 ms üstünde mi"},
	{q: "son 500 satırı göster"},
	{q: "500 trace getir"},
	{q: "sepet-svc'de 500 istek var mı"},
	{q: "son 1 saatte 404 kayıt"},
	{q: "en yavaş 500 span"},
	{q: "limit 400 olsun"},
	{q: "2500 rps üstünde mi"},
	{q: "port 5000 açık mı"},
	{q: "500 hata var mı"},
	{q: "odeme-gw'de 500 hatalı istek"},
	{q: "kasa-api hata oranı nedir"},
	{q: "ilk 10 trace"},
	{q: "first, list the services"},
	{q: "kasa-api-7d9f8-x2k4p pod'unun logları"},
	{q: "kasa-api'nin 'timeout' logları", want: chatSlots{}},
	{q: "bu servisin durumu", page: &agentctx.PageContext{Page: "service", Service: "kasa-api", Pod: slotTestPod}},
	{q: "sürüm 4.0.1 ne zaman çıktı"},
	{q: "kasa-api 450 ms gecikme"},
	{q: "about 500 errors yesterday"},
	// dilim 8 — göreli tarih yanlış pozitifleri: pencere çıkmaz
	{q: "dünya-api servisinin logları", neg: "tarih"},
	{q: "loglarda dün kelimesi geçen satırlar", neg: "tarih"},
	{q: "geçenlerde bir sorun vardı", neg: "tarih"},
	{q: "bir ara yavaşlamıştı", neg: "tarih"},
	{q: "birkaç gün önce deploy oldu mu", neg: "tarih"},
	{q: "bir önceki gün ile kıyasla", neg: "tarih"},
	{q: "salı-api servisinin logları", neg: "tarih"},
	{q: "geçen pazarlama kampanyasında trafik", neg: "tarih"},
	// dilim 8 — pod'a benzeyen ama entity'de olmayan / belirsiz adlar
	{q: "kasa-api-6f5d4-b8n9m pod'unun logları", neg: "pod"},
	{q: "odeme-gw-2 sürümü", neg: "pod"},
	{q: "odeme-gw-0 sürümü", neg: "pod"},
	{q: "sepet-svc logları", neg: "pod"},
	{q: "kasa-api-7d9f8-x2k4p ile sepet-svc-5c6b7d8f9-q2w4z karşılaştır", neg: "pod"},
	{q: "pod 2026-12-01 tarihinde", neg: "pod"},
	{q: "build-4711 nerede", neg: "pod"},
	{q: "trace 4bf92f3577b34da6a3ce929d0e0e4736", neg: "pod"},
	// dilim 8 — öneri olmayan soru cümlesine "evet"
	{q: "evet", prev: "Hata oranı %2. Bu beklenen bir değer mi?", neg: "öneri"},
	{q: "evet", prev: "İki aday var: sepet-svc mi, sepet namespace'inin tamamı mı?", neg: "öneri"},
	{q: "evet", prev: "Loglara mı trace'lere mi bakayım?", neg: "öneri"},
	{q: "evet ama sadece hataları", prev: "Son 24 saate bakayım mı?", neg: "öneri"},
	{q: "tamam", prev: "Loglarda hata yok.", neg: "öneri"},
	{q: "evet", prev: "Deploy'dan sonra mı başladı, hatırlıyor musun?", neg: "öneri"},
	{q: "olur", prev: "Servis adını yazar mısın?", neg: "öneri"},
	{q: "evet", prev: "İstersen bana servis adını yaz.", neg: "öneri"},
}

// Dilim 8 sabitleri: sabit saat (gerçek saate bağlı test yok), uydurma
// servis kataloğu ve entity kaydı (pod → sahibi servis; "" = sahipsiz).
var (
	slotTestLoc      = time.FixedZone("UTC+3", 3*3600)
	slotTestNow      = time.Date(2026, 12, 3, 15, 30, 0, 0, slotTestLoc) // perşembe
	slotTestServices = []string{"kasa-api", "sepet-svc", "odeme-gw"}
	slotTestEntity   = map[string]string{
		"kasa-api-7d9f8-x2k4p":      "kasa-api",
		"sepet-svc-5c6b7d8f9-q2w4z": "sepet-svc",
		"odeme-gw-0":                "odeme-gw",
		"log-ajani-b7x2q":           "",
	}
)

func slotTestVerify(pod string) (bool, string) {
	svc, ok := slotTestEntity[pod]
	return ok, svc
}

// slotContextOf — dilim 8'in üç parçası bir satır için: pencere etiketi,
// doğrulanmış soru pod'u ve kabul edilen öneri türü. ext=false bu dilimden
// önceki davranıştır (pod çıkarılmaz; eski pencere ve öneri algılayıcısı).
func slotContextOf(c slotCase, ext bool) (win, qpod, offer string) {
	in := stateResolveIn{Question: c.q, Now: slotTestNow, Loc: slotTestLoc, Services: slotTestServices, ArgFill: ext}
	if ext {
		if cand := questionPodCandidate(c.q, slotTestServices); cand != "" {
			if ok, owner := slotTestVerify(cand); ok {
				in.AskedPod, in.AskedPodService = cand, owner
			}
		}
	}
	r := resolveChatState(in)
	if r.WindowSet {
		win = r.Next.WinLabel
	}
	if r.PodSet {
		qpod = r.Next.Pod
	}
	if c.prev != "" {
		o := detectOffer(c.prev, "sepet-svc", slotTestNow.Add(-time.Minute), ext)
		in = stateResolveIn{Question: c.q, Now: slotTestNow, Loc: slotTestLoc, Services: slotTestServices, ArgFill: ext, HasPrior: true,
			Prev: ChatContext{Service: "sepet-svc", Offer: o, UpdatedAt: slotTestNow.Add(-time.Minute).UnixNano()}}
		if r := resolveChatState(in); r.Offer != nil {
			offer = r.Offer.Kind
		}
	}
	return win, qpod, offer
}

func TestExtractChatSlotsTable(t *testing.T) {
	for _, c := range append(append([]slotCase(nil), slotDetailCases...), slotNegativeCases...) {
		if got := extractChatSlots(c.q); got != c.want {
			t.Errorf("%q → %+v, beklenen %+v", c.q, got, c.want)
		}
		if pod, _ := pagePod(c.page, nil); pod != c.pod {
			t.Errorf("%q: pod %q, beklenen %q", c.q, pod, c.pod)
		}
	}
}

// slotPart — ölçüm satırının parçası (dilim 8 kırılımı).
func slotPart(c slotCase) string {
	switch {
	case c.win != "":
		return "tarih"
	case c.qpod != "":
		return "pod"
	case c.prev != "":
		return "öneri"
	}
	return "niyet"
}

// TestSlotOfflineMeasurement — ölçüm: önce (yuva sinyali ve çıkarıcı yok;
// dilim 8 parçaları için o dilimden önceki çözücü) / sonra isabetleri. Skill
// isabeti: beklenen küme seçimin alt kümesi. Yuva isabeti: niyet yuvaları +
// ekran pod'u + (dilim 8) pencere, sorudan pod, kabul edilen öneri tam eşit.
// Pinli, parça kırılımı dahil.
func TestSlotOfflineMeasurement(t *testing.T) {
	type score struct{ skills, slots, both int }
	parts := map[string]*[3]int{} // parça → {satır, önce yuva, sonra yuva}
	measure := func(after bool) (score, []string) {
		var s score
		var miss []string
		for _, c := range slotDetailCases {
			var cues map[string][]string
			got, pod := chatSlots{}, ""
			if after {
				cues = skillCueStemsSlots
				got = extractChatSlots(c.q)
				pod, _ = pagePod(c.page, nil)
			}
			win, qpod, offer := slotContextOf(c, after)
			sel := rankChatSkillsWith(skillSelectIn{Question: c.q, Page: c.page}, cues)
			skOK := true
			for _, w := range c.skills {
				skOK = skOK && containsStr(sel, w)
			}
			slOK := got == c.want && pod == c.pod && (c.win == "" || win == c.win) && qpod == c.qpod && offer == c.offer
			if skOK {
				s.skills++
			}
			if slOK {
				s.slots++
			}
			p := parts[slotPart(c)]
			if p == nil {
				p = &[3]int{}
				parts[slotPart(c)] = p
			}
			if !after {
				p[0]++
			}
			if slOK && after {
				p[2]++
			} else if slOK {
				p[1]++
			}
			if skOK && slOK {
				s.both++
			} else if after {
				miss = append(miss, fmt.Sprintf("%q sel=%v slots=%+v pod=%q win=%q qpod=%q offer=%q", c.q, sel, got, pod, win, qpod, offer))
			}
		}
		return s, miss
	}
	before, _ := measure(false)
	after, miss := measure(true)
	n := len(slotDetailCases)
	t.Logf("\nyuva ölçümü (%d detay sorusu):\n  önce:  skill %d/%d · yuva %d/%d · ikisi %d/%d\n  sonra: skill %d/%d · yuva %d/%d · ikisi %d/%d\nıskalar:\n  %s",
		n, before.skills, n, before.slots, n, before.both, n, after.skills, n, after.slots, n, after.both, n, strings.Join(miss, "\n  "))
	if n < 30 {
		t.Fatalf("en az 30 detay sorusu gerekli: %d", n)
	}
	var br []string
	for _, k := range []string{"niyet", "tarih", "pod", "öneri"} {
		p := parts[k]
		br = append(br, fmt.Sprintf("%s %d satır: önce %d → sonra %d", k, p[0], p[1], p[2]))
	}
	t.Logf("parça kırılımı (yuva isabeti): %s", strings.Join(br, " · "))
	if got, want := strings.Join(br, " · "), "niyet 33 satır: önce 0 → sonra 33 · tarih 14 satır: önce 4 → sonra 14 · pod 8 satır: önce 0 → sonra 8 · öneri 9 satır: önce 1 → sonra 9"; got != want {
		t.Errorf("parça kırılımı pinden kaydı:\n got %s\nwant %s", got, want)
	}
	// önce: 20 niyet satırının skill isabeti + dilim 8'in skill beklentisiz 31 satırı.
	if want := (score{skills: 51, slots: 5, both: 5}); before != want { // 2027-01-02: 6 → 5, saat etiketi gün adı taşır
		t.Errorf("önce ölçümü pinden kaydı: %+v (pin %+v)", before, want)
	}
	if want := (score{skills: n, slots: n, both: n}); after != want {
		t.Errorf("sonra ölçümü pinden kaydı: %+v (pin %+v)", after, want)
	}
}

// Yanlış pozitif: yuvasız soruda öneri satırı yazılmaz, skill eklenmez.
func TestSlotNegativesAddNothing(t *testing.T) {
	has := func(string, string, string) bool { return true }
	for _, c := range slotNegativeCases {
		if line := chatSlotLineTR(extractChatSlots(c.q), has); line != "" {
			t.Errorf("%q: öneri satırı yazılmamalı: %s", c.q, line)
		}
		before := rankChatSkillsWith(skillSelectIn{Question: c.q, Page: c.page}, nil)
		after := rankChatSkillsWith(skillSelectIn{Question: c.q, Page: c.page}, skillCueStemsSlots)
		if strings.Join(before, "+") != strings.Join(after, "+") {
			t.Errorf("%q: yuva tablosu skill eklememeli: %v → %v", c.q, before, after)
		}
		// dilim 8 — argFill açıkken bile parçasının yuvası çıkmaz.
		win, qpod, offer := slotContextOf(c, true)
		switch {
		case c.neg == "tarih" && win != "":
			t.Errorf("%q: pencere çıkmamalı: %q", c.q, win)
		case c.neg == "pod" && qpod != "":
			t.Errorf("%q: pod yuvası çıkmamalı: %q", c.q, qpod)
		case c.neg == "öneri" && offer != "":
			t.Errorf("%q: öneri yürümemeli: %q", c.q, offer)
		}
	}
}

func queryToolSchemas(t *testing.T) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, tl := range mcptools.V2ToolList(tfuAllDeps(), "full") {
		if argFillTools[tl.Name] {
			out[tl.Name] = tl.InputSchema
		}
	}
	for n := range argFillTools {
		if out[n] == nil {
			t.Fatalf("%s şeması yok", n)
		}
	}
	return out
}

func TestChatSlotLineUsesSchema(t *testing.T) {
	has := schemaHasFn(queryToolSchemas(t))
	got := chatSlotLineTR(chatSlots{HTTPStatus: "5xx", Order: "oldest", Severity: "error", Text: "connection reset", Family: "db_pool"}, has)
	for _, w := range []string{"öneri", "query_traces http_status=5xx", `query_logs severity=error order=oldest text="connection reset"`} {
		if !strings.Contains(got, w) {
			t.Errorf("satırda %q yok: %s", w, got)
		}
	}
	// query_metrics family enum'unda db_pool yoksa öneri yazılmaz (şemadan).
	if strings.Contains(got, "family=db_pool") != has("query_metrics", "family", "db_pool") {
		t.Errorf("aile önerisi şemaya uymuyor: %s", got)
	}
	if chatSlotLineTR(chatSlots{Family: "yok_boyle"}, has) != "" {
		t.Error("enum dışı değer önerilmez")
	}
}

func TestApplyScreenContextPodFill(t *testing.T) {
	sch := queryToolSchemas(t)
	now := time.Now()
	sc := toolScreenScope{ArgFill: true, Pod: slotTestPod, PodService: "kasa-api"}
	args := func(tool, in string) map[string]any {
		out, _ := applyScreenContext(tool, json.RawMessage(in), sch[tool], sc, now)
		m := map[string]any{}
		_ = json.Unmarshal(out, &m)
		return m
	}
	if m := args("query_logs", `{"service":"kasa-api"}`); m["pod"] != slotTestPod {
		t.Errorf("query_logs: pod doldurulmalı: %v", m)
	}
	if m := args("query_logs", `{}`); m["pod"] != slotTestPod {
		t.Errorf("servissiz query_logs: pod doldurulmalı: %v", m)
	}
	if m := args("query_traces", `{"service":"kasa-api","pod":"baska-pod"}`); m["pod"] != "baska-pod" {
		t.Errorf("modelin pod'u ezilmemeli: %v", m)
	}
	if m := args("query_traces", `{"service":"sepet-svc"}`); m["pod"] != nil {
		t.Errorf("model başka servis verdi: pod doldurulmamalı: %v", m)
	}
	if m := args("query_logs", `{"trace_id":"4bf92f3577b34da6a3ce929d0e0e4736"}`); m["pod"] != nil {
		t.Errorf("trace_id taşıyan çağrıya pod eklenmez: %v", m)
	}
	_, hasPod := sch["query_metrics"]["properties"].(map[string]any)["pod"]
	if m := args("query_metrics", `{"service":"kasa-api"}`); (m["pod"] != nil) != hasPod {
		t.Errorf("query_metrics: pod yalnız şemada varsa (şemada=%v): %v", hasPod, m)
	}
	// Kapsam dışı araç: şemasında pod olsa da doldurulmaz.
	fake := map[string]any{"properties": map[string]any{"pod": map[string]any{"type": "string"}}}
	if out, a := applyScreenContext("get_pod_health", json.RawMessage(`{}`), fake, sc, now); a.Pod != "" || strings.Contains(string(out), slotTestPod) {
		t.Errorf("argFillTools dışı araç doldurulmamalı: %s", out)
	}
	// Pod'un servisi bilinmiyor: servis yazan çağrıya doldurulmaz.
	sc.PodService = ""
	if m := args("query_logs", `{"service":"kasa-api"}`); m["pod"] != nil {
		t.Errorf("servisi bilinmeyen pod, servisli çağrıya eklenmez: %v", m)
	}
}

func TestPodFillAllowed(t *testing.T) {
	for _, c := range []struct {
		model, final, pod string
		want              bool
	}{
		{"", "", "", true}, {"", "", "a", true}, {"", "a", "a", true}, {"", "A", "a", true},
		{"", "b", "a", false}, {"", "a", "", false}, {"a", "a", "a", true}, {"b", "b", "a", false}, {"a", "a", "", false},
	} {
		if got := podFillAllowed(c.model, c.final, c.pod); got != c.want {
			t.Errorf("%+v → %v", c, got)
		}
	}
}

func TestAnnotateArgFill(t *testing.T) {
	in := `{"tool":"query_logs","ok":true,"request":{"service":"kasa-api"},"data":[1]}`
	got := annotateArgFill("query_logs", in, mcptools.ScopeApplied{Pod: slotTestPod, Env: "prod"}, "")
	want := `{"tool":"query_logs","ok":true,"warnings":["pod kapsamdan dolduruldu: ` + slotTestPod + `","env kapsamdan dolduruldu: prod"],"request":{"service":"kasa-api"},"data":[1]}`
	if got != want {
		t.Fatalf("\n got %s\nwant %s", got, want)
	}
	in2 := `{"tool":"query_traces","ok":true,"warnings":["önceki"],"request":{}}`
	if got := annotateArgFill("query_traces", in2, mcptools.ScopeApplied{Service: "kasa-api"}, ""); got != `{"tool":"query_traces","ok":true,"warnings":["önceki","service kapsamdan dolduruldu: kasa-api"],"request":{}}` {
		t.Fatalf("var olan warnings'e eklenmeli: %s", got)
	}
	for _, c := range []struct{ tool, content string }{
		{"query_logs", "düz metin"}, {"get_trace", in}, {"query_logs", `{"a":`},
	} {
		if got := annotateArgFill(c.tool, c.content, mcptools.ScopeApplied{Pod: "x"}, ""); got != c.content {
			t.Errorf("%s %q aynen kalmalı: %s", c.tool, c.content, got)
		}
	}
	if got := annotateArgFill("query_logs", in, mcptools.ScopeApplied{}, "geçen salı (01.12)"); got != in {
		t.Error("doldurma yokken aynen")
	}
	// dilim 8 — sorudan çözülen pencere argümana kondu: warnings'te "window".
	if got := annotateArgFill("query_logs", in, mcptools.ScopeApplied{RangeS: 86400}, "geçen salı (01.12)"); !strings.Contains(got, `"window kapsamdan dolduruldu: geçen salı (01.12)"`) {
		t.Errorf("pencere doldurması görünmeli: %s", got)
	}
	if got := annotateArgFill("query_logs", in, mcptools.ScopeApplied{RangeS: 86400}, ""); got != in {
		t.Error("ekran penceresi (sorudan değil) dilim 8 notu almaz")
	}
}

func TestNoteArgFillsRecordsLoopStop(t *testing.T) {
	x := &chatExchange{}
	x.noteArgFills("query_logs", mcptools.ScopeApplied{Pod: "p", Service: "s"}, "")
	x.noteArgFills("query_traces", mcptools.ScopeApplied{Env: "prod", RangeS: 86400}, "geçen salı (01.12)")
	x.noteArgFills("get_trace", mcptools.ScopeApplied{Pod: "p"}, "")
	if x.loopShape.Fills != "env+pod+service+window" {
		t.Fatalf("fills: %q", x.loopShape.Fills)
	}
	d := cosrelearn.LoopStopDetail(x.loopShape)
	if !strings.Contains(d, " fills=pod+service+env+window") {
		t.Fatalf("künye: %s", d)
	}
	if cosrelearn.ParseLoopStopDetail(d).Fills != "pod+service+env+window" {
		t.Fatalf("ayrıştırma: %s", d)
	}
	if strings.Contains(cosrelearn.LoopStopDetail(cosrelearn.LoopShape{}), "fills") {
		t.Error("doldurma yokken anahtar yazılmaz")
	}
}

func TestResolvePodSlot(t *testing.T) {
	now := time.Now()
	svcs := []string{"kasa-api", "sepet-svc"}
	base := stateResolveIn{Now: now, Services: svcs, ArgFill: true}
	// Ekran pod'u yazılır, servisi taşınır.
	in := base
	in.Question, in.PagePod, in.PagePodService = "bu pod'un logları", slotTestPod, "kasa-api"
	r := resolveChatState(in)
	if !r.PodSet || r.Next.Pod != slotTestPod || r.Next.PodService != "kasa-api" {
		t.Fatalf("ekran pod'u: %+v", r)
	}
	prev := r.Next
	prev.Service = "kasa-api"
	// Devam sorusu devralır.
	in = base
	in.Question, in.Prev, in.HasPrior = "peki hatalar?", prev, true
	if r := resolveChatState(in); !r.InheritPod || r.Next.Pod != slotTestPod {
		t.Fatalf("devam sorusu pod'u devralmalı: %+v", r)
	}
	// Servis değişince düşer.
	in.Question = "sepet-svc loglarına bak"
	if r := resolveChatState(in); r.InheritPod || r.Next.Pod != "" || r.Next.PodService != "" {
		t.Fatalf("servis değişti: pod düşmeli: %+v", r.Next)
	}
	// Filo sorusu devralmaz.
	in.Question = "tüm servislerde hata var mı"
	if r := resolveChatState(in); r.InheritPod || r.Next.Pod != "" {
		t.Fatalf("filo sorusu: pod düşmeli: %+v", r.Next)
	}
	// Ekranda pod var ama soru BAŞKA servisi açıkça anıyor: ekran pod'u yazılmaz.
	in = base
	in.Question, in.PagePod, in.PagePodService = "sepet-svc loglarına bak", slotTestPod, "kasa-api"
	if r := resolveChatState(in); r.PodSet || r.Next.Pod != "" {
		t.Fatalf("başka servis: ekran pod'u yazılmamalı: %+v", r.Next)
	}
	// Ekran pod'unun servisi bilinmiyor + açık servis: yazılmaz.
	in.PagePodService = ""
	in.Question = "kasa-api loglarına bak"
	if r := resolveChatState(in); r.PodSet {
		t.Fatal("servisi bilinmeyen ekran pod'u açık servisle bağlanmaz")
	}
}

// argFill=off: çözücü girdi aynıyken (ArgFill=false) ekran pod'u hiçbir şey
// değiştirmez; durum JSON'u ve araç argümanı bugünküyle aynı; kapı kapalı.
func TestArgFillOffByteIdentical(t *testing.T) {
	now := time.Now()
	prev := ChatContext{Service: "kasa-api", Pod: "eski-pod", UpdatedAt: now.UnixNano()}
	in := stateResolveIn{Question: "peki hatalar?", Prev: prev, Now: now, Services: []string{"kasa-api"}, HasPrior: true}
	plain := resolveChatState(in)
	in.PagePod, in.PagePodService = slotTestPod, "kasa-api" // kapalıyken çağıran bunları koymaz; koysa bile okunmaz
	off := resolveChatState(in)
	a, _ := json.Marshal(plain.Next)
	b, _ := json.Marshal(off.Next)
	if string(a) != string(b) || off.PodSet || off.InheritPod || strings.Contains(string(b), "podService") {
		t.Fatalf("kapalıyken durum değişmemeli:\n%s\n%s", a, b)
	}
	sch := queryToolSchemas(t)
	sc := toolScreenScope{Env: "prod"}
	raw := json.RawMessage(`{"service":"kasa-api"}`)
	got, ap := applyScreenContext("query_logs", raw, sch["query_logs"], sc, now)
	// kapalıyken Pod / PodService hiç doldurulmaz (copilot_chat.go chatArgFillOn)
	if ap.Pod != "" || strings.Contains(string(got), `"pod"`) {
		t.Fatalf("kapalıyken pod eklenmez: %s", got)
	}
	if (*chatStateTurn)(nil).promptLine() != "" {
		t.Fatal("durumsuz tur istem satırı yazmaz")
	}
	st := &chatStateTurn{st: &chatContextState{ctx: prev}}
	if st.promptLine() != chatStateLineTR(prev, st.loc) {
		t.Fatal("slotLine boşken istem satırı eskisiyle aynı")
	}
	// Kapı: ayar off → kapalı; v2 işaretsiz → kapalı; varsayılan → açık.
	v2 := withCosreV2Loop(context.Background())
	setArgFill(t, chstore.CosreArgFillOff)
	if chatArgFillOn(v2) {
		t.Fatal("argFill=off açık sayıldı")
	}
	setArgFill(t, chstore.CosreArgFillOn)
	if !chatArgFillOn(v2) || chatArgFillOn(context.Background()) {
		t.Fatal("kapı: yalnız v2 + on")
	}
	if chstore.DefaultCosreConversation().ArgFill != chstore.CosreArgFillOn {
		t.Fatal("varsayılan on")
	}
}

// Tel üstünde: argFill=off iken istek gövdesinde ve akışta bu dilimin hiçbir
// izi yok; on iken öneri satırı istemde (testin ısırdığının kanıtı).
func TestArgFillOffWire(t *testing.T) {
	const q = `checkout loglarında "connection reset" ilk hata ne zaman`
	call := &[2]string{"query_logs", `{"service":"checkout"}`}
	setArgFill(t, chstore.CosreArgFillOff)
	off := lfV2Exchange(t, auth.RoleViewer, q, call)
	for i, b := range off.bodies {
		if strings.Contains(string(b), "SORUDAN ÇIKAN YUVALAR") || strings.Contains(string(b), "kapsamdan dolduruldu") {
			t.Errorf("kapalı: gövde %d yuva izi taşıyor", i)
		}
	}
	if strings.Contains(off.stream, "kapsamdan dolduruldu") {
		t.Error("kapalı: akışta doldurma izi")
	}
	off2 := lfV2Exchange(t, auth.RoleViewer, q, call)
	if strings.Join(lfDigests(off.bodies), ",") != strings.Join(lfDigests(off2.bodies), ",") {
		t.Fatal("kapalı: iki koşu aynı baytı vermeli (karşılaştırma tabanı)")
	}
	setArgFill(t, chstore.CosreArgFillOn)
	on := lfV2Exchange(t, auth.RoleViewer, q, call)
	if strings.Join(lfDigests(on.bodies), ",") == strings.Join(lfDigests(off.bodies), ",") {
		t.Fatal("açık: istek farklı olmalıydı (öneri satırı)")
	}
	if !strings.Contains(string(on.bodies[0]), "SORUDAN ÇIKAN YUVALAR") {
		t.Fatal("açık: öneri satırı istemde olmalı")
	}
}

// v0.10.2591 — döngü-önce turda (query_* sunulmaz) öneri satırı find_traces /
// search_logs / metric_chart adıyla yazılır; klasik araç sunulduysa yazılmaz.
func TestChatSlotLineLoopFirstEquivalents(t *testing.T) {
	sch := map[string]map[string]any{}
	for _, tl := range mcptools.V2ToolList(tfuAllDeps(), "full") {
		switch tl.Name {
		case mcptools.FindTracesName, mcptools.SearchLogsV2Name:
			sch[tl.Name] = tl.InputSchema
		}
	}
	if len(sch) != 2 {
		t.Fatalf("döngü-önce şemaları eksik: %d", len(sch))
	}
	has := schemaHasFn(sch)
	for _, c := range []struct{ q, want string }{
		{"status 429 olan çağrılar", "find_traces http_status=429"},
		{"hangi pod en çok 500 hatası veriyor", "find_traces http_status=500"},
		{"en eski log satırı hangisi", "search_logs order=oldest"},
		{`kasa-api'de "NullPointerException" ilk ne zaman çıktı`, `search_logs order=oldest words="NullPointerException"`},
		{"KASA-API-7D9F8-X2K4P nasıl", "search_logs pod=kasa-api-7d9f8-x2k4p"},
		{"kasa-api'de tenant.id değeri t-042 olan trace'ler", `find_traces filters=[{"key":"tenant.id","value":"t-042"}]`},
	} {
		if got := chatSlotLineTR(lineSlots(c.q), has); !strings.Contains(got, c.want) {
			t.Errorf("%q: %q yok: %s", c.q, c.want, got)
		}
	}
	both := queryToolSchemas(t)
	for k, v := range sch {
		both[k] = v
	}
	if got := chatSlotLineTR(extractChatSlots("status 429 olan çağrılar"), schemaHasFn(both)); strings.Contains(got, "find_traces") {
		t.Errorf("klasik araç sunulunca çift öneri: %s", got)
	}
}

// v0.10.2617 — pod sayfasında "hata var mı": ekran pod'u öneri satırına girer
// (döngü-önce find_traces / search_logs pod=); hata / yuva yoksa girmez;
// sorunun kendi pod'u ekranınkini ezer.
func TestWithScreenPod(t *testing.T) {
	sch := map[string]map[string]any{}
	for _, tl := range mcptools.V2ToolList(tfuAllDeps(), "full") {
		if tl.Name == mcptools.FindTracesName || tl.Name == mcptools.SearchLogsV2Name {
			sch[tl.Name] = tl.InputSchema
		}
	}
	has := schemaHasFn(sch)
	const pod = "kasa-api-7d9f8-x2k4p"
	line := func(q, screen string) string { return chatSlotLineTR(withScreenPod(lineSlots(q), q, screen), has) }
	for _, q := range []string{"hata var mı", "any errors?", "son 1 saatte 5xx var mı"} {
		if got := line(q, pod); !strings.Contains(got, "find_traces") || !strings.Contains(got, "pod="+pod) || !strings.Contains(got, "search_logs") {
			t.Errorf("%q: ekran pod'u satırda yok: %s", q, got)
		}
	}
	if got := line("cpu nasıl", pod); got != "" {
		t.Errorf("hata / yuva yokken satır yazılmamalı: %s", got)
	}
	if got := line("hata var mı", ""); got != "" {
		t.Errorf("ekran pod'u yokken satır yazılmamalı: %s", got)
	}
	if got := line("kasa-api-6c4b2-q9w8e loglarında hata var mı", pod); strings.Contains(got, pod) {
		t.Errorf("sorunun pod'u ekranınkini ezmeli: %s", got)
	}
}
