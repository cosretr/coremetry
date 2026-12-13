package api

// chat_slots.go — CoSRE sohbeti: sorudan YUVA çıkarma ve eksik argümanı
// kapsamdan doldurma. Ayar `cosre_conversation.argFill` = off | on
// (varsayılan on; yalnız v2 turunda okunur). Model çağrısı yok; SAF.
//
// İki tür yuva:
//   - KAPSAM yuvası (pod): ekran bir pod / entity sayfasıysa onun pod'u
//     (PageContext.Pod; pin önce). Konuşma durumunda servis / ortam ile aynı
//     devralma kuralı (chat_state_resolve.go resolvePodSlot); servis değişince
//     düşer. Dilim 8: soruda pod adı biçiminde TEK jeton varsa entity
//     modelinden (Resolver.PodsNamed) doğrulanır; doğrulanan pod ekranınkini
//     yener, doğrulanamayan aday yuva olmaz (chat_slots_context.go). Sunucu bu yuvayı
//     query_logs / query_traces / query_metrics'e, aracın şemasında `pod`
//     varsa ve model vermediyse argüman olarak koyar (applyScreenContext).
//     Modelin yazdığı servis pod'un servisinden farklıysa doldurmaz. Servis ve
//     ortam doldurması zaten vardı (chat_tool_scope.go); argFill açıkken bu üç
//     araçta onların doldurması da sonucun warnings alanına yazılır.
//   - NİYET yuvaları (http_status, severity, order, text, aile; match,
//     exclude, attr_key / attr_value — chat_detail_route.go): sorudan
//     çıkar, istemin durum bloğuna YALNIZ ÖNERİ satırı olarak yazılır
//     ("öneri: query_traces http_status=5xx"); argümana asla otomatik
//     girmez. Öneri yalnız aracın şemasında o özellik (enum'sa o değer)
//     varken yazılır.
//
// Kapalıyken (off) hiçbir alan yazılmaz: istek baytı, durum JSON'u ve araç
// argümanları bugünküyle aynı (chat_slots_test.go TestArgFillOffByteIdentical).

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	agentctx "github.com/cilcenk/coremetry/internal/ai/agent/context"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// chatArgFillOn — tur kapısı: v2 VE cosre_conversation.argFill != off.
func chatArgFillOn(ctx context.Context) bool {
	return cosreV2Marked(ctx) && chstore.CurrentCosreConversation().ArgFill != chstore.CosreArgFillOff
}

// argFillTools — kapsam yuvasının doldurulduğu araçlar (özellik şemadan okunur).
var argFillTools = map[string]bool{"query_logs": true, "query_traces": true, "query_metrics": true}

// podPages — pod yuvasının okunduğu ekranlar (frontend lib/pageContext.ts).
var podPages = map[string]bool{"pod": true, "entity": true}

// pagePod — SAF: ekranın pod'u ve aynı ekranın servisi (pin önce). Pod /
// entity sayfası değilse "". Girdi ham istek alanı olabilir (Sanitize burada).
func pagePod(page, pinned *agentctx.PageContext) (pod, service string) {
	eff := agentctx.Sanitize(page)
	if p := agentctx.Sanitize(pinned); p != nil {
		eff = p
	}
	if eff == nil || !podPages[eff.Page] || strings.TrimSpace(eff.Pod) == "" {
		return "", ""
	}
	return strings.TrimSpace(eff.Pod), strings.TrimSpace(eff.Service)
}

// podFillAllowed — SAF: pod doldurulur mu. Model servis yazdıysa yalnız
// pod'un bilinen servisiyle aynıysa; yazmadıysa argümandaki (sunucunun
// koyduğu) servis boş ya da pod'un servisiyse. Pod'un servisi bilinmiyorsa
// yalnız servissiz çağrıya.
func podFillAllowed(modelSvc, finalSvc, podSvc string) bool {
	if modelSvc != "" {
		return podSvc != "" && strings.EqualFold(modelSvc, podSvc)
	}
	return finalSvc == "" || (podSvc != "" && strings.EqualFold(finalSvc, podSvc))
}

// scopePod — turun pod yuvası: durum varsa onun çözümü (sayfa + devralma),
// yoksa ekranın kendisi.
func scopePod(stt *chatStateTurn, page, pinned *agentctx.PageContext) (string, string) {
	if stt != nil {
		return stt.toolPod()
	}
	return pagePod(page, pinned)
}

// resolvePodSlot — SAF (resolveChatState'ten, yalnız argFill açıkken): pod
// yuvası. Ekranın pod'u yazılır (açık yeni servis pod'un servisi değilse ya
// da filo sorusunda yazılmaz); yoksa devam sorusunda önceki pod devralınır;
// servis değişince ya da devam değilse düşer.
func resolvePodSlot(out *stateResolveOut, in stateResolveIn, prev ChatContext, scoped, follow bool) {
	n := &out.Next
	// Dilim 8 — soruda anılan, entity modelinden doğrulanmış pod: açık ifade
	// ekranı yener. Açık servis pod'un bilinen servisi değilse yazılmaz.
	if in.AskedPod != "" && (!out.ServiceSet || (in.AskedPodService != "" && strings.EqualFold(n.Service, in.AskedPodService))) {
		n.Pod, n.PodService, out.PodSet = in.AskedPod, in.AskedPodService, true
		return
	}
	if in.PagePod != "" && scoped && (!out.ServiceSet || (in.PagePodService != "" && strings.EqualFold(n.Service, in.PagePodService))) {
		n.Pod, n.PodService, out.PodSet = in.PagePod, in.PagePodService, true
		return
	}
	switched := out.ServiceSet && !strings.EqualFold(n.Service, prev.Service)
	if follow && !switched && prev.Pod != "" {
		out.InheritPod = true
		return
	}
	n.Pod, n.PodService = "", ""
}

// ── niyet yuvaları ──────────────────────────────────────────────────────

// chatSlots — sorudan çıkan niyet yuvaları ("" = yok).
type chatSlots struct {
	HTTPStatus string // 500 | 5xx | 4xx | 404 …
	Severity   string // error | warn
	Order      string // oldest
	Text       string // tırnak içindeki metin
	Family     string // db_pool | jvm_threads
	// Ayrıntı devri (chat_detail_route.go): kelime eşleşmesi, hariç tutulan
	// sözcük, noktalı öznitelik anahtarı = değer. Hepsi deterministik.
	Match     string // all_words | any_word ("hem A hem B kelimesi", "A ya da B kelimelerinden biri")
	Exclude   string // "X geçen satırlar hariç"
	AttrKey   string // "tenant.id değeri t-042"
	AttrValue string
	// Pod — v0.10.2591: sorudaki pod adı biçimli jeton (küçük harf;
	// lineSlots doldurur, extractChatSlots değil: niyet ölçümü değişmez).
	// Yalnız döngü-önce öneri satırına girer; argümana sunucu doldurması ayrı
	// kural (entity'de doğrulanan pod, chat_slots_context.go).
	Pod string
}

// lineSlots — SAF: öneri satırının yuvaları = niyet yuvaları + sorudaki pod adı.
func lineSlots(q string) chatSlots {
	s := extractChatSlots(q)
	s.Pod = podNameToken(guidedTokens(normalizeGuidedMsg(q)))
	return s
}

// withScreenPod — SAF (v0.10.2617; prod eval ev-mxcam3k6 detail-page-entity-errors,
// operatör 2026-12-07 "önerin"): pod sayfasında soru başka pod adı vermiyorsa
// ve bir yuva taşıyor YA DA hata soruyorsa ("hata var mı"), turun doğrulanmış
// ekran pod'u öneri satırına girer → döngü-önce turda find_traces /
// search_logs pod=<pod> önerilir; servis düzeyindeki top_errors /
// service_health pod'u göremez. screenPod = scopePod (servis değişince boş);
// argüman doldurması ayrı kural (applyScreenContext). Soru metni sabit değil:
// errorStems sözlüğü.
func withScreenPod(s chatSlots, q, screenPod string) chatSlots {
	if s.Pod != "" || screenPod == "" {
		return s
	}
	if s.empty() && !tokenHasPrefix(guidedTokens(normalizeGuidedMsg(q)), slotTable.errorStems...) {
		return s
	}
	s.Pod = screenPod
	return s
}

// turnPodSlot — SAF (v0.10.2628): turun öneri satırına giren pod ("" = yok):
// sorudaki pod adı ya da withScreenPod'un aldığı ekran pod'u. Skill seçimi
// (skillSelectIn.PodSlot) ve pod-kör uyarısı (podBlindNote) aynı değeri okur.
func turnPodSlot(q, screenPod string) string {
	return withScreenPod(lineSlots(q), q, screenPod).Pod
}

// lfSlotMetric — klasik query_metrics family → metric_chart metric (öneri satırı).
var lfSlotMetric = map[string]string{"db_pool": "db_pool", "jvm_threads": "threads"}

func (s chatSlots) empty() bool { return s == chatSlots{} }

// slotTable — yuva sözlüğü (normalize metin, küçük harf). Tek tablo.
var slotTable = struct {
	// HTTP kodunun ARDINDAN gelince kodu HTTP durumu yapan sözcükler.
	codeNext map[string]bool
	// HTTP kodundan ÖNCE gelince kodu HTTP durumu yapan sözcükler.
	codePrev map[string]bool
	// Kodun ardından gelince sayıyı ADET / süre yapan sözcükler (yakalanmaz).
	countNext map[string]bool
	// Kodun önünde sayıyı adet yapan sözcükler ("son 500", "top 500").
	countPrev map[string]bool
	// Kodun ekleri: "500'ler", "404s", "500'lü".
	codeSuffix map[string]bool
	// Kök önekleri.
	errorStems, warnStems []string
	// order=oldest kalıpları (containsPhrase).
	oldest []string
	// Aile kökleri, öncelik sırasıyla.
	families []struct {
		family string
		stems  []string
	}
}{
	// Çıplak "hata" / "hatalı" yok: "500 hata", "500 hatalı istek" adettir.
	codeNext: setOf("hatası", "hatasi", "hataları", "hatalari", "dönen", "donen",
		"döndüren", "donduren", "dönüyor", "donuyor", "döndü", "dondu", "dönüşü", "veren", "alan", "alıyor", "aliyor",
		"kodu", "kodlu", "kodlar", "kodları", "durum", "durumu", "status", "response", "responses", "yanıt", "yanıtı",
		"yanıtlar", "cevap", "cevabı", "error", "not", "internal", "bad", "gateway", "service", "unavailable", "returned",
		"code", "codes"),
	codePrev: setOf("http", "status", "statü", "statüsü", "kodu", "kod", "code", "returning", "returned", "returns",
		"return", "dönen", "donen", "http_status", "status_code", "durumu", "döndüren", "veren"),
	countNext: setOf("ms", "msn", "milisaniye", "s", "sn", "saniye", "sec", "second", "seconds", "dk", "dakika", "min",
		"minute", "minutes", "saat", "hour", "hours", "satır", "satir", "satırı", "line", "lines", "trace", "traces",
		"span", "spans", "log", "logs", "kayıt", "kayit", "istek", "request", "requests", "adet", "tane", "row", "rows",
		"mb", "kb", "gb", "rps", "tps", "kullanıcı", "user", "users", "pod", "kişi", "milyon", "bin"),
	countPrev: setOf("son", "last", "ilk", "first", "top", "en", "limit", "max", "min", "yaklaşık", "about", "over", "under",
		"üzeri", "fazla"),
	codeSuffix: setOf("s", "ler", "lar", "leri", "ları", "lü", "lu", "lük"),
	errorStems: []string{"hata", "error", "exception", "fatal", "başarısız", "fail", "err"},
	warnStems:  []string{"uyarı", "uyari", "warn"},
	oldest: []string{"ilk hata", "ilk ne zaman", "ilk kez", "ilk defa", "ilk görül", "ilk gorul", "ilk ortaya",
		"ilk log", "en eski", "first error", "first occurr", "first seen", "first time", "first log", "earliest", "oldest"},
	families: []struct {
		family string
		stems  []string
	}{
		{"db_pool", []string{"havuz", "pool", "datasource", "hikari"}},
		{"jvm_threads", []string{"thread"}},
	},
}

func setOf(ws ...string) map[string]bool {
	m := make(map[string]bool, len(ws))
	for _, w := range ws {
		m[w] = true
	}
	return m
}

// httpClassRe / httpCodeRe — tek jeton: "5xx" / "4XX'ler"; "500", "404'ler", "502s".
var (
	httpClassRe = regexp.MustCompile(`^([45])xx(?:'?[a-zçğıöşü]*)$`)
	httpCodeRe  = regexp.MustCompile(`^([45][0-9][0-9])(?:'?([a-zçğıöşü]+))?$`)
)

// slotWords — normalize metnin sözcükleri: boşlukla bölünür, baş / sondaki
// noktalama atılır (iç kesme işareti kalır: "500'ler").
func slotWords(norm string) []string {
	var out []string
	for _, w := range strings.Fields(norm) {
		w = strings.TrimFunc(w, unicode.IsPunct)
		if w != "" {
			out = append(out, w)
		}
	}
	return out
}

// httpStatusSlot — SAF: HTTP bağlamıyla geçen ilk 4xx / 5xx kodu ya da sınıfı.
func httpStatusSlot(words []string) string {
	for i, w := range words {
		if m := httpClassRe.FindStringSubmatch(w); m != nil {
			return m[1] + "xx"
		}
		m := httpCodeRe.FindStringSubmatch(w)
		if m == nil {
			continue
		}
		prev, next := "", ""
		if i > 0 {
			prev = words[i-1]
		}
		if i+1 < len(words) {
			next = words[i+1]
		}
		if m[2] != "" { // ekli kod: yalnız çoğul / nitelik eki ("500'ler", "404s")
			if slotTable.codeSuffix[m[2]] && !slotTable.countPrev[prev] {
				return m[1]
			}
			continue
		}
		if slotTable.countNext[next] || slotTable.countPrev[prev] {
			continue
		}
		if slotTable.codeNext[next] || slotTable.codePrev[prev] {
			return m[1]
		}
	}
	return ""
}

// quotedTextRe — çift tırnak, kıvrık tırnak ya da «» içindeki metin (tek
// tırnak Türkçe ek kesmesiyle karışır, yakalanmaz).
var quotedTextRe = regexp.MustCompile(`"([^"\n]{2,200})"|“([^”\n]{2,200})”|«([^»\n]{2,200})»`)

// extractChatSlots — SAF: sorunun niyet yuvaları.
func extractChatSlots(q string) chatSlots {
	var s chatSlots
	if strings.TrimSpace(q) == "" {
		return s
	}
	if m := quotedTextRe.FindStringSubmatch(q); m != nil {
		for _, g := range m[1:] {
			if t := strings.TrimSpace(g); utf8.RuneCountInString(t) >= 2 {
				s.Text = t
				break
			}
		}
	}
	norm := normalizeGuidedMsg(q)
	toks := guidedTokens(norm)
	s.HTTPStatus = httpStatusSlot(slotWords(norm))
	for _, p := range slotTable.oldest {
		if containsPhrase(norm, p) {
			s.Order = "oldest"
			break
		}
	}
	// Seviye yalnız log sorusunda ya da "ilk hata" kalıbında (sayı / oran
	// sorusundaki "hata" log seviyesi değildir).
	if hasLogSignal(toks) || s.Order != "" {
		switch {
		case tokenHasPrefix(toks, slotTable.warnStems...):
			s.Severity = "warn" // en düşük seviye: uyarı hatayı da kapsar
		case tokenHasPrefix(toks, slotTable.errorStems...):
			s.Severity = "error"
		}
	}
	if m, txt := matchSlot(slotWords(norm)); m != "" {
		s.Match = m
		if s.Text == "" {
			s.Text = txt
		}
	}
	s.Exclude = excludeSlot(slotWords(norm))
	s.AttrKey, s.AttrValue = attrSlot(q)
	for _, f := range slotTable.families {
		if tokenHasPrefix(toks, f.stems...) {
			s.Family = f.family
			break
		}
	}
	return s
}

// schemaHasFn — turun yerli şema haritasından özellik (ve enum değeri) denetimi.
func schemaHasFn(schemas map[string]map[string]any) func(tool, prop, val string) bool {
	return func(tool, prop, val string) bool {
		props, _ := schemas[tool]["properties"].(map[string]any)
		p, ok := props[prop].(map[string]any)
		if !ok {
			return false
		}
		switch e := p["enum"].(type) {
		case []string:
			return containsStr(e, val)
		case []any:
			for _, v := range e {
				if v == val {
					return true
				}
			}
			return false
		}
		return true
	}
}

// chatSlotLineTR — SAF: niyet yuvalarının tek satırlık ÖNERİSİ; şemada
// karşılığı olmayan yuva yazılmaz. Boşsa "".
func chatSlotLineTR(s chatSlots, has func(tool, prop, val string) bool) string {
	if s.empty() || has == nil {
		return ""
	}
	type kv struct{ tool, prop, val, show string }
	cands := []kv{
		{"query_traces", "http_status", s.HTTPStatus, ""},
		{"query_logs", "severity", s.Severity, ""},
		{"query_logs", "order", s.Order, ""},
		{"query_logs", "text", s.Text, ""},
		{"query_logs", "match", s.Match, ""},
		{"query_logs", "exclude", s.Exclude, ""},
		{"query_traces", "attr_key", s.AttrKey, ""},
		{"query_traces", "attr_value", s.AttrValue, ""},
		{"query_metrics", "family", s.Family, ""},
	}
	// v0.10.2591 — döngü-önce karşılıkları (prod eval ev-mxbqr8i9-e2f4: 2583'te
	// find_traces / search_logs http_status, pod, order, severity aldı, ama
	// öneri satırı yalnız query_* adlıydı; döngü-önce turda o araçlar sunulmaz →
	// satır hiç yazılmıyor, model "status 429 olan çağrılar"da find_traces'i
	// çağırmıyordu). Klasik araç sunulduysa onun satırı yeter (çift öneri yok).
	if !has("query_traces", "service", "") && !has("query_logs", "service", "") {
		cands = append(cands,
			kv{mcptools.FindTracesName, "http_status", s.HTTPStatus, ""},
			kv{mcptools.FindTracesName, "pod", s.Pod, ""},
			kv{mcptools.SearchLogsV2Name, "severity", s.Severity, ""},
			kv{mcptools.SearchLogsV2Name, "order", s.Order, ""},
			kv{mcptools.SearchLogsV2Name, "words", s.Text, ""},
			kv{mcptools.SearchLogsV2Name, "match", s.Match, ""},
			kv{mcptools.SearchLogsV2Name, "exclude", s.Exclude, ""},
			kv{mcptools.SearchLogsV2Name, "pod", s.Pod, ""},
		)
		if s.AttrKey != "" && s.AttrValue != "" {
			b, _ := json.Marshal([]map[string]string{{"key": s.AttrKey, "value": clipRunes(s.AttrValue, 60)}})
			cands = append(cands, kv{mcptools.FindTracesName, "filters", s.AttrKey, string(b)})
		}
		if f := lfSlotMetric[s.Family]; f != "" {
			cands = append(cands, kv{mcptools.LFMetricChartName, "metric", f, ""})
		}
	}
	var order []string
	byTool := map[string][]string{}
	for _, c := range cands {
		if c.val == "" || !has(c.tool, c.prop, c.val) {
			continue
		}
		v := c.val
		switch {
		case c.show != "":
			v = c.show
		case c.prop == "text" || c.prop == "words" || c.prop == "exclude" || c.prop == "attr_value":
			v = fmt.Sprintf("%q", clipRunes(v, 60))
		}
		if _, ok := byTool[c.tool]; !ok {
			order = append(order, c.tool)
		}
		byTool[c.tool] = append(byTool[c.tool], c.prop+"="+v)
	}
	if len(order) == 0 {
		return ""
	}
	parts := make([]string, 0, len(order))
	for _, t := range order {
		parts = append(parts, t+" "+strings.Join(byTool[t], " "))
	}
	return "\n\nSORUDAN ÇIKAN YUVALAR — öneri (soruya uymuyorsa kullanma): " + strings.Join(parts, " · ")
}

// ── doldurmanın görünürlüğü ─────────────────────────────────────────────

// argFillKeys — SAF: bir çağrıda kapsamdan doldurulan argüman türleri
// (cosrelearn fills sırası) ve değerleri. win — dilim 8: bu turda sorudan
// çözülen pencerenin etiketi ("" = yok); pencere argümana sunucuca
// konduysa "window" olarak görünür.
func argFillKeys(tool string, a mcptools.ScopeApplied, win string) (keys, vals []string) {
	if !argFillTools[tool] {
		return nil, nil
	}
	w := ""
	if a.RangeS > 0 {
		w = win
	}
	for _, kv := range [][2]string{{"pod", a.Pod}, {"service", a.Service}, {"env", a.Env}, {"window", w}} {
		if kv[1] != "" {
			keys, vals = append(keys, kv[0]), append(vals, kv[1])
		}
	}
	return keys, vals
}

// annotateArgFill — SAF: doldurulan her argüman başarılı JSON nesnesi
// sonucunun `warnings` dizisine ("pod kapsamdan dolduruldu: …"). Alan
// sırası korunur; warnings yoksa `request`ten önce (yoksa sona) eklenir.
// Nesne değilse ya da doldurma yoksa aynen.
func annotateArgFill(tool, content string, a mcptools.ScopeApplied, win string) string {
	keys, vals := argFillKeys(tool, a, win)
	if len(keys) == 0 {
		return content
	}
	ws := make([]string, len(keys))
	for i := range keys {
		ws[i] = keys[i] + " kapsamdan dolduruldu: " + vals[i]
	}
	out, ok := appendJSONWarnings(content, ws)
	if !ok {
		return content
	}
	return out
}

// podBlindTools — uyarıda adı geçebilecek pod alan araçlar, öneri sırasıyla.
var podBlindTools = []string{mcptools.FindTracesName, mcptools.SearchLogsV2Name, "query_traces", "query_logs", "query_metrics"}

// podBlindNote — v0.10.2628 (prod eval ev-mxl9kuql detail-page-entity-errors;
// annotateEnvBlind emsali): turun doğrulanmış pod yuvası varken model pod
// ALAMAYAN servis düzeyi bir araç çağırırsa (service_health, problems …)
// sonucun `warnings` dizisine "pod'a daraltılmadı" yazılır; model servis
// rakamını pod'un rakamı sanmasın ve pod alan aracı çağırsın. Alışveriş
// başına en çok BİR kez; pod'lu bir okuma görüldüyse hiç. nil = kapalı.
type podBlindNote struct {
	pod, service string
	schemas      map[string]map[string]any
	tools        []string
	done         bool
}

// newPodBlindNote — slotPod turun öneri satırındaki pod (turnPodSlot); yalnız
// doğrulanmış kapsam pod'uyla aynıysa ve pod alan en az bir araç varsa kurulur.
func newPodBlindNote(slotPod string, sc toolScreenScope, schemas map[string]map[string]any) *podBlindNote {
	if !sc.ArgFill || sc.Pod == "" || !strings.EqualFold(slotPod, sc.Pod) {
		return nil
	}
	n := &podBlindNote{pod: sc.Pod, service: sc.PodService, schemas: schemas}
	for _, t := range podBlindTools {
		if schemaHasProp(schemas[t], "pod") && len(n.tools) < 2 {
			n.tools = append(n.tools, t)
		}
	}
	if len(n.tools) == 0 {
		return nil
	}
	return n
}

func schemaHasProp(schema map[string]any, prop string) bool {
	props, _ := schema["properties"].(map[string]any)
	_, ok := props[prop]
	return ok
}

// annotate — args çağrının GERÇEKTEN çalışan argümanı (doldurma sonrası).
// Uyarı yalnız: başarılı sonuç, araç pod almıyor, service argümanı pod'un
// servisi (bilinmiyorsa herhangi bir servis). nil alıcı → content aynen.
func (n *podBlindNote) annotate(tool string, args json.RawMessage, content string, isErr bool) string {
	if n == nil || n.done {
		return content
	}
	var m map[string]any
	_ = json.Unmarshal(args, &m)
	if strings.EqualFold(argStr(m, "pod"), n.pod) {
		n.done = true // pod'lu okuma yapıldı: uyarıya gerek kalmadı
		return content
	}
	svc := argStr(m, "service")
	if isErr || svc == "" || schemaHasProp(n.schemas[tool], "pod") || !schemaHasProp(n.schemas[tool], "service") ||
		(n.service != "" && !strings.EqualFold(svc, n.service)) {
		return content
	}
	out, ok := appendJSONWarnings(content, []string{"pod kapsamı uygulanmadı: bu araç pod'a daraltamaz, sonuç " + svc +
		" servisinin tamamı (pod=" + n.pod + " değil); pod'a özel veri için " + strings.Join(n.tools, " / ") + " pod=" + n.pod})
	if !ok {
		return content
	}
	n.done = true
	return out
}

// appendJSONWarnings — SAF: üst düzey JSON nesnesinin warnings dizisine ekler.
func appendJSONWarnings(content string, ws []string) (string, bool) {
	t := strings.TrimSpace(content)
	if !strings.HasPrefix(t, "{") {
		return "", false
	}
	dec := json.NewDecoder(strings.NewReader(t))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return "", false
	}
	var keys []string
	vals := map[string]json.RawMessage{}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return "", false
		}
		k, _ := kt.(string)
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return "", false
		}
		if _, dup := vals[k]; !dup {
			keys = append(keys, k)
		}
		vals[k] = raw
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return "", false
	}
	var prior []string
	if raw, ok := vals["warnings"]; ok && string(raw) != "null" {
		if json.Unmarshal(raw, &prior) != nil {
			return "", false
		}
	} else if !ok {
		at := len(keys)
		for i, k := range keys {
			if k == "request" {
				at = i
				break
			}
		}
		keys = append(keys[:at], append([]string{"warnings"}, keys[at:]...)...)
	}
	wb, err := json.Marshal(append(prior, ws...))
	if err != nil {
		return "", false
	}
	vals["warnings"] = wb
	var b strings.Builder
	b.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		kb, _ := json.Marshal(k)
		b.Write(kb)
		b.WriteByte(':')
		b.Write(vals[k])
	}
	b.WriteByte('}')
	return b.String(), true
}

// noteArgFills — alışverişin doldurma kaydı (loop_stop künyesi `fills`).
// nil-güvenli; tür kümesi birikir.
func (x *chatExchange) noteArgFills(tool string, a mcptools.ScopeApplied, win string) {
	keys, _ := argFillKeys(tool, a, win)
	if x == nil || len(keys) == 0 {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	set := map[string]bool{}
	for _, k := range strings.Split(x.loopShape.Fills, "+") {
		if k != "" {
			set[k] = true
		}
	}
	for _, k := range keys {
		set[k] = true
	}
	all := make([]string, 0, len(set))
	for k := range set {
		all = append(all, k)
	}
	sort.Strings(all)
	x.loopShape.Fills = strings.Join(all, "+")
}
