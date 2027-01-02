package api

// chat_fixed_questions.go — arayüzün kendi sunduğu sorular (karşılama çipleri,
// takipler, sayfa soruları). Metni belli olan soruda okumayı sunucu önden
// yapar, model yalnız anlatır: "Açık problemlerin kök nedeni?" her Problem için
// ayrı okuma yapıp turları bitiriyor, cevapsız kalıyordu. Eşleşme metne değil
// kısa soru şekline bakar, elle yazan da yararlanır; ek koşul (deploy, kıyas,
// pod, endpoint …) taşıyan serbest soru modele gider.

import (
	"context"
	"strings"

	agentctx "github.com/cilcenk/coremetry/internal/ai/agent/context"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

const (
	opHealthToolName = "get_operation_health"
	// fleetEndpointShown — filo endpoint sorusunda modele giden satır.
	fleetEndpointShown = 10
)

// fixedMaxWords — bundan uzun soru ek koşul taşır.
const fixedMaxWords = 8

// fixedQuestion — SAF plan. Narrate: okuma sorunun tamamını cevaplar, model ilk
// turda araç çağırmadan anlatır.
type fixedQuestion struct {
	Tool    string
	Args    map[string]any
	Narrate bool
	Places  bool // list_services: cluster × namespace dökümü (ctx işareti)
}

// withoutTeamName — SAF: sorudan takımın adı çıkar ("team-orion" tanımlayıcı sayılmasın).
func withoutTeamName(q, team string) (string, bool) {
	for _, norm := range []func(string) string{normalizeGuidedMsg, chstore.NormTeamName} { // ikincisi ı/i farkını da eşler
		text, name := norm(q), norm(team)
		if name == "" {
			return q, false
		}
		if i := indexBounded(text, name); i >= 0 {
			return text[:i] + " " + text[i+len(name):], true
		}
	}
	return q, false
}

// fixedQuestionPlan — SAF: sunulan soruların okuması (ok=false → akış aynen).
func fixedQuestionPlan(in subjectPrefetchIn, service string, rangeS int64) (fixedQuestion, bool) {
	none := fixedQuestion{}
	if in.Topic != "" || in.Explained != nil || in.Baseline != "" && !baselineEndpointAsk(in, service) {
		return none, false
	}
	if f, ok := tracesPagePlan(in.Page, in.Question, rangeS); ok {
		return f, true
	}
	if f, ok := answerFixedPlan(in, service, rangeS); ok { // chat_answers.go
		return f, true
	}
	toks := guidedTokens(normalizeGuidedMsg(in.Question))
	if service == "" || !dbNameInText(in.Question, service) {
		if by := fleetEndpointSort(in.Question); by != "" {
			a := map[string]any{"range_s": rangeS, "sort": by, "limit": fleetEndpointShown}
			if service != "" && !scopeWiderThanPage(in.Question) { // servis sayfasında soru o servisin endpoint'leridir
				a["service"] = service
			}
			return fixedQuestion{Tool: opHealthToolName, Args: a, Narrate: narrateWords(in, toks, endpointWordsFor(in), false)}, true
		}
		if a, ok := hostAskArgs(in.Question); ok {
			a["range_s"] = rangeS
			return fixedQuestion{Tool: mcptools.ListHostsName, Args: a, Narrate: narrateWords(in, toks, hostAskWords, false)}, true
		}
	}
	rest, named := withoutTeamName(in.Question, in.Team)
	low := normalizeGuidedMsg(rest)
	toks = guidedTokens(low)
	named = named && tokenHasPrefix(toks, "takım", "takim", "ekip", "ekib", "team", "servisler")
	if len(toks) == 0 || len(toks) > fixedMaxWords || hasHowToShape(toks) || hasLogSignal(toks) || extractTraceID(low) != "" ||
		scopeExtraWord(toks) || externalHostsAsk(rest) {
		return none, false
	}
	inText := service != "" && dbNameInText(rest, service)
	if !inText && namesIdentifier(rest) {
		return none, false
	}
	args := func(kv ...any) map[string]any {
		m := map[string]any{"range_s": rangeS}
		if in.Env != "" {
			m["env"] = in.Env
		}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	}
	deploy, why := hasDeploySignal(toks), hasWhySignal(toks)
	switch {
	case service != "" && deploy && tokenHasPrefix(toks, "etki"): // "Son deploy X servisini etkiledi mi?"
		return fixedQuestion{Tool: mcptools.LFCompareWindowsName, Args: args("service", service, "baseline", "deploy"), Narrate: true}, true
	case deploy:
		return none, false
	case service != "" && hasErrorSignal(toks) && tokenHasPrefix(toks, "nereden", "nerden"): // "X hataları nereden geliyor?"
		return fixedQuestion{Tool: mcptools.LFProblemsName, Args: args("service", service, "view", "root_cause"), Narrate: false}, true
	case inText:
		return none, false
	}
	if in.Team != "" && (named || hasTeamSelfSignal(toks)) {
		if v := teamViewAsk(low, toks, in.WindowStated); v != "" {
			return fixedQuestion{Tool: mcptools.LFTeamOverviewName, Args: args("team", in.Team, "view", v), Narrate: narrateWords(in, toks, teamAskWords, true)}, true
		}
		return none, false
	}
	if hasTeamWord(toks) || hasTeamSelfSignal(toks) { // takım bilinmiyor: sorulur
		return none, false
	}
	plural := tokenHasPrefix(toks, "servisler", "services")
	switch {
	case !why && service == "" && leastServiceAsk(rest): // "En az hata veren 5 servis?"
		return fixedQuestion{Tool: "list_services", Args: args("limit", askedServiceCount(rest)), Narrate: wordsCovered(in, toks, leastAskWords, true)}, true
	case why && !in.WindowStated && tokenHasPrefix(toks, "problemler", "sorunlar", "alarmlar", "problems") && !asksOneProblem(rest):
		a := args("view", "root_cause")
		if service != "" && !scopeWiderThanPage(rest) {
			a["service"] = service
		}
		return fixedQuestion{Tool: mcptools.LFProblemsName, Args: a, Narrate: narrateWords(in, toks, problemAskWords, true)}, true
	case why:
		return none, false
	case plural && hasTok(toks, "en") && worstErrorWord(toks) && !hasLatencyAsk(low): // "Şu an en sorunlu servisler hangileri?"
		return fixedQuestion{Tool: mcptools.LFTopErrorsName, Args: args("breakdown", "services"), Narrate: narrateWords(in, toks, serviceAskWords, true)}, true
	case plural && hasTok(toks, "en") && !leastAsk(toks) && serviceSortAsk(rest) == "p99_ms" && !hasErrorSignal(toks) && !fleetSlowedAsk(rest): // "En yavaş servisler?"
		return fixedQuestion{Tool: "list_services", Args: args("limit", fleetSlowShown), Narrate: narrateWords(in, toks, serviceAskWords, true)}, true
	}
	return none, false
}

// Okumanın tamamını karşıladığı soruların sözcükleri. Soruda bunların dışında
// bir söz varsa (neden, grafik, kim çağırıyor, kafka, çözülen, başka ortam)
// okuma yine yapılır ama araçlar kapanmaz: daraltmayı ya da ikinci işi okuma
// taşımıyor.
var (
	askFillers = []string{"en", "çok", "hangi", "hangisi", "hangileri", "ne", "neler", "neleri", "nedir", "var", "mı", "mi", "mu", "mü", "şu", "an", "anda", "bu", "son",
		"saat", "saatte", "saatteki", "saatin", "dakika", "dakikada", "gün", "günde", "listele", "göster", "getir", "söyle", "sırala", "bana", "bir", "olan", "olanlar", "ilk", "top", "tane", "açık", "aktif", "pencerede", "penceredeki",
		"ler", "lar", "leri", "ları", "lerin", "ların", "i", "ı", "u", "ü", "si", "sı", "su", "in", "ın", "un", "ün", "nin", "nın", "nun", "nün", "deki", "daki", "de", "da"}
	errorAskStems    = []string{"hata", "error", "sorunlu", "oran", "yüzde"}
	errorAskVerbs    = []string{"veren", "verenler", "alan", "alanlar", "üreten", "üretenler", "yüksek"}
	slowAskStems     = []string{"yavaş", "gecik", "latency", "p99"}
	endpointAskWords = askWords{append([]string{"endpoint", "http", "çağrı", "çağrıl", "istek", "trafik", "kullanıl", "yoğun", "kötüleş", "bozul"}, append(errorAskStems, slowAskStems...)...), errorAskVerbs}
	serviceAskWords  = askWords{append([]string{"servis", "service"}, append(errorAskStems, slowAskStems...)...), errorAskVerbs}
	hostAskWords     = askWords{[]string{"sunucu", "host", "makine", "server", "windows", "linux", "disk", "bellek", "belleğ", "memory", "cpu", "işlemci", "dolu", "dolmu", "dolan", "dolmak", "kullanım", "yüksek", "yoğun", "doluyor"}, []string{"ram", "rami", "ramleri", "nasıl", "durumu", "yer", "yeri", "az", "kalan", "kaldı", "kalmış"}}
	problemAskWords  = askWords{[]string{"problem", "sorunlar", "alarmlar", "neden", "sebep", "sebeb"}, []string{"kök", "niye"}}
	teamAskWords     = askWords{append([]string{"takım", "takim", "ekip", "ekib", "team", "servis", "service", "problem", "sorun", "alarm", "exception", "istisna", "sağlı"}, errorAskStems...), append([]string{"benim", "bizim", "teknik", "nasıl", "durumu", "durumda", "iyi"}, errorAskVerbs...)}
)

// askWords — konu sözcükleri: kök (ek alır) ve aynen.
type askWords struct{ stems, exact []string }

// narrateWords — SAF: sorunun bütün sözcükleri tanınıyor mu. envCarried: okuma
// turun ortamını taşıyor, adının geçmesi daraltma eksiği değildir.
func narrateWords(in subjectPrefetchIn, toks []string, w askWords, envCarried bool) bool {
	return !leastAsk(toks) && wordsCovered(in, toks, w, envCarried)
}

func wordsCovered(in subjectPrefetchIn, toks []string, w askWords, envCarried bool) bool {
	if repeatAskRe.MatchString(normalizeGuidedMsg(in.Question)) {
		return false
	}
	env := ""
	if envCarried {
		env = strings.ToLower(in.Env)
	}
	for _, t := range toks {
		t = strings.Trim(t, ".-_")
		switch {
		case t == "", isDigitsOnly(t), hasTok([]string{t}, askFillers...), hasTok([]string{t}, w.exact...), tokenHasPrefix([]string{t}, w.stems...):
		case in.WindowStated && hasTok([]string{t}, "dün", "dünkü", "bugün", "bugünkü"):
		case env != "" && (t == env || strings.HasPrefix(t, "ortam")):
		default:
			return false
		}
	}
	return true
}

// minAmountWords — "en az bir / 100": alt sınırın sayısı.
var minAmountWords = []string{"bir", "iki", "üç", "dört", "beş", "altı", "yedi", "sekiz", "dokuz", "on", "yirmi", "otuz", "kırk", "elli", "yüz", "yüzde", "bin", "birkaç", "birer"}

// minAmountAt — SAF: toks[i:] "en az <sayı>" ile mi başlıyor.
func minAmountAt(toks []string, i int) bool {
	return i+2 < len(toks) && toks[i] == "en" && toks[i+1] == "az" &&
		(toks[i+2][0] >= '0' && toks[i+2][0] <= '9' || hasTok(toks[i+2:i+3], minAmountWords...))
}

// minAmountAsk — SAF: "en az 100 hata veren servisler".
func minAmountAsk(toks []string) bool {
	for i := range toks {
		if minAmountAt(toks, i) {
			return true
		}
	}
	return false
}

// leastAsk — SAF: "en az hata veren", "en sorunsuz": sıra tersinedir. "en az
// 100 hata veren" alt sınırdır, tersine çevirmez.
func leastAsk(toks []string) bool {
	for i, t := range toks {
		if t != "en" || i+1 >= len(toks) {
			continue
		}
		if minAmountAt(toks, i) {
			continue
		}
		if hasTok(toks[i+1:i+2], "az", "düşük", "iyi", "sağlıklı", "hızlı", "temiz") {
			return true
		}
	}
	return tokenHasPrefix(toks, "sorunsuz", "hatasız")
}

// worstErrorWord — SAF: "en sorunlu", "en hatalı", "en çok hata veren".
func worstErrorWord(toks []string) bool {
	return !leastAsk(toks) && worstErrorStem(toks)
}

func worstErrorStem(toks []string) bool {
	return tokenHasPrefix(toks, "sorunlu", "hatalı") || hasErrorSignal(toks) && tokenHasPrefix(toks, "veren", "alan", "üreten", "çok")
}

// scopeExtraWord — SAF: soru kısa şeklin dışında bir şey istiyor.
func scopeExtraWord(toks []string) bool {
	return tokenHasPrefix(toks, "endpoint", "operasyon", "pod", "sorgu", "query", "veritaban", "kuyru", "topic", "trace", "span", "grafi", "trend",
		"karşılaş", "kıyas", "kaç", "kim", "slo", "trafik", "istek", "cpu", "bellek", "memory", "düne", "göre", "sonra", "önce", "harici", "dışında", "hariç") || hasTok(toks, "ve", "ile")
}

// teamViewAsk — SAF: takım sorusunun görünümü ("" = kısa şekil değil).
func teamViewAsk(low string, toks []string, windowStated bool) string {
	services := tokenHasPrefix(toks, "servis", "service")
	switch {
	case hasExceptionWord(toks) || strings.Contains(low, "teknik hata"):
		return "exceptions"
	case hasLatencyAsk(low):
		return ""
	case services && hasTok(toks, "en") && worstErrorWord(toks):
		return "top_errors"
	case hasProblemSignal(toks) && !windowStated && !tokenHasPrefix(toks, "sorunlu"):
		return "problems"
	case hasErrorSignal(toks) || hasProblemSignal(toks) || hasWhySignal(toks) || tokenHasPrefix(toks, "hangi"):
		return ""
	case services && hasHealthSignal(toks):
		return "services"
	}
	return ""
}

// ── sayfanın kendi soruları ──────────────────────────────────────────

// tracesPagePlan — SAF: Traces sayfasındaki trace listesi sorusu sayfanın
// süzgeciyle okunur. Taşınamayan süzgeç sonuca yazılır, sessizce düşmez.
func tracesPagePlan(p *agentctx.PageContext, q string, rangeS int64) (fixedQuestion, bool) {
	if !tracesPageAsk(p, q) || traceConceptAsk(q) {
		return fixedQuestion{}, false
	}
	low := normalizeGuidedMsg(q)
	toks := guidedTokens(low)
	a := map[string]any{"range_s": min(rangeS, 6*3600), "limit": fleetSlowShown}
	if env := concreteEnv(p.Env); env != "" {
		a["env"] = env
	}
	if p.Service != "" {
		a["service"] = p.Service
	}
	if hasLatencyAsk(low) {
		a["sort_by"] = "slowest"
	}
	if hasErrorSignal(toks) {
		a["status"] = "error"
	}
	var filters []map[string]any
	for _, f := range p.Filters {
		op := map[string]string{"=": "eq", "!=": "ne", "IN": "in", "EXISTS": "exists"}[strings.ToUpper(strings.TrimSpace(f.Op))]
		switch key := strings.ToLower(strings.TrimSpace(f.K)); {
		case (key == "service.name" || key == "service" || key == "service_name") && len(f.V) > 0 && (op == "eq" || op == "in") && p.Service == "":
			a["services"] = f.V
		case key == "status" && op == "eq" && len(f.V) == 1 && strings.EqualFold(f.V[0], "error"):
			a["status"] = "error"
		case op != "" && len(filters) < 3 && (op == "exists" || len(f.V) > 0) && key != "root":
			filters = append(filters, map[string]any{"key": f.K, "op": op, "values": f.V})
		}
	}
	if len(filters) > 0 {
		a["filters"] = filters
	}
	return fixedQuestion{Tool: mcptools.FindTracesName, Args: a}, true
}

// traceConceptAsk — SAF: trace'in kendisini ya da toplanmasını soran soru
// ("trace nedir", "örnekleme oranı kaç", "neden gecikmeli geliyor"): cevabı
// sayfadaki liste değildir.
func traceConceptAsk(q string) bool {
	toks := guidedTokens(normalizeGuidedMsg(q))
	return hasTok(toks, "nedir") && len(toks) <= 3 && !hasTok(toks, "en", "bu") || hasTok(toks, "demek") ||
		tokenHasPrefix(toks, "örnekle", "sampling", "sakla", "retention", "yarar", "gecikmeli", "geliyor", "gelmiyor", "gelmedi", "kaybol")
}

// pageFiltersLeft — SAF: tracesPagePlan'ın taşıyamadığı süzgeçler.
func pageFiltersLeft(p *agentctx.PageContext, args map[string]any) []string {
	var out []string
	if s := strings.TrimSpace(p.Search); s != "" {
		out = append(out, "arama: "+s)
	}
	kept, _ := args["filters"].([]map[string]any)
	for _, f := range p.Filters {
		key := strings.ToLower(strings.TrimSpace(f.K))
		carried := args["services"] != nil && strings.HasPrefix(key, "service") || args["status"] == "error" && key == "status"
		for _, k := range kept {
			carried = carried || k["key"] == f.K
		}
		if !carried {
			out = append(out, strings.TrimSpace(f.K+" "+f.Op+" "+strings.Join(f.V, ", ")))
		}
	}
	return out
}

// tracesPageAsk — SAF: Traces sayfasında, sayfadaki trace'leri soran soru.
func tracesPageAsk(p *agentctx.PageContext, q string) bool {
	if p == nil || p.Page != "traces" || p.TraceID != "" || teamShapedQuestion(q) || namesIdentifier(q) {
		return false
	}
	low := normalizeGuidedMsg(q)
	toks := guidedTokens(low)
	return tokenHasPrefix(toks, "trace") && extractTraceID(low) == "" && !hasHowToShape(toks) && !hasLogSignal(toks) &&
		!hasTeamWord(toks) && !tokenHasPrefix(toks, "servisin", "servisler")
}

// pageOwnWords — sayfa türü → sayfanın kendi nesnesinin adları.
var pageOwnWords = map[string][]string{
	"endpoints": {"endpoint", "uç"}, "databases": {"veritaban", "database"}, "database": {"veritaban", "sorgu"},
	"statement": {"sorgu", "ifade"}, "slow-queries": {"sorgu", "ifade"}, "messaging": {"topic", "kuyru"},
}

// pageOwnAsk — SAF: soru açık sayfanın listesini soruyor; cevabı sayfanın
// süzgecidir, takım sorulmaz.
func pageOwnAsk(p *agentctx.PageContext, q string) bool {
	if tracesPageAsk(p, q) {
		return true
	}
	if p == nil || teamShapedQuestion(q) {
		return false
	}
	words := pageOwnWords[p.Page]
	toks := guidedTokens(normalizeGuidedMsg(q))
	return len(words) > 0 && tokenHasPrefix(toks, words...) && !hasTeamWord(toks)
}

// narrateOnlyPlan — hazır sorunun okuması bittiyse ilk tur araçsız anlatım;
// sonraki turlar (model boş döndü, doğrulama istedi) serbesttir.
func narrateOnlyPlan(in stepInput, p stepPlan) stepPlan {
	if in.V2 == nil || !in.V2.NarrateOnly || in.Kind != stepNormal || in.State.Round > 0 {
		return p
	}
	p.SystemAddendum += copilot.ChatNarrateOnlyAddendum()
	p.Ctx = withCtx(p.Ctx, copilot.WithNoToolCalls)
	return p
}

// withFixedQuestion — okuma öncesi bağlam: sayfa sorusu yalnız bu çağrıda
// takımsız okunur (sayfanın gösterdiği liste); modelin kendi trace araması
// kapsam istemeye devam eder.
func withFixedQuestion(ctx context.Context, p *agentctx.PageContext, f fixedQuestion) context.Context {
	if f.Places {
		return mcptools.WithServicePlaces(ctx)
	}
	if f.Tool != mcptools.FindTracesName || p == nil {
		return ctx
	}
	return mcptools.WithPageTraces(ctx, pageFiltersLeft(p, f.Args))
}
