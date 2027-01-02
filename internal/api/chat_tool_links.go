package api

// chat_tool_links.go — v0.9.1228 (CoSRE denetimi, chat-entegrasyon):
// serbest tool-döngüsünün çağrılarını ürün görünümüne bağlayan köprü.
// Guided yol v0.9.419'dan beri rota-türevi linkler basıyor
// (guidedAnswerLinks); free-loop, drawer'daki çipler ve cevaplar ise
// çıkmaz sokaktı — model hangi tool'u hangi arg'la çağırdığını sunucu
// YAPISAL biliyorken operatör bulguyu üründe açamıyordu.
//
// GİRDİ GÜVENİ: args HAM tc.Input'tur (modelin ürettiği JSON) —
// render_chart intercept'inin uyarısı buraya da geçerli: değere
// GÜVENİLMEZ, yalnız beklenen alan çekilir ve url.QueryEscape'ten
// geçer. Var olmayan bir servis adı en kötü boş liste açar — href
// asla SQL/komut değildir.
//
// K4 ÖLÜ-PARAM DENETİMİ (v0.9.1130 sınıfı — link, hedef sayfanın
// OKUMADIĞI paramı vaat edemez; her hedef koddan doğrulandı):
//   /service?name=        Sidebar/Overview'un kanonik paramı (guided emsali)
//   /endpoints?service=   Endpoints.tsx:190 searchParams.get('service')
//   /traces?service=      Traces.tsx:234
//   /logs?service=&q=     logsUrl.ts:42 'service', :44 'q'
//   /problems?service=    guidedProblems emsali (v0.9.419 zinciri)
//   /inbox?kind=&service= Inbox.tsx:144 'kind' (KIND_ALL 'exception'
//                         içerir, :51), :149 'service'
//   /service-map          App.tsx:132 gerçek rota (/topology redirect)
//   /databases /messaging düz sayfalar, param yok
//   /database?system=&instance=&name=  databaseParam.ts databaseDetailHref

import (
	"cmp"
	"encoding/json"
	"net/url"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/mcptools"
)

// toolLinkArgs — köprünün okuduğu TEK alt küme. Bilinmeyen alanlar
// sessizce yok sayılır (json.Unmarshal davranışı) — tool şemaları
// büyüyünce köprü kırılmaz.
type toolLinkArgs struct {
	Service string `json:"service"`
	Query   string `json:"query"`
	// Database — get_db_health'in tek veritabanı hâli.
	Database string `json:"database"`
	// RangeS (v0.9.1321) — tool'ların ORTAK pencere argümanı
	// (/mcp-tools sözleşmesi: ns damgası değil range_s). Modelin
	// çağrıda verdiği değer, tool'un gerçekten sorguladığı aralıktır,
	// yani köprü linkinin dürüst penceresi de odur. Yoksa (0) pencere
	// YAZILMAZ — tool'un varsayılanını tahmin etmek, yanlış aralık
	// yazmanın sessiz yolu olurdu.
	RangeS int64 `json:"range_s"`
}

// toolCallLink — tool adı + HAM arg JSON'u → ürün linki. Saf, tablo
// testli. ok=false → bu tool için köprü yok (ör. render_chart: grafik
// zaten cevabın içine gömülü; list_services: hedef sayfa aramanın
// kendisi değil).
//
// v0.9.1321 (§3.1 K6) — `now` ZORUNLU argüman. Pencere buradan türer:
// tool [now-range_s, now] aralığını sorguladı, çipin açacağı sayfa da
// o aralığı göstermeli. Parametre olması test için enjekte edilebilir
// olmasını da sağlıyor; ama asıl sebep imzanın çağıranı pencere
// konusunda KARAR VERMEYE zorlaması (bkz. link_window.go).
func toolCallLink(tool string, rawArgs json.RawMessage, now time.Time) (guidedAnswerLink, bool) {
	var a toolLinkArgs
	if len(rawArgs) > 0 {
		_ = json.Unmarshal(rawArgs, &a) // hata = alanlar boş; köprü yine kurulabilir
	}
	l, ok := toolCallLinkTarget(tool, a)
	if !ok {
		return guidedAnswerLink{}, false
	}
	// Pencere TEK ÇIKIŞTA uygulanır: aşağıya yeni bir case eklemek onu
	// düşüremez (guidedAnswerLinks ile aynı şekil).
	l.Href = linkWindowRelative(now, a.RangeS).apply(l.Href)
	return l, true
}

// toolCallLinkTarget — penceresiz HAM hedef. toolCallLink dışından
// çağrılmamalı; link_window_test.go tek-çağıran sözleşmesini pinler.
func toolCallLinkTarget(tool string, a toolLinkArgs) (guidedAnswerLink, bool) {
	svcQ := url.QueryEscape(a.Service)
	withSvc := func(base, sep string) string {
		if a.Service == "" {
			return base
		}
		return base + sep + "service=" + svcQ
	}
	switch tool {
	case "get_service_health":
		if a.Service == "" {
			return guidedAnswerLink{}, false
		}
		return guidedAnswerLink{Label: a.Service + " · Overview", Href: "/service?name=" + svcQ}, true
	case "get_operation_health":
		if a.Service == "" {
			return guidedAnswerLink{Label: "Endpoint'ler", Href: "/endpoints"}, true
		}
		return guidedAnswerLink{Label: "Endpoint'ler · " + a.Service, Href: "/endpoints?service=" + svcQ}, true
	case "search_traces":
		return guidedAnswerLink{Label: "Trace'ler", Href: withSvc("/traces", "?")}, true
	case "search_logs":
		href := withSvc("/logs", "?")
		if a.Query != "" {
			sep := "?"
			if a.Service != "" {
				sep = "&"
			}
			href += sep + "q=" + url.QueryEscape(a.Query)
		}
		return guidedAnswerLink{Label: "Loglar", Href: href}, true
	case "list_problems":
		return guidedAnswerLink{Label: "Problemler", Href: withSvc("/problems", "?")}, true
	case "list_exception_groups":
		return guidedAnswerLink{Label: "Exception inbox", Href: withSvc("/inbox?kind=exception", "&")}, true
	case "get_topology", "get_blast_radius":
		return guidedAnswerLink{Label: "Servis haritası", Href: "/service-map"}, true
	case "get_db_health":
		if t, ok := mcptools.ParseDBTarget(a.Database); ok { // frontend databaseDetailHref aynası
			p := url.Values{"system": {t.System}, "instance": {t.Instance}}
			if t.DBName != "" {
				p.Set("name", t.DBName)
			}
			return guidedAnswerLink{Label: "Veritabanı · " + cmp.Or(t.DBName, t.Instance), Href: "/database?" + p.Encode()}, true
		}
		return guidedAnswerLink{Label: "Veritabanları", Href: "/databases"}, true
	case "get_messaging_health":
		return guidedAnswerLink{Label: "Messaging", Href: "/messaging"}, true
	}
	return guidedAnswerLink{}, false
}

// mergeToolLinks — döngü boyunca biriken köprüler: href'e göre tekil,
// ilk-çağrılan-önce, tavan 4 (çip şeridi taşmasın). Saf.
func mergeToolLinks(acc []guidedAnswerLink, l guidedAnswerLink) []guidedAnswerLink {
	for _, e := range acc {
		if e.Href == l.Href {
			return acc
		}
	}
	if len(acc) >= 4 {
		return acc
	}
	return append(acc, l)
}

// toolResultDeepLink — v0.10.495 (operatör: "trace'leri getir" cevabı
// arkada Traces sayfasını açsın): search_traces / trace_stats SONUCUNDAKİ
// `deep_link` aramanın BİREBİR linkidir (sunucunun kendi ürettiği
// TracesDeepLink / aggregateDeepLink — süzgeçler, pencere, sıralama).
// toolCallLink'in arg-türevi "Trace'ler" köprüsü yalnız servis taşıyordu.
// Kök-göreli /traces? dışı her şey yok sayılır (model çıktısı değil ama
// sınır aynı: href asla dış adres olmaz). Saf, tablo testli.
func toolResultDeepLink(tool, content string) (guidedAnswerLink, bool) {
	var label, prefix string
	switch tool {
	case "search_traces":
		label, prefix = "Traces'te aç", "/traces?"
	case "trace_stats":
		label, prefix = "Aggregated'de aç", "/traces?"
	case "search_logs": // v0.10.944 — okunan sorgunun birebir /logs bağlantısı
		label, prefix = "Loglar'da aç", "/logs?"
	case mcptools.ListMyServicesName: // araç seti dilim 2 — v2-yalnız; sonuç page_url taşır
		label, prefix = "Servisler'de aç", "/services"
	case mcptools.OpenProblemsName: // briefing Faz 1 — /problems veya /inbox
		label, prefix = "Problemler'de aç", "/"
	case mcptools.FindTracesName, mcptools.TracesSearchName: // dilim 3; v0.10.2465 traces_search
		label, prefix = "Traces'te aç", "/traces?"
	case mcptools.ExplainTraceName: // dilim 3
		label, prefix = "Trace'i aç", "/trace/"
	case mcptools.EndpointMetricsName: // dilim 3b — skipped gövdede page_url yok → link yok
		label, prefix = "Endpoints'te aç", "/endpoints?"
	default:
		return guidedAnswerLink{}, false
	}
	var r struct {
		DeepLink string `json:"deep_link"`
		PageURL  string `json:"page_url"`
	}
	if err := json.Unmarshal([]byte(content), &r); err != nil {
		return guidedAnswerLink{}, false
	}
	if r.DeepLink == "" {
		r.DeepLink = mcptools.V2PageURL(tool, content) // dilim 2-3 — v2 araçları page_url taşır
	}
	if !strings.HasPrefix(r.DeepLink, prefix) || len(r.DeepLink) > 4096 {
		return guidedAnswerLink{}, false
	}
	return guidedAnswerLink{Label: label, Href: r.DeepLink}, true
}

// nextLoopOpen — v0.10.944: search_logs bağlantısı ÖNCEDEN yakalanmış bir
// trace bağlantısını EZMEZ; yalnız boş yuvayı doldurur. "trace'leri getir"
// sorusu log ile de doğrulandığında arkadaki sayfa yine Traces'e gider
// (search_logs eskiden toolCallLink'ten geçiyordu ve `open` hiç yazmıyordu).
// Diğer araçlar için son yazan kazanır (v0.10.495 davranışı). Saf.
func nextLoopOpen(cur, tool, href string) string {
	if tool == "search_logs" && cur != "" {
		return cur
	}
	return href
}

// buildLinkResultLink — build_link'in href'i deep_link gibi çip/link bloğu
// olur. Model metnindeki kök-göreli yol mdLite'ta tıklanamaz (yalnız 32-hex
// kimlikler linklenir), yani bu kaldırma olmadan ajan döngüsünün "asıl
// çıktısı" ölü metin kalıyordu. href sunucunun kendi buildLink çıktısı; sınır
// yine de aynı: yalnız kök-göreli, protokol-göreli (// ya da /\) asla. Saf.
func buildLinkResultLink(tool, content string) (guidedAnswerLink, bool) {
	if tool == "product_guide" || tool == "search_knowledge" { // boş belge araması yol tarifini taşır
		return guideResultLink(content)
	}
	if tool != "build_link" {
		return guidedAnswerLink{}, false
	}
	var r struct {
		Href string `json:"href"`
	}
	if json.Unmarshal([]byte(content), &r) != nil || !strings.HasPrefix(r.Href, "/") ||
		strings.HasPrefix(r.Href, "//") || strings.HasPrefix(r.Href, "/\\") || len(r.Href) > 4096 {
		return guidedAnswerLink{}, false
	}
	return guidedAnswerLink{Label: "Coremetry'de aç", Href: r.Href}, true
}

// guideResultLink — SAF: yol tarifinin ilk sayfa bağlantısı cevap çipi olur
// (tek tık; sayfa kendiliğinden değişmez).
func guideResultLink(content string) (guidedAnswerLink, bool) {
	var r struct {
		Guide struct {
			Links []mcptools.GuideLink `json:"links"`
		} `json:"guide"`
	}
	if json.Unmarshal([]byte(content), &r) != nil {
		return guidedAnswerLink{}, false
	}
	for _, l := range r.Guide.Links {
		if l.Label != "" && strings.HasPrefix(l.Href, "/") && !strings.HasPrefix(l.Href, "//") && !strings.HasPrefix(l.Href, "/\\") && len(l.Href) <= 4096 {
			return guidedAnswerLink{Label: l.Label, Href: l.Href}, true
		}
	}
	return guidedAnswerLink{}, false
}

// answerOpenHref — v0.10.495 (B): döngü bir trace araması yaptıysa ve
// operatörün sorusu bir "getir/göster/listele/aç" fiili taşıyorsa (kip
// sözlüğü mutationVerbs) cevap `open` alanıyla arkadaki sayfayı o aramaya
// götürür (D7b, v0.10.434 — çekmece açık kalır). Soru/analiz kipi
// ("neden yavaş", "bunun sebebi ne") gezmez: çip yeter. Saf.
func answerOpenHref(question, deepLink string) string {
	if deepLink == "" {
		return ""
	}
	toks := guidedTokens(normalizeGuidedMsg(question))
	if anyToken(toks, questionWords...) || !anyToken(toks, mutationVerbs...) {
		return ""
	}
	return deepLink
}

// chatAnswerEvent — serbest döngünün `answer` gövdesi (iki yayın noktası
// aynı şekli kursun: normal bitiş + tur tavanı). open boşsa alan yazılmaz.
func chatAnswerEvent(text, exchangeID string, links []guidedAnswerLink, open string) map[string]any {
	ev := map[string]any{"text": text, "exchangeId": exchangeID, "links": links}
	if open != "" {
		ev["open"] = open
	}
	return ev
}
