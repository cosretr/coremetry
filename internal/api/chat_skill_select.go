package api

// chat_skill_select.go — v0.10.2494 (cosre-convergence-audit dilim C9,
// kararlar K1 a ve K13 a): iki SAF, deterministik sınıflandırıcı. Model çağrısı
// yok. İkisi de bugün davranış sürer:
//
//  1. rankChatSkills — soru + ekran bağlamı + guided niyeti → öncelik sıralı
//     skill listesi (mcptools.Skills adları). Önce var olan deterministik
//     sinyaller: guided niyet yönlendiricisi (routeGuidedIntent, servis
//     listesi olmadan) ve onun token sinyalleri (hasLogSignal,
//     hasDeploySignal, …); eksik kalan yerde tek tablo (skillCueStems) Türkçe
//     + İngilizce kök. Sinyal yoksa boş. Döngü-önce turun skill kipi
//     (chat_skill_mode.go, `server`) etkin kümeyi bununla seçer.
//  2. chatWouldRoute — basit soru (tek metrik / durum / liste / selam) mı,
//     araştırma mı (neden / kıyas / kök neden / ne zaman başladı / ne
//     değişti / hangi servisler etkilendi / bu trace'i incele / bu hatayı
//     açıkla / olağan dışı): fast | investigation. Basit turda kısa düşünme
//     kararı okur (chat_fast_thinking.go).
//
// v0.10.2535 (chat-improvement dilim 10, operatör kararı 7): gölge kaydı
// (chat_skill_shadow.go, `skillShadow` ayarı) ve onun tek okuyucusu
// selectChatSkills kaldırıldı; seçim + ıska kaydını skill kipi yazar.

import (
	"strings"

	agentctx "github.com/cilcenk/coremetry/internal/ai/agent/context"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// skillSelectIn — seçicinin girdisi (hepsi turda zaten var olan değerler).
type skillSelectIn struct {
	Question string
	Page     *agentctx.PageContext
	// Intent — guided kademesinin döngüye devrettiği niyet (varsa). Boşsa
	// seçici yönlendiriciyi kendisi servis listesiz koşar.
	Intent guidedIntent
	// TraceFollowUp — v0.10.2600: döngü-önce trace takibi turu (panel öznesi
	// trace / span). traces ve logs skill'leri sorunun sinyalinden ÖNCE gelir:
	// explain_trace ve search_logs trace_id takibin ana okumasıdır; sinyal
	// skill'leri (pod, problem, sağlık) arkadan eklenir.
	TraceFollowUp bool
	// MsgTopic — soru bir kuyruk / topic adı taşıyor (sözcük sinyali olmadan).
	MsgTopic bool
	// ExcFollowUp — önceki turda istisna aracı başarıyla koştu (devam sorusu).
	ExcFollowUp bool
	// PodSlot — v0.10.2628: turun öneri satırı pod taşıyor (chat_slots.go
	// turnPodSlot: sorudaki pod adı ya da pod sayfasında yuva / hata sorusu).
	// Pod alan find_traces (traces) ve search_logs (logs) sunulmalı; yoksa
	// öneri satırı modele verilmemiş aracı önerir, sunucu doldurması da hiç
	// çalışmaz (prod eval ev-mxl9kuql detail-page-entity-errors: yalnız
	// health + metrics açıktı, cevap servis düzeyinde kaldı).
	PodSlot bool
}

// skillsByIntent — guided niyeti → skill'ler. Listede olmayan niyet (selam,
// konu dışı, öz-meta, sayfa açma) skill önermez; başka sinyal yoksa hepsi.
var skillsByIntent = map[guidedIntent][]string{
	guidedProblems:              {mcptools.SkillProblems},
	guidedMyProblems:            {mcptools.SkillProblems},
	guidedServiceHealth:         {mcptools.SkillHealth},
	guidedServiceHealthcheck:    {mcptools.SkillHealth},
	guidedServiceReport:         {mcptools.SkillHealth, mcptools.SkillProblems},
	guidedFamilyHealth:          {mcptools.SkillHealth},
	guidedMyServices:            {mcptools.SkillHealth},
	guidedTeamServices:          {mcptools.SkillHealth},
	guidedServiceSet:            {mcptools.SkillHealth},
	guidedTopErrorServices:      {mcptools.SkillHealth},
	guidedMyTopErrors:           {mcptools.SkillHealth},
	guidedTeamTopErrors:         {mcptools.SkillHealth},
	guidedTopErrorOps:           {mcptools.SkillHealth},
	guidedWindowCompare:         {mcptools.SkillHealth, mcptools.SkillChanges},
	guidedEndpointCandidates:    {mcptools.SkillHealth},
	guidedSlowTraces:            {mcptools.SkillTraces},
	guidedTraceSearch:           {mcptools.SkillTraces},
	guidedTraceByID:             {mcptools.SkillTraces},
	guidedSpanByID:              {mcptools.SkillTraces},
	guidedTraceDrill:            {mcptools.SkillTraces, mcptools.SkillLogs},
	guidedEndpointTraces:        {mcptools.SkillTraces},
	guidedFamilyTraces:          {mcptools.SkillTraces},
	guidedPairRequests:          {mcptools.SkillTraces, mcptools.SkillTopology},
	guidedCallPeriod:            {mcptools.SkillTraces, mcptools.SkillTopology},
	guidedFanout:                {mcptools.SkillTraces, mcptools.SkillTopology},
	guidedRequestID:             {mcptools.SkillTraces, mcptools.SkillLogs},
	guidedLogErrors:             {mcptools.SkillLogs},
	guidedLogField:              {mcptools.SkillLogs},
	guidedDeployImpact:          {mcptools.SkillChanges, mcptools.SkillHealth},
	guidedRootCause:             {mcptools.SkillHealth, mcptools.SkillTraces, mcptools.SkillChanges, mcptools.SkillTopology, mcptools.SkillProblems},
	guidedDBHealth:              {mcptools.SkillTopology},
	guidedMessagingHealth:       {mcptools.SkillTopology},
	guidedServiceTopology:       {mcptools.SkillTopology},
	guidedTraceTopology:         {mcptools.SkillTopology, mcptools.SkillTraces},
	guidedOutboundCall:          {mcptools.SkillTopology, mcptools.SkillHealth},
	guidedPodHealth:             {mcptools.SkillMetrics},
	guidedResourceInvestigation: {mcptools.SkillMetrics},
	guidedMetricChart:           {mcptools.SkillMetrics},
	guidedNamespaceServices:     {mcptools.SkillTopology},
	guidedFindEntity:            {mcptools.SkillTopology},
	guidedShiftSummary:          {mcptools.SkillProblems, mcptools.SkillChanges},
	guidedMyExceptions:          {mcptools.SkillProblems},
	guidedTeamExceptions:        {mcptools.SkillProblems},
	guidedServiceExceptions:     {mcptools.SkillProblems},
	guidedHowTo:                 {mcptools.SkillKnowledge},
}

// skillCueStems — yönlendiricinin token sinyallerinin kapsamadığı yerde tek
// tablo: skill → kök (token ÖNEKİ; Türkçe ekleri emer) Türkçe + İngilizce.
var skillCueStems = map[string][]string{
	mcptools.SkillHealth: {"hata", "error", "5xx", "500", "endpoint", "operasyon", "operation", "slo", "sla",
		"istek", "request", "rps", "throughput", "trafi", "servislerim", "takım", "team", "sağl", "health",
		"yavaş", "slow", "gecikme", "latency", "p99", "p95"},
	mcptools.SkillTraces: {"trace", "span", "çağrı", "istek", "request", "url", "sipariş", "siparis", "müşteri", "customer"},
	// v0.10.2513 — Türkçe ünsüz yumuşaması: "grafik" kökü "grafiğini"yi, "metrik" kökü "metriğini"yi,
	// "bellek" kökü "belleği"ni tutmuyordu ("p95 grafiğini göster" yalnız health seçiyor, grafik aracı
	// kataloğa girmiyordu). Kök, yumuşayan ünsüzden ÖNCE kesilir.
	mcptools.SkillMetrics: {"metri", "metric", "cpu", "memory", "belle", "ram", "disk", "heap", "jvm", "gc",
		"grafi", "chart", "çiz", "kaynak", "resource", "restart", "network", "kubernetes", "k8s", "namespace", "node"},
	mcptools.SkillChanges: {"değiş", "degis", "change", "versiyon", "version", "commit", "dünle", "dün", "yesterday"},
	mcptools.SkillTopology: {"bağımlı", "bagimli", "dependen", "topoloj", "topolog", "çağırıyor", "çağıran", "upstream",
		"downstream", "caller", "callee", "etkilen", "affect", "impact", "consumer", "producer", "lag", "kuyru", "queue"},
	mcptools.SkillProblems: {"anomal", "anormal", "olağan", "unusual", "olay", "event", "kök", "root"},
	// v0.10.2525 — belge arayan sözcük ("… için belge var mı?") sinyal vermiyordu: canlı kip varsayılan
	// kümeye (health + problems) düşüyor, belge arama aracı kataloğa girmiyordu. "document" kökü
	// "documentation"ı tutar; "docs" ayrı ("doc" kökü "docker"ı da tutardı).
	mcptools.SkillKnowledge: {"runbook", "doküman", "dokuman", "döküman", "belge", "kılavuz", "kilavuz", "yönerge",
		"yonerge", "prosedür", "prosedur", "procedure", "document", "docs", "wiki", "nedir", "kod", "code", "stack",
		"satır", "line", "repo", "rehber", "guide"},
}

// skillCueStemsSlots — chat_slots.go yuvalarının skill'i: query_traces
// http_status, query_logs order=oldest, query_metrics havuz / thread ailesi.
// Boşluk taşıyan kök İFADEDİR (containsPhrase, normalize metinde); boşluksuz
// kök token önekidir. Ayrı tablo: skillCueStems'in mevcut sonuçları değişmez.
var skillCueStemsSlots = map[string][]string{
	mcptools.SkillTraces: {"5xx", "4xx", "http status", "status code", "durum kodu", "http kodu"},
	mcptools.SkillLogs: {"ilk hata", "ilk ne zaman", "first error", "en eski", "earliest", "oldest", "ilk kez görül",
		"first seen"},
	mcptools.SkillMetrics: {"havuz", "pool", "datasource", "hikari", "thread", "hangi pod", "which pod", "bağlantı havuzu"},
}

// cueHit — SAF: kök tablosu satırı soruya uyuyor mu (ifade ya da token öneki).
func cueHit(msg string, toks []string, stems []string) bool {
	for _, s := range stems {
		if strings.Contains(s, " ") {
			if containsPhrase(msg, s) {
				return true
			}
		} else if tokenHasPrefix(toks, s) {
			return true
		}
	}
	return false
}

// skillCueSignals — yönlendiricinin SAF token sinyalleri → skill (yeniden
// kullanım; anlamları copilot_guided.go'da tanımlı ve testli).
var skillCueSignals = []struct {
	skill string
	hit   func(msg string, toks []string) bool
}{
	{mcptools.SkillHealth, func(_ string, t []string) bool { return hasHealthDomainSignal(t) || hasErrorSignal(t) }},
	{mcptools.SkillTraces, func(m string, _ []string) bool {
		return hasSlowTraceSignal(m) || extractTraceID(m) != "" || extractSpanID(m) != ""
	}},
	{mcptools.SkillLogs, func(_ string, t []string) bool { return hasLogSignal(t) }},
	{mcptools.SkillMetrics, func(_ string, t []string) bool { return hasPodSignal(t) }},
	{mcptools.SkillChanges, func(_ string, t []string) bool { return hasDeploySignal(t) || hasCompareSignal(t) }},
	{mcptools.SkillTopology, func(_ string, t []string) bool { return hasDBSignal(t) || hasMessagingSignal(t) }},
	{mcptools.SkillProblems, func(m string, t []string) bool {
		return hasProblemSignal(t) || hasExceptionWord(t) || hasShiftSignal(m, t)
	}},
	{mcptools.SkillKnowledge, func(_ string, t []string) bool { return hasHowToShape(t) }},
}

// skillsByPage — ekran → skill (pageContext.ts ROUTE_PAGES kimlikleri).
var skillsByPage = map[string][]string{
	"trace": {mcptools.SkillTraces}, "traces": {mcptools.SkillTraces}, "trace-compare": {mcptools.SkillTraces},
	"logs": {mcptools.SkillLogs}, "explore": {mcptools.SkillLogs},
	"metrics": {mcptools.SkillMetrics}, "dashboard": {mcptools.SkillMetrics},
	"clusters": {mcptools.SkillMetrics}, "pod": {mcptools.SkillMetrics}, "hosts": {mcptools.SkillMetrics}, "entity": {mcptools.SkillMetrics},
	"problems": {mcptools.SkillProblems}, "anomalies": {mcptools.SkillProblems}, "inbox": {mcptools.SkillProblems},
	"exceptions": {mcptools.SkillProblems}, "errors": {mcptools.SkillProblems}, "incidents": {mcptools.SkillProblems}, "incident": {mcptools.SkillProblems},
	"rollouts": {mcptools.SkillChanges}, "events": {mcptools.SkillChanges},
	"service-map": {mcptools.SkillTopology}, "topology": {mcptools.SkillTopology}, "messaging": {mcptools.SkillTopology},
	"databases": {mcptools.SkillTopology}, "database": {mcptools.SkillTopology}, "slow-queries": {mcptools.SkillTopology},
	"statement": {mcptools.SkillTopology}, "external": {mcptools.SkillTopology},
	"service": {mcptools.SkillHealth}, "services": {mcptools.SkillHealth}, "endpoints": {mcptools.SkillHealth},
	"endpoint": {mcptools.SkillHealth}, "slos": {mcptools.SkillHealth},
	"runbooks": {mcptools.SkillKnowledge}, "runbook": {mcptools.SkillKnowledge},
}

// rankChatSkills — SAF (v0.10.2501, loop-first-spec 1.3 madde 3 ve 6): sorunun
// KENDİ sinyalinden gelen skill'ler, ÖNCELİK sırasıyla: guided niyeti, sinyal
// işlevleri, kök tablosu, sayfa; eşitlikte kayıt sırası. Sinyal yoksa boş
// ("hepsi" dalı yok).
func rankChatSkills(in skillSelectIn) []string {
	return rankChatSkillsWith(in, skillCueStemsSlots)
}

// rankChatSkillsWith — rankChatSkills gövdesi; slotCues nil = yuva sinyalleri
// yok (chat_slots_test.go önce / sonra ölçümü). Yuva sinyali: sorudan HTTP
// durumu çıkarsa traces, order=oldest çıkarsa logs, aile çıkarsa metrics,
// pod yuvası varsa (PodSlot) traces + logs.
func rankChatSkillsWith(in skillSelectIn, slotCues map[string][]string) []string {
	msg := normalizeGuidedMsg(in.Question)
	toks := guidedTokens(msg)
	hit := map[string]bool{}
	var out []string
	add := func(ss ...string) {
		for _, n := range mcptools.SkillNames() { // eşitlikte kayıt sırası
			if containsStr(ss, n) && !hit[n] {
				hit[n] = true
				out = append(out, n)
			}
		}
	}
	if chatListAsk(in.Question, in.Page) {
		add(skillsByPage[in.Page.Page]...) // "hangisinde sorun var": ekrandaki liste (chat_page_list.go)
	}
	if in.TraceFollowUp {
		add(mcptools.SkillTraces, mcptools.SkillLogs)
	}
	if pastedErrorAsk(in.Question) {
		add(mcptools.SkillProblems) // istisna grubu araçları: yapıştırılan hata önce orada aranır
	}
	if in.ExcFollowUp {
		add(mcptools.SkillProblems) // "kodda nereden geliyor", "stack trace'ini göster": istisna araçları sunulmalı
	}
	if in.MsgTopic || messagingFleetAsk(in.Question) {
		add(mcptools.SkillTopology)
	}
	intent := in.Intent
	if intent == guidedNone && strings.TrimSpace(msg) != "" {
		intent = routeGuidedIntent(in.Question, nil, nil, nil, "").Intent
	}
	add(skillsByIntent[intent]...)
	for _, c := range skillCueSignals {
		if c.hit(msg, toks) {
			add(c.skill)
		}
	}
	for _, skill := range mcptools.SkillNames() {
		if tokenHasPrefix(toks, skillCueStems[skill]...) || cueHit(msg, toks, slotCues[skill]) {
			add(skill)
		}
	}
	if slotCues != nil {
		sl := extractChatSlots(in.Question)
		for _, c := range []struct {
			on    bool
			skill string
		}{{sl.HTTPStatus != "", mcptools.SkillTraces}, {sl.Order != "", mcptools.SkillLogs}, {sl.Family != "", mcptools.SkillMetrics},
			{in.PodSlot, mcptools.SkillTraces}, {in.PodSlot, mcptools.SkillLogs}} {
			if c.on {
				add(c.skill)
			}
		}
	}
	if p := in.Page; p != nil {
		add(skillsByPage[p.Page]...)
		if p.TraceID != "" || p.SpanID != "" {
			add(mcptools.SkillTraces)
		}
		if p.ProblemID != "" || p.ExceptionID != "" || p.AnomalyID != "" {
			add(mcptools.SkillProblems)
		}
	}
	return out
}

// Yönlendirme sınıfı değerleri (K13 a; kapalı küme).
const (
	wouldRouteFast          = "fast"
	wouldRouteInvestigation = "investigation"
)

// investigationPhrases — araştırma kalıpları (normalize metinde, kelime
// sınırlı ifade). Token kökleri aşağıda.
var investigationPhrases = []string{
	"kök neden", "root cause", "ne zaman başla", "when did", "since when", "ne değişti", "what changed",
	"neler değişti", "bu trace", "this trace", "bu hata", "this error", "bu exception", "this exception",
	"olağan dışı", "ani artış", "which services", "hangi servisler",
}

// investigationStems — token önekleri: kıyas, etkilenme, anomali, açıklama,
// inceleme (Türkçe ekleri emer).
var investigationStems = []string{
	"etkilen", "affected", "impact", "anomal", "anormal", "olağandışı", "unusual", "spike", "sıçra",
	"açıkla", "explain", "incele", "inspect", "investigat", "araştır", "başladı", "rca",
}

// chatWouldRoute — SAF: fast | investigation. Neden / kıyas / kök neden / ne
// zaman başladı / ne değişti / etkilenen servisler / trace incele / hata
// açıkla / olağan dışı → investigation; geri kalan (tek metrik, durum, liste,
// selam) fast.
func chatWouldRoute(question string) string {
	msg := normalizeGuidedMsg(question)
	toks := guidedTokens(msg)
	if hasWhySignal(toks) || hasCompareSignal(toks) || extractTraceID(msg) != "" || tokenHasPrefix(toks, investigationStems...) {
		return wouldRouteInvestigation
	}
	for _, p := range investigationPhrases {
		if containsPhrase(msg, p) {
			return wouldRouteInvestigation
		}
	}
	return wouldRouteFast
}
