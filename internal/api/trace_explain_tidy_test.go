package api

// trace_explain_tidy_test.go — v0.10.2505 (operatör-bildirimli: "Trace
// açıklaması bu haliyle karışık gözüküyor, bazı CLIENT SERVER POST tekrar
// ediyor … karar kısmındaki yazıyı da uzatalım").
//
// Bölümlü trace açıklamasını model yazar; bu dosya (a) sunucunun mekanik
// toparlamasını (süre biçimi, Kritik Yol tek satır) üç örnek trace'in
// cevabında altın metinle pinler, (b) yeni Karar paragrafının her sayısının
// kanıttaki kaynak değere eşit olduğunu MEVCUT doğrulayıcıyla (verifyAnswer)
// gösterir. Cevap metinleri fikstürdür (model çıktısı değil); adlar nötr.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/tracechain"
)

const (
	tidyRootMs   = 1624.722704 // kök istek
	tidyCallMs   = 500.312     // checkout → payments-api çağrısı (zaman aşımı)
	tidyCalleeMs = 1580.25     // payments-api'nin kendi süresi
	tidyP50Ms    = 120.0       // çağrının 24 sa p50'si
)

// tidyTimeoutTrace — bağımlılıkta zaman aşımı: checkout kök isteği (HTTP 504)
// payments-api'yi çağırıyor; çağrı zaman aşımına düşüyor, payments-api kendi
// tarafında daha uzun çalışıyor. Kök istek aynı zamanda en yavaş bileşen.
func tidyTimeoutTrace() []chstore.SpanRow {
	ns := func(ms float64) int64 { return int64(ms * 1e6) }
	base := defTestT0.UnixNano()
	root := chstore.SpanRow{SpanID: "a000000000000001", ServiceName: "checkout", Name: "POST /api/checkout", Kind: "server",
		StartTime: base, EndTime: base + ns(tidyRootMs), StatusCode: "error", HTTPStatus: 504}
	cl := chstore.SpanRow{SpanID: "a000000000000002", ParentSpanID: root.SpanID, ServiceName: "checkout", Name: "POST", Kind: "client",
		StartTime: base + ns(20), EndTime: base + ns(20+tidyCallMs), StatusCode: "error", StatusMessage: "Read timed out",
		Attributes: map[string]string{"url.full": "https://payments-api.example.test/v1/charge", "server.address": "payments-api.example.test", "http.request.method": "POST"}}
	srv := chstore.SpanRow{SpanID: "a000000000000003", ParentSpanID: cl.SpanID, ServiceName: "payments-api", Name: "POST /v1/charge", Kind: "server",
		StartTime: base + ns(25), EndTime: base + ns(25+tidyCalleeMs), HTTPStatus: 200}
	return []chstore.SpanRow{root, cl, srv}
}

// tidyEvidenceOf — kanıt metni gerçek kurucularla (HATA ZİNCİRİ + KRİTİK YOL
// + span JSON'u); okuma yok.
func tidyEvidenceOf(spans []chstore.SpanRow, p50Ms float64) string {
	chain := traceErrorChainOf(spans)
	if p50Ms > 0 {
		chain.BaseP50Ms, chain.BaseOK = p50Ms, true
	}
	head := ""
	if b := chain.Block(traceChainException{}); b != "" {
		head = b + "\n\n"
	}
	crit, _ := traceCriticalHead(traceCriticalPathOf(spans))
	lite := make([]traceLite, 0, len(spans))
	for _, sp := range spans {
		lite = append(lite, traceLiteOf(sp))
	}
	payload, _ := json.Marshal(lite)
	return head + crit + traceExplainUser("4bf92f3577b34da6a3ce929d0e0e4736", len(lite), len(spans), string(payload), "")
}

// tidyTimeoutVerdict — yeni biçimin Karar paragrafı; her süre kaynak span'in
// süresinden ürünün biçimleyicisiyle (tracechain.FmtMs) kurulur.
func tidyTimeoutVerdict(root, call, p50, callee string, ratio float64) string {
	return fmt.Sprintf("checkout, POST /api/checkout isteğini işlerken payments-api'yi çağırdı ve çağrı zaman aşımına uğradı (\"Read timed out\"). "+
		"Çağrı %s sürdü, 24 saatlik p50'si %s (×%.1f); payments-api kendi tarafında %s çalıştı. "+
		"Kullanıcı %s sonra HTTP 504 aldı.", call, p50, ratio, callee, root)
}

// Zaman aşımı örneğinde modelin ham cevabı: Kritik Yol aynı bileşeni iki kez
// söylüyor, süreler ham.
const tidyTimeoutRaw = `**Karar:** checkout, POST /api/checkout isteğini işlerken payments-api'yi çağırdı ve çağrı zaman aşımına uğradı ("Read timed out"). Çağrı 500.312 ms sürdü, 24 saatlik p50'si 120 ms (×4.2); payments-api kendi tarafında 1580.25 ms çalıştı. Kullanıcı 1624.722704 ms sonra HTTP 504 aldı.

**Kritik Yol**
- Hata noktası: checkout · CLIENT · POST payments-api.example.test/v1/charge · 500.312 ms (24 sa p50 120 ms, ×4.2) · "Read timed out"
- Giriş: checkout · SERVER · POST /api/checkout
- En yavaş bileşen: checkout · SERVER · POST /api/checkout · öz 1124.410704 ms (kök süresinin %69'u)

**Hata Kaynağı**
- Hata zinciri: payments-api çağrısı → zaman aşımı → kök istek HTTP 504
- Servis / pod: checkout
- Log kanıtı: log okunamadı

**Olası Neden**
- payments-api çağrısı olağan süresinin dört katından uzun sürdü; checkout beklemeyi kesti ve isteği 504 ile bitirdi.
- Dayanak: payments-api span'i çağrı kesildikten sonra da çalışmayı sürdürüyor.

**Önerilen Sonraki Adım**
- payments-api'nin bu istekte neden yavaşladığını kendi trace'i ve loglarında incele.
- checkout'ta zaman aşımından sonra dönen hatayı ve yeniden deneme davranışını gözden geçir.`

const tidyTimeoutGolden = `**Karar:** checkout, POST /api/checkout isteğini işlerken payments-api'yi çağırdı ve çağrı zaman aşımına uğradı ("Read timed out"). Çağrı 500 ms sürdü, 24 saatlik p50'si 120 ms (×4.2); payments-api kendi tarafında 1.58 s çalıştı. Kullanıcı 1.62 s sonra HTTP 504 aldı.

**Kritik Yol**
- Hata noktası: checkout · CLIENT · POST payments-api.example.test/v1/charge · 500 ms (24 sa p50 120 ms, ×4.2) · "Read timed out"
- Giriş ve en yavaş bileşen: checkout · SERVER · POST /api/checkout · öz 1.12 s (kök süresinin %69'u)

**Hata Kaynağı**
- Hata zinciri: payments-api çağrısı → zaman aşımı → kök istek HTTP 504
- Servis / pod: checkout
- Log kanıtı: log okunamadı

**Olası Neden**
- payments-api çağrısı olağan süresinin dört katından uzun sürdü; checkout beklemeyi kesti ve isteği 504 ile bitirdi.
- Dayanak: payments-api span'i çağrı kesildikten sonra da çalışmayı sürdürüyor.

**Önerilen Sonraki Adım**
- payments-api'nin bu istekte neden yavaşladığını kendi trace'i ve loglarında incele.
- checkout'ta zaman aşımından sonra dönen hatayı ve yeniden deneme davranışını gözden geçir.`

// Kök ≠ en yavaş bileşen: iki satır KALIR (birleştirilmez), süreler biçimlenir.
const tidySlowDepRaw = `dış bağımlılık bekleme: inventory-api.example.test/v1/stock 780.5 ms

**Karar:** orders-api, GET /orders/{id} isteğinde inventory-api'yi çağırdı ve sürenin çoğu bu çağrıda geçti. Çağrı 780.5 ms sürdü; kök isteğin geri kalanı kısa. Kullanıcı 903.118 ms sonra HTTP 200 aldı; hata yok.

**Kritik Yol**
- Operasyon: orders-api · GET /orders/{id} · 903.118 ms
- En yavaş bileşen: orders-api · CLIENT · GET inventory-api.example.test/v1/stock · 780.5 ms (kök süresinin %86'sı)

**Olası Neden**
- Gecikme inventory-api çağrısında; orders-api'nin kendi işi kısa.

**Önerilen Sonraki Adım**
- inventory-api'nin bu çağrıdaki süresini kendi trace'inde incele.`

const tidySlowDepGolden = `dış bağımlılık bekleme: inventory-api.example.test/v1/stock 780.5 ms

**Karar:** orders-api, GET /orders/{id} isteğinde inventory-api'yi çağırdı ve sürenin çoğu bu çağrıda geçti. Çağrı 780.5 ms sürdü; kök isteğin geri kalanı kısa. Kullanıcı 903 ms sonra HTTP 200 aldı; hata yok.

**Kritik Yol**
- Operasyon: orders-api · GET /orders/{id} · 903 ms
- En yavaş bileşen: orders-api · CLIENT · GET inventory-api.example.test/v1/stock · 780.5 ms (kök süresinin %86'sı)

**Olası Neden**
- Gecikme inventory-api çağrısında; orders-api'nin kendi işi kısa.

**Önerilen Sonraki Adım**
- inventory-api'nin bu çağrıdaki süresini kendi trace'inde incele.`

// Hata yok, hızlı: cevap bayt bayt aynı kalır.
const tidyNoErrorAnswer = `**Karar:** offers-api, GET /offers isteğini 42 ms içinde HTTP 200 ile tamamladı. Sürenin tamamı offers-api'nin kendi işinde geçti; bağımlı çağrı yok. Hata ve belirgin yavaşlık yok.

**Kritik Yol**
- Operasyon ve en yavaş bileşen: offers-api · GET /offers · 42 ms (kök süresinin %100'ü)`

func TestTidyTraceSectionsGolden(t *testing.T) {
	for _, c := range []struct{ name, raw, want string }{
		{"bağımlılıkta zaman aşımı, kök = en yavaş bileşen", tidyTimeoutRaw, tidyTimeoutGolden},
		{"kök ≠ en yavaş bileşen", tidySlowDepRaw, tidySlowDepGolden},
		{"hata yok", tidyNoErrorAnswer, tidyNoErrorAnswer},
		{"boş", "", ""},
	} {
		got := tidyTraceSectionsAnswer(c.raw)
		if got != c.want {
			t.Errorf("%s:\n got:\n%s\nwant:\n%s", c.name, got, c.want)
		}
		if again := tidyTraceSectionsAnswer(got); again != got {
			t.Errorf("%s: toparlama idempotent değil:\n%s", c.name, again)
		}
	}
	// Hatalı trace'te Kritik Yol kökle değil, işaretlenen hata span'iyle başlar.
	if i, j := strings.Index(tidyTimeoutGolden, "- Hata noktası: checkout · CLIENT"), strings.Index(tidyTimeoutGolden, "- Giriş"); i < 0 || j < i ||
		!strings.Contains(tidyTimeoutGolden, "**Kritik Yol**\n- Hata noktası:") {
		t.Errorf("Kritik Yol hata noktasıyla başlamalı (%d, %d)", i, j)
	}
	// Altın metinde tekrar yok: tam çağrı (tür + metot + host/yol) bir kez.
	for needle, max := range map[string]int{"CLIENT · POST": 1, "SERVER · POST": 1, "payments-api.example.test/v1/charge": 1, "Read timed out": 2, "log okunamadı": 1, "1.62 s": 1, "500 ms": 2} {
		if n := strings.Count(tidyTimeoutGolden, needle); n > max {
			t.Errorf("zaman aşımı altını %q ifadesini %d kez taşıyor (en çok %d)", needle, n, max)
		}
	}
}

func TestTidyTraceDurations(t *testing.T) {
	for in, want := range map[string]string{
		"kök 1624.722704 ms sürdü":            "kök 1.62 s sürdü",
		"çağrı 850.403 ms, öz 6.63 ms":        "çağrı 850 ms, öz 6.6 ms",
		"850 ms ve 6.6 ms aynen":              "850 ms ve 6.6 ms aynen",
		"zaman aşımı 5000 ms":                 "zaman aşımı 5.00 s",
		"(1500.5 ms; p50 310 ms)":             "(1.50 s; p50 310 ms)",
		`log: "timeout after 30000 ms" dedi`:  `log: "timeout after 30000 ms" dedi`, // alıntı birebir
		"`durMs 1624.722704 ms` alanı":        "`durMs 1624.722704 ms` alanı",       // kod birebir
		"sürüm v1.2500 ms değil, id42 ms":     "sürüm v1.2500 ms değil, id42 ms",    // sayı parçası süre değil
		"```\n1624.722704 ms\n```\n1700.1 ms": "```\n1624.722704 ms\n```\n1.70 s",   // çit içi birebir
		"1,624.72 ms":                         "1,624.72 ms",                        // binlik ayraçlı sayı: dokunulmaz
		"toplam 2000 ms'lik bekleme":          "toplam 2.00 s'lik bekleme",
		"12 kayıt, 3 span, %62 pay":           "12 kayıt, 3 span, %62 pay",
	} {
		if got := tidyTraceDurations(in); got != want {
			t.Errorf("tidyTraceDurations(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTidyTraceCritPath(t *testing.T) {
	merge := "**Kritik Yol**\n- Operasyon: checkout · SERVER · POST /api/checkout\n- En yavaş bileşen: checkout · SERVER · POST /api/checkout 1.62 s (kök süresinin %100'ü)\n\n**Hata Kaynağı**\n- Operasyon: dokunulmaz"
	want := "**Kritik Yol**\n- Operasyon ve en yavaş bileşen: checkout · SERVER · POST /api/checkout 1.62 s (kök süresinin %100'ü)\n\n**Hata Kaynağı**\n- Operasyon: dokunulmaz"
	if got := tidyTraceCritPath(merge); got != want {
		t.Errorf("birleştirme:\n got: %q\nwant: %q", got, want)
	}
	for name, keep := range map[string]string{
		"farklı bileşen":       "**Kritik Yol**\n- Operasyon: checkout · POST /api/checkout\n- En yavaş bileşen: payments-api · POST /v1/charge 1.20 s (kök süresinin %74'ü)",
		"giden çağrı":          "**Kritik Yol**\n- Operasyon: checkout · POST /api/checkout\n- En yavaş bileşen: checkout · CLIENT · POST /api/checkout 1.20 s (kök süresinin %74'ü)",
		"farklı süre":          "**Kritik Yol**\n- Operasyon: checkout · POST /api/checkout · 1.62 s\n- En yavaş bileşen: checkout · POST /api/checkout · 1.20 s (kök süresinin %74'ü)",
		"tek satır":            "**Kritik Yol**\n- Operasyon ve en yavaş bileşen: checkout · POST /api/checkout · 1.62 s (kök süresinin %100'ü)",
		"bölüm yok":            "**Özet:** checkout isteği bitti.\n- Operasyon: a\n- En yavaş bileşen: a 1 s",
		"başka bölümdeki çift": "**Hata Kaynağı**\n- Operasyon: checkout\n- En yavaş bileşen: checkout 1 s",
	} {
		if got := tidyTraceCritPath(keep); got != keep {
			t.Errorf("%s: değişmemeliydi:\n%s", name, got)
		}
	}
	// Küçük modelin düz başlığı ve markdown başlığı da tanınır.
	for _, head := range []string{"Kritik Yol", "Kritik Yol:", "### Kritik Yol", "**Kritik Yol:**"} {
		in := head + "\n- **Operasyon:** checkout · POST /x\n- **En yavaş bileşen:** checkout · POST /x · 40 ms (kök süresinin %100'ü)"
		if got := tidyTraceCritPath(in); strings.Count(got, "\n") != 1 || !strings.Contains(got, "- Operasyon ve en yavaş bileşen: checkout · POST /x · 40 ms") {
			t.Errorf("%q başlığı: %q", head, got)
		}
	}
}

// Karar paragrafının HER sayısı kaynak değere eşit: süreler span'lerin kendi
// süresinden ürünün biçimleyicisiyle kurulur ve mevcut doğrulayıcı
// (verifyAnswer) her birini gerçek kurucuların ürettiği kanıtta bulur; tek
// bir sayı değişince uyuşmazlık çıkar.
func TestTraceVerdictNumbersEqualSource(t *testing.T) {
	spans := tidyTimeoutTrace()
	evidence := tidyEvidenceOf(spans, tidyP50Ms)
	dur := func(i int) float64 { return float64(tracechain.SpanDurNs(spans[i])) / 1e6 }
	root, call, callee := tracechain.FmtMs(dur(0)), tracechain.FmtMs(dur(1)), tracechain.FmtMs(dur(2))
	if root != "1.62 s" || call != "500 ms" || callee != "1.58 s" {
		t.Fatalf("kaynak süreler: kök %s, çağrı %s, çağrılan %s", root, call, callee)
	}
	verdict := tidyTimeoutVerdict(root, call, tracechain.FmtMs(tidyP50Ms), callee, dur(1)/tidyP50Ms)
	// Fikstür cevabın Karar'ı, toparlamadan sonra, kaynaktan kurulan Karar'ın aynısı.
	if got := strings.TrimPrefix(strings.SplitN(tidyTimeoutGolden, "\n", 2)[0], "**Karar:** "); got != verdict {
		t.Fatalf("altındaki Karar kaynaktan kurulanla aynı değil:\n got: %s\nwant: %s", got, verdict)
	}
	// Her sayı kanıt metninde, kurucuların yazdığı biçimde.
	for _, n := range []string{root, call, callee, "120 ms", "×4.2", "HTTP 504"} {
		if !strings.Contains(evidence, n) && n != callee { // çağrılanın süresi yalnız span JSON'unda (durMs ham)
			t.Errorf("kanıt %q taşımıyor:\n%s", n, evidence)
		}
	}
	catalog := []string{"checkout", "payments-api"}
	res := verifyAnswer(verifyTierGuided, verdict, verifyEvidence{Texts: []string{evidence}}, catalog)
	if mm := res.mismatches(); len(mm) > 0 {
		t.Fatalf("Karar kanıtla uyuşmuyor: %+v", mm)
	}
	// "24 saatlik" penceresi süre iddiası olarak okunur ve kanıtta "24 sa"
	// diye geçer (doğrulayıcı onu türetilmiş sayar); ölçülen dört süre ve
	// oran doğrudan doğrulanır.
	direct := func(r verifyResult) int {
		n := 0
		for _, c := range r.Claims {
			if (c.Kind == verifyKindDuration || c.Kind == verifyKindNumber) && c.Status == verifyVerified {
				n++
			}
		}
		return n
	}
	total, _ := res.totals()
	want := direct(res)
	if want < 5 || total.Mismatch != 0 { // 500 ms, 120 ms, ×4.2, 1.58 s, 1.62 s (+ HTTP kodu sayılırsa)
		t.Fatalf("dört süre ve oran doğrudan doğrulanmalı: %d (%s)", want, res.compact())
	}
	for _, c := range res.Claims {
		if c.Status != verifyVerified && !strings.HasPrefix(c.Text, "24 saat") {
			t.Errorf("doğrudan doğrulanmayan iddia: %+v", c)
		}
	}
	// Tek sayı değişirse o sayı artık doğrulanmaz (kök süresi, çağrı süresi,
	// p50, çağrılanın süresi).
	for _, bad := range []string{
		tidyTimeoutVerdict("2.40 s", call, "120 ms", callee, dur(1)/tidyP50Ms),
		tidyTimeoutVerdict(root, "730 ms", "120 ms", callee, dur(1)/tidyP50Ms),
		tidyTimeoutVerdict(root, call, "95 ms", callee, dur(1)/tidyP50Ms),
		tidyTimeoutVerdict(root, call, "120 ms", "2.75 s", dur(1)/tidyP50Ms),
	} {
		if got := direct(verifyAnswer(verifyTierGuided, bad, verifyEvidence{Texts: []string{evidence}}, catalog)); got != want-1 {
			t.Errorf("değişen sayı yakalanmadı (doğrulanan %d, beklenen %d): %s", got, want-1, bad)
		}
	}
}
