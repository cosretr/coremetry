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
	if in.Topic != "" || in.Baseline != "" || in.Explained != nil {
		return none, false
	}
	if f, ok := tracesPagePlan(in.Page, in.Question, rangeS); ok {
		return f, true
	}
	if service == "" || !dbNameInText(in.Question, service) {
		if by := fleetEndpointSort(in.Question); by != "" {
			a := map[string]any{"range_s": rangeS, "sort": by, "limit": fleetEndpointShown}
			if service != "" && !scopeWiderThanPage(in.Question) { // servis sayfasında soru o servisin endpoint'leridir
				a["service"] = service
			}
			return fixedQuestion{opHealthToolName, a, true}, true
		}
		if a, ok := hostAskArgs(in.Question); ok {
			a["range_s"] = rangeS
			return fixedQuestion{mcptools.ListHostsName, a, true}, true
		}
	}
	rest, named := withoutTeamName(in.Question, in.Team)
	low := normalizeGuidedMsg(rest)
	toks := guidedTokens(low)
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
		return fixedQuestion{mcptools.LFCompareWindowsName, args("service", service, "baseline", "deploy"), true}, true
	case deploy:
		return none, false
	case service != "" && hasErrorSignal(toks) && tokenHasPrefix(toks, "nereden", "nerden"): // "X hataları nereden geliyor?"
		return fixedQuestion{mcptools.LFProblemsName, args("service", service, "view", "root_cause"), false}, true
	case inText:
		return none, false
	}
	if in.Team != "" && (named || hasTeamSelfSignal(toks)) {
		if v := teamViewAsk(low, toks, in.WindowStated); v != "" {
			return fixedQuestion{mcptools.LFTeamOverviewName, args("team", in.Team, "view", v), true}, true
		}
		return none, false
	}
	if hasTeamWord(toks) || hasTeamSelfSignal(toks) { // takım bilinmiyor: sorulur
		return none, false
	}
	plural := tokenHasPrefix(toks, "servisler", "services")
	switch {
	case why && !in.WindowStated && tokenHasPrefix(toks, "problemler", "sorunlar", "alarmlar", "problems") && !asksOneProblem(rest):
		a := args("view", "root_cause")
		if service != "" && !scopeWiderThanPage(rest) {
			a["service"] = service
		}
		return fixedQuestion{mcptools.LFProblemsName, a, true}, true
	case why:
		return none, false
	case plural && hasTok(toks, "en") && worstErrorWord(toks) && !hasLatencyAsk(low): // "Şu an en sorunlu servisler hangileri?"
		return fixedQuestion{mcptools.LFTopErrorsName, args("breakdown", "services"), true}, true
	case plural && hasTok(toks, "en") && serviceSortAsk(rest) == "p99_ms" && !hasErrorSignal(toks) && !fleetSlowedAsk(rest): // "En yavaş servisler?"
		return fixedQuestion{"list_services", map[string]any{"range_s": rangeS, "limit": fleetSlowShown}, true}, true
	}
	return none, false
}

// worstErrorWord — SAF: "en sorunlu", "en hatalı", "en çok hata veren".
func worstErrorWord(toks []string) bool {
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
	if !tracesPageAsk(p, q) {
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
	if f.Tool != mcptools.FindTracesName || p == nil {
		return ctx
	}
	return mcptools.WithPageTraces(ctx, pageFiltersLeft(p, f.Args))
}
