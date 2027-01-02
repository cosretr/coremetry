package api

// chat_answers.go — QA turu (2027-01-02): cevabı sunucunun hazırladığı sorular
// (cluster × namespace dökümü, problem geçmişi, A'dan B'ye yol, en az hata) ve
// bir penceresi boş kıyas.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/mcptools"
)

// chatQuestionHint — SAF: sorunun araca sunucudan geçen bilgisi.
func chatQuestionHint(q string, windowStated bool, rangeS int64, baseline string, loc *time.Location) mcptools.ChatQuestion {
	h := mcptools.ChatQuestion{Text: q, Loc: loc}
	if windowStated && rangeS > 0 {
		h.Window = time.Duration(rangeS) * time.Second
	}
	if baseline != "" && baseline != "previous" { // önceki eşit pencere okumanın kendi tabanıdır
		h.EndpointShift = flowBaselineShift(baseline, rangeS)
	}
	return h
}

// narrateOnlyTurn — hazır okumanın anlatım turu mu (narrateOnlyPlan ile aynı koşul).
func narrateOnlyTurn(ctx context.Context, round int) bool {
	p := v2LoopPlanFrom(ctx)
	return p != nil && p.NarrateOnly && round == 0
}

// ── hazır sorular ────────────────────────────────────────────────────

const problemHistoryRangeS = 604800

// answerFixedPlan — SAF: kısa şekil kapılarından (kelime sayısı, "önce") önce
// bakılan iki soru.
func answerFixedPlan(in subjectPrefetchIn, service string, rangeS int64) (fixedQuestion, bool) {
	if _, ok := mcptools.ServiceThresholdAsk(in.Question); ok && !mcptools.ThresholdScoped(in.Question) && !hasTeamSelfSignal(guidedTokens(normalizeGuidedMsg(in.Question))) && !hasWhySignal(guidedTokens(normalizeGuidedMsg(in.Question))) {
		a := map[string]any{"range_s": rangeS} // "hata oranı %5 üstü servisler": eşiği sunucu uygular (mcptools service_threshold.go)
		if in.Env != "" {
			a["env"] = in.Env
		}
		return fixedQuestion{Tool: "list_services", Args: a}, true
	}
	toks := guidedTokens(normalizeGuidedMsg(in.Question))
	if placesAsk(toks) && wordsCovered(in, toks, placesAskWords, false) {
		return fixedQuestion{Tool: "list_services", Args: map[string]any{"range_s": rangeS}, Narrate: true, Places: true}, true
	}
	if back := problemsThenAsk(in.Question, toks); back > 0 {
		a := map[string]any{"view": "window_events", "range_s": back}
		if service != "" {
			a["service"] = service
		}
		return fixedQuestion{Tool: mcptools.LFProblemsName, Args: a}, true
	}
	if service != "" && problemHistoryAsk(in.Question, toks) && (!namesIdentifier(in.Question) || dbNameInText(in.Question, service)) {
		if !in.WindowStated {
			rangeS = problemHistoryRangeS
		}
		return fixedQuestion{Tool: mcptools.LFProblemsName, Args: map[string]any{"service": service, "view": "window_events", "range_s": rangeS}}, true
	}
	return fixedQuestion{}, false
}

var thenAskRe = regexp.MustCompile(`(dün|geçen hafta) bu saat`)

// problemsThenAsk — SAF: "dün bu saatte kaç problem vardı" → kaç saniye geri.
// Cevap o pencerenin open_at_window_start sayısıdır; model son 3 saati okuyup
// bugünküleri düne sayıyordu. 0 = bu soru değil.
func problemsThenAsk(q string, toks []string) int64 {
	m := thenAskRe.FindStringSubmatch(normalizeGuidedMsg(q))
	if m == nil || !tokenHasPrefix(toks, "problem") || !tokenHasPrefix(toks, "kaç", "hangi", "var", "açık") || hasWhySignal(toks) {
		return 0
	}
	if m[1] == "dün" {
		return 86400
	}
	return 604800
}

var placesAskWords = askWords{[]string{"cluster", "küme", "namespace", "servis", "service", "çalış"},
	[]string{"ve", "kaç", "lerde", "larda", "lerinde", "larında", "te", "ta", "üzerinde", "koşuyor", "koşan"}}

// placesAsk — SAF: "hangi cluster ve namespace'lerde servislerimiz var".
func placesAsk(toks []string) bool {
	return tokenHasPrefix(toks, "namespace", "cluster", "küme") && tokenHasPrefix(toks, "servis", "service") &&
		tokenHasPrefix(toks, "hangi", "kaç", "listele", "göster")
}

// problemHistoryAsk — SAF: "buna benzer bir problem daha önce yaşanmış mı".
// İstisna, endpoint ve yavaşlık geçmişi başka okumalardır.
func problemHistoryAsk(q string, toks []string) bool {
	low := normalizeGuidedMsg(q)
	past := strings.Contains(low, "daha önce") || strings.Contains(low, "buna benzer") || hasTok(toks, "önceden", "geçmişte")
	problem := tokenHasPrefix(toks, "problem", "sorun", "arıza", "kesinti")
	return past && (problem || tokenHasPrefix(toks, "yaşan") && !hasErrorSignal(toks)) &&
		!hasExceptionWord(toks) && !hasLatencyAsk(low) && !hasHowToShape(toks) && !hasLogSignal(toks) && !hasWhySignal(toks) &&
		!tokenHasPrefix(toks, "endpoint", "operasyon", "kuyru", "topic", "trace", "sorgu", "veritaban", "çöz")
}

// baselineEndpointAsk — SAF: kıyas sözü taşıyan kötüleşen endpoint sorusu;
// taban araca geçer (ChatQuestion.EndpointShift). Öteki sıralar kıyaslamaz.
func baselineEndpointAsk(in subjectPrefetchIn, service string) bool {
	return fleetEndpointSort(in.Question) == "worsened" && (service == "" || !dbNameInText(in.Question, service))
}

func endpointWordsFor(in subjectPrefetchIn) askWords {
	w := endpointAskWords
	if in.Baseline != "" {
		w.exact = append(append([]string(nil), w.exact...), "düne", "dünkü", "dün", "göre", "geçen", "haftaya", "hafta")
	}
	return w
}

var (
	leastAskWords    = askWords{serviceAskWords.stems, append([]string{"az", "düşük"}, errorAskVerbs...)}
	askedServiceRe   = regexp.MustCompile(`(\d{1,2})\s+(?:servis|service)`)
	askedServicesMax = 50
)

// leastServiceAsk — SAF: "en az hata veren servis(ler)".
func leastServiceAsk(q string) bool {
	return tokenHasPrefix(guidedTokens(normalizeGuidedMsg(q)), "servis", "service") && serviceSortAsk(q) == "error_rate asc"
}

// askedServiceCount — SAF: "5 servis" → 5; yazılmadıysa varsayılan.
func askedServiceCount(q string) int {
	if m := askedServiceRe.FindStringSubmatch(normalizeGuidedMsg(q)); m != nil {
		if n, _ := strconv.Atoi(m[1]); n > 0 {
			return min(n, askedServicesMax)
		}
	}
	return fleetSlowShown
}

// ── A'dan B'ye yol ───────────────────────────────────────────────────

var (
	// pathWordRe — yalnız yolun kendisini soran biçim: "hangi yoldan", "hangi
	// servisler üzerinden". "hangi topic / IP / pod üzerinden" başka sorudur.
	pathWordRe = regexp.MustCompile(`hangi\s+(?:(?:ara|başka|diğer|servis)\s+)?(?:yol(?:dan|lardan|la|u|unu)?(?:[^\pL]|$)|servis\pL*\s+üzerinden)`)
	// pathConsumeRe — kuyruktan okuma: çağrının yönü depodan servise doğrudur.
	pathConsumeRe = regexp.MustCompile(`\b(?:kafka|rabbitmq|ibmmq)['’]?[dt][ae]n(?:[^\pL]|$)|tüket|dinli|mesaj\pL*\s+al|consum`)
	pathDativeRe  = regexp.MustCompile(`([a-z0-9][a-z0-9._-]*)['’](?:y|n)?[ae](?:\s|$)`)
	pathStoreRe   = regexp.MustCompile(`\b(oracle|kafka|redis|mssql|postgres|postgresql|mysql|mongodb|mongo|couchbase|elasticsearch|rabbitmq|ibmmq)`)
)

// pathAsk — SAF: çağrı yolu sorusunun iki ucu ("" = bu soru değil ya da uç belirsiz).
func pathAsk(q string, services []string) (from, to string) {
	low := strings.ToLower(q)
	if !pathWordRe.MatchString(low) || pathConsumeRe.MatchString(low) {
		return "", ""
	}
	type hit struct {
		name string
		at   int
	}
	var named []hit
	for _, s := range services {
		if dbNameInText(low, s) {
			named = append(named, hit{s, strings.Index(low, strings.ToLower(s))})
		}
	}
	dative := ""
	if m := pathDativeRe.FindStringSubmatch(low); m != nil {
		dative = m[1]
	}
	switch len(named) {
	case 1:
		if to = dative; to == "" {
			to = pathStoreRe.FindString(strings.ReplaceAll(low, strings.ToLower(named[0].name), " "))
		}
		if to == "" || strings.EqualFold(to, named[0].name) {
			return "", ""
		}
		return named[0].name, to
	case 2: // yönelme eki alan uç hedeftir
		for i, n := range named {
			if strings.EqualFold(n.name, dative) {
				return named[1-i].name, n.name
			}
		}
	}
	return "", ""
}

func pathCallArgs(in subjectPrefetchIn, services []string) (mcptools.LFDependenciesArgs, bool) {
	from, to := pathAsk(in.Question, services)
	return mcptools.LFDependenciesArgs{Service: from, View: "topology", Target: to, Env: in.Env, RangeS: namedRange(in, subjectPrefetchDefault)}, from != ""
}

// pathSeeded — SAF: ön okuma yol aramasıydı ve soru yalnız yolu soruyor; sonuç
// sorunun cevabıdır. Neden, hata, süre, sorgu ya da pod da sorulduysa araçlar açık kalır.
func pathSeeded(q, tool string, args json.RawMessage) bool {
	low := normalizeGuidedMsg(q)
	toks := guidedTokens(low)
	if hasWhySignal(toks) || hasErrorSignal(toks) || hasLatencyAsk(low) || hasLogSignal(toks) || hasTok(toks, "ip") || tokenHasPrefix(toks, "sorgu", "pod", "topic", "kuyru", "kaç") {
		return false
	}
	var a mcptools.LFDependenciesArgs
	return tool == mcptools.LFDependenciesName && json.Unmarshal(args, &a) == nil && a.View == "topology" && a.Target != ""
}

const (
	pathReadTimeout   = 15 * time.Second
	lfReaderMissingTR = "bu okuma yapılamadı: gereken veri kaynağı bağlı değil. Veri yok deme"
)

func (s *Server) lfDependencyRoute(ctx context.Context, cp *lfRecorder, route guidedRoute, target string, from, to time.Time) (bool, error) {
	if s.store == nil {
		return false, nil
	}
	rctx, cancel := context.WithTimeout(ctx, pathReadTimeout)
	defer cancel()
	p, err := mcptools.FindDependencyPath(rctx, s.store, route.Service, target, route.Env, from, to)
	if err != nil {
		return false, err
	}
	cp.text = dependencyPathTextTR(p)
	cp.links = guidedAnswerLinks(route, linkWindowBetween(from, to))
	return true, nil
}

// dependencyPathTextTR — SAF: bulundu / bulunamadı / arama kesildi ayrı yazılır.
func dependencyPathTextTR(p mcptools.PathSearch) string {
	var b strings.Builder
	if len(p.Paths) == 0 {
		fmt.Fprintf(&b, "%s servisinden %s hedefine %d adım içinde çağrı yolu bulunamadı.", p.Service, p.Target, p.Depth)
		if p.Truncated {
			b.WriteString(" Arama kesildi: daha uzak servislere ya da yoğun olmayan çağrılara bakılmadı; yol yok deme.")
		} else {
			b.WriteString(" Bu pencerede böyle bir çağrı kaydı yok; hedefin adı farklı yazılıyor olabilir.")
		}
		return b.String()
	}
	fmt.Fprintf(&b, "%s servisinden %s hedefine en kısa çağrı yolları (pencerede görülen çağrılardan):\n", p.Service, p.Target)
	for _, f := range p.Paths {
		names := make([]string, len(f.Nodes))
		calls := make([]string, len(f.Calls))
		for i, n := range f.Nodes {
			names[i] = mcptools.DependencyNodeName(n)
		}
		for i, c := range f.Calls {
			calls[i] = strconv.FormatUint(c, 10)
		}
		fmt.Fprintf(&b, "- %s (adım adım çağrı: %s)\n", strings.Join(names, " → "), strings.Join(calls, ", "))
	}
	b.WriteString("Yol, servisler arası toplu çağrılardan kuruldu; tek bir isteğin bu yolun tamamını geçtiğini kanıtlamaz, bunu örnek trace gösterir. Çağrı sayıları saklanan kayıtlardan gelir.")
	return b.String()
}

// outboundMissNoteTR — SAF: kaynak bağlı değil ile eşleşme yok ayrı cümledir.
func outboundMissNoteTR(reader bool, path string) string {
	if !reader {
		return "giden çağrılar okunamadı: veri kaynağı bağlı değil. Çağrı yok deme"
	}
	return path + " yoluna giden, eşleşen bir çağrı bulunamadı. Çağrı hiç yok demek değildir: yol farklı yazılmış olabilir"
}

var errOutboundProbe = errors.New("giden çağrı yolu okunamadı; çağrı yok demek değildir")

// stepFailureEmit — adımın okuma hatasını yakalar, olayı yayınlamaz.
func stepFailureEmit(failed *bool) func(string, any) {
	return func(kind string, v any) {
		m, _ := v.(map[string]any)
		switch kind {
		case "step":
			if m != nil {
				m["i"] = 1 // adımsız kanıt olayı yayınlanmıyor
			}
		case "step-result":
			if ok, has := m["ok"].(bool); has && !ok {
				*failed = true
			}
		}
	}
}

// ── bir penceresi boş kıyas ──────────────────────────────────────────

// emptyWindowCompareTR — SAF: yalnız bir pencerede veri varsa fark yazılmaz.
func emptyWindowCompareTR(service string, wins []absWindow, reds []aiRED, loc *time.Location) (string, bool) {
	if len(wins) != 2 || len(reds) != 2 || (reds[0].Spans == 0) == (reds[1].Spans == 0) {
		return "", false
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s — iki pencere (saatler %s):\n", service, loc.String())
	for i, r := range reds {
		if r.Spans == 0 {
			fmt.Fprintf(&b, "- Pencere %d %s: bu pencerede veri yok\n", i+1, absWindowLabel(wins[i], loc))
			continue
		}
		fmt.Fprintf(&b, "- Pencere %d %s: %d span, %.2f span/s, %s %%%.2f (%d hatalı span), p50 %s, p95 %s, p99 %s\n",
			i+1, absWindowLabel(wins[i], loc), r.Spans, r.Rate, mcptools.ErrNameSpanTR, r.ErrorRate, r.ErrorCount, fmtMs(r.P50Ms), fmtMs(r.P95Ms), fmtMs(r.P99Ms))
	}
	b.WriteString("Kıyas yapılamaz: bir pencerede veri yok. Hata oranı sıfırdı, trafik yeni başladı ya da arttı deme; yalnız verisi olan pencereyi anlat.\n")
	return b.String(), true
}

// withEmptyWindow — SAF: kanıtın ortam notu kalır, kıyas gövdesi değişir.
func withEmptyWindow(ev, service string, wins []absWindow, reds []aiRED, loc *time.Location) string {
	t, ok := emptyWindowCompareTR(service, wins, reds, loc)
	if !ok {
		return ev
	}
	return ev[:max(strings.Index(ev, service+" — iki pencere kıyası"), 0)] + t
}
