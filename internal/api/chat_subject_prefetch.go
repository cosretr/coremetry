package api

// chat_subject_prefetch.go — öznesi sorudan belli olan dört sorunun ön okuması
// (döngü-önce sohbeti).
//
// Sohbet turu 1 (2027-01-01) ortak kök neden: sunucu öznenin türünü (istisna
// grubu, topic, dış hedefler, yavaş servis) bilmeden ya operasyon kataloğunda
// bulanık eşleşiyor ya da işi modele bırakıyordu; küçük model aracı ıskalıyordu.
// Veritabanı ön okumasının (chat_db_health_prefetch.go) kardeşi: SAF plan tek
// araç çağrısı seçer, sunucu onu döngüden önce koşar, model hazır kanıtla başlar.

import (
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	agentctx "github.com/cilcenk/coremetry/internal/ai/agent/context"
	agenttools "github.com/cilcenk/coremetry/internal/ai/agent/tools"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

const (
	subjectPrefetchCallID  = "loop-first-subject-id"
	pastedExcRangeS        = 604800 // istisna grubu: son 7 gün
	pastedExcLimit         = 20
	pastedExcSamples       = 3
	subjectPrefetchDefault = 3600
)

// pastedErrorAsk — SAF: kullanıcı bir hata metni yapıştırdı (hakkında tek
// satırlık soru sorduğu bir tür adı değil).
func pastedErrorAsk(raw string) bool {
	return (looksLikePastedError(raw) || pastedTypeMessageRe.MatchString(raw)) && !pastedIsQuestion(raw)
}

// pastedTypeMessageRe — tek satırda "Tür: mesaj". Ortak şekil dedektörüne
// (looksLikePastedError) girmez: o v1 yönlendirmesini de sürer.
var pastedTypeMessageRe = regexp.MustCompile(`\b[A-Z]\w+(Exception|Error): \S+( \S+){2,}`)

// pastedSearchTerms — SAF: istisna gruplarında aranacak terimler, sırayla: ana
// terim (ORA kodu, kök neden türü), sonra metindeki öteki türler.
func pastedSearchTerms(raw string) []string {
	var out []string
	add := func(t string) {
		if t != "" && len(out) < 3 && !containsFold(out, t) {
			out = append(out, t)
		}
	}
	if t, typed := pastedErrorTerm(raw); typed {
		add(t)
	}
	for _, m := range pastedExcTypeRe.FindAllStringSubmatch(raw, -1) {
		add(m[1])
	}
	return out
}

// pickPastedGroup — SAF: yapıştırılan metne en çok uyan grup. Türü metinde
// geçen grup önce, sonra mesajının metinle ortak sözcükleri, sonra oluş sayısı.
func pickPastedGroup(raw string, groups []chstore.ExceptionGroup) (chstore.ExceptionGroup, bool) {
	if len(groups) == 0 {
		return chstore.ExceptionGroup{}, false
	}
	low := strings.ToLower(raw)
	score := func(g chstore.ExceptionGroup) int {
		n := 0
		if t := strings.ToLower(simpleTypeName(g.Type)); t != "" && strings.Contains(low, t) {
			n += 100
		}
		seen := map[string]bool{}
		for _, w := range strings.Fields(strings.ToLower(g.Message)) {
			if w = strings.Trim(w, ".,:;()[]\"'"); len(w) >= 4 && !seen[w] && strings.Contains(low, w) {
				seen[w] = true
				n++
			}
		}
		return n
	}
	in := append([]chstore.ExceptionGroup(nil), groups...)
	sort.SliceStable(in, func(i, j int) bool {
		if a, b := score(in[i]), score(in[j]); a != b {
			return a > b
		}
		return in[i].Occurrences > in[j].Occurrences
	})
	return in[0], true
}

// topicVerbs — operasyon adında topic'in yanındaki eylem ve sistem sözcükleri.
var topicVerbs = setOf("publish", "consume", "send", "receive", "process", "poll", "deliver", "settle", "create", "ack", "commit",
	"kafka", "rabbitmq", "ibmmq", "jms", "producer", "consumer", "topic", "queue")

// opTopicName — SAF: "risk.eod publish", "kafka.consume <risk.eod>" → "risk.eod".
// Mesajlaşma eylemi taşımayan ya da başka sözcük de taşıyan ad → "".
func opTopicName(op string) string {
	topic, verb := "", false
	for _, f := range strings.Fields(op) {
		f = strings.Trim(f, "<>()[],:")
		low := strings.ToLower(f)
		parts := strings.Split(low, ".")
		if topicVerbs[low] || (len(parts) == 2 && topicVerbs[parts[0]] && topicVerbs[parts[1]]) {
			verb = true
			continue
		}
		if f == "" {
			continue
		}
		if topic != "" {
			return ""
		}
		topic = f
	}
	if !verb {
		return ""
	}
	return topic
}

// messagingTopicOf — SAF: bulanık çok eşleşmenin adayları tek bir topic'in
// yayın / tüketim adlarıysa ve topic soruda geçiyorsa o topic. Kullanıcı
// operasyon sözcüğü yazdıysa seçim sorusu aynen kalır.
func messagingTopicOf(raw string, m opMatch) string {
	if m.Kind != "fuzzy" || len(m.Ops) < 2 || hasOperationWord(guidedTokens(normalizeGuidedMsg(raw))) {
		return ""
	}
	topic := ""
	for _, op := range m.Ops {
		t := opTopicName(op)
		if t == "" || (topic != "" && !strings.EqualFold(topic, t)) {
			return ""
		}
		topic = t
	}
	if !dbNameInText(raw, topic) {
		return ""
	}
	return topic
}

// dropNavigationOps — SAF: tarayıcı sayfa geçişi ("Navigation: …") sunucu
// işinin adı değildir; soru onu anmıyorsa bulanık adaylardan düşer.
func dropNavigationOps(raw string, m opMatch) opMatch {
	if m.Kind != "fuzzy" || len(m.Ops) < 2 || strings.Contains(strings.ToLower(raw), "navigation") {
		return m
	}
	kept := make([]string, 0, len(m.Ops))
	for _, op := range m.Ops {
		if !strings.HasPrefix(strings.ToLower(op), "navigation:") {
			kept = append(kept, op)
		}
	}
	if len(kept) > 0 {
		m.Ops = kept
	}
	return m
}

const messagingHealthTool = "get_messaging_health"

// messagingFleetAsk — SAF: "kuyruklarda sorun var mı", "topic'ler nasıl": tek
// kuyruk adı olmadan kuyrukların durumu. Problem aracı kuyrukları ölçmez.
func messagingFleetAsk(q string) bool {
	low := normalizeGuidedMsg(q)
	toks := guidedTokens(low)
	// Çoğul "kuyruklar" mesajlaşmadır; tekil "kuyruk" iş listesi de olabilir (hasMessagingSignal).
	return (hasMessagingSignal(toks) || tokenHasPrefix(toks, "kuyruklar")) && (hasHealthSignal(toks) || hasErrorSignal(toks) || hasProblemSignal(toks) || hasLatencyAsk(low)) &&
		!hasHowToShape(toks) && !hasLogSignal(toks) && !namesIdentifier(q) && extractTraceID(low) == ""
}

var externalSubjectRe = regexp.MustCompile(`(^|\s)(dış|harici|external|third.?party|üçüncü parti)\s+(\S+\s+)?(servis|sistem|host|api|hedef|bağımlılık|çağrı|service|system|dependenc|call)`)

// externalHostsAsk — SAF: "dış servislerden hata dönen var mı", "en yavaş dış
// sistem hangisi". Ölçü sorusu olmalı; yol tarifi değil.
func externalHostsAsk(q string) bool {
	low := normalizeGuidedMsg(q)
	toks := guidedTokens(low)
	return externalSubjectRe.MatchString(low) && !hasHowToShape(toks) && outboundMeasureCue(low, toks) && !outboundExcluded(toks)
}

// serviceSlowAsk — SAF: "neden yavaş" sorusu; özne veritabanı, kuyruk,
// operasyon ya da tek trace değil.
func serviceSlowAsk(q, service string) bool {
	low := normalizeGuidedMsg(q)
	toks := guidedTokens(low)
	return hasWhySignal(toks) && (hasLatencyAsk(low) || tokenHasPrefix(toks, "ağır")) && !hasOperationWord(toks) && !depSignal(plainSubjectTokens(toks, service)) &&
		!hasLogSignal(toks) && extractTraceID(low) == "" && !tokenHasPrefix(toks, "trace", "span", "istek", "sorgu", "query") && !strings.Contains(low, "/")
}

// serviceWordName — SAF: "statement servisi" → katalogda "statement-service"
// varsa o. Ortak ad çözümü (extractServiceEntity) başka "statement-…" varken
// bilerek sorar; "neden yavaş" ön okuması o soruyla niyeti kaybediyordu.
func serviceWordName(q string, services []string) string {
	toks := guidedTokens(normalizeGuidedMsg(q))
	for i := 0; i+1 < len(toks); i++ {
		if n := toks[i+1]; !strings.HasPrefix(n, "servis") || strings.HasPrefix(n, "servisler") || !asciiNameToken(toks[i]) {
			continue
		}
		for _, s := range services {
			if strings.EqualFold(s, toks[i]+"-service") {
				return s
			}
		}
	}
	return ""
}

// productSlowAsk — SAF: yavaş olan Coremetry'nin kendisi ("bu sayfa neden yavaş
// açılıyor"); ekrandaki servisin kök nedeni cevap değildir.
func productSlowAsk(q string) bool {
	return tokenHasPrefix(guidedTokens(normalizeGuidedMsg(q)), "sayfa", "ekran", "coremetry", "cosre", "arayüz")
}

// namesIdentifier — SAF: soruda tanımlayıcı biçimli ad var mı ("orders-api").
func namesIdentifier(q string) bool {
	for _, t := range guidedTokens(normalizeGuidedMsg(q)) {
		// "22-23" ve "10.30" saattir, ad değil; ad sayılınca sayfanın servisi düşüyordu.
		if strings.ContainsAny(strings.Trim(t, ".-_"), ".-_") && strings.IndexFunc(t, unicode.IsLetter) >= 0 {
			return true
		}
	}
	return false
}

type subjectPrefetchIn struct {
	Blocked  bool // errMsgPrefetchIn.Blocked ile aynı
	Question string
	Topic    string // operasyon eşleşmesinden çözülen kuyruk
	Service  string // sorudaki ad ya da konuşmanın öznesi
	// PageService — servis sayfasının servisi; soru ve konuşma servis vermediyse.
	PageService string
	RangeS      int64 // ekranın / konuşmanın penceresi (0 = bilinmiyor)
	// Baseline — sorudaki göreli kıyasın tabanı (chat_compare_ask.go; "" = yok).
	Baseline string
	// WindowStated — pencere bu turda yazıldı; RangeS onun uzunluğudur ve
	// sorudaki "saat" sözcüğünden yeniden okunmaz.
	WindowStated bool
	// Explained — konuşulan açıklamanın öznesi (chat_explain_loop.go).
	Explained *chatFocus
	// Operation — konuşmanın operasyonu: devam kıyası servise genişletilmez.
	Operation string
	Focus     *chatFocus // taşınan özne (chat_focus.go)
	PageFocus *chatFocus // açık sayfanın kuyruğu / veritabanı (chat_page_focus.go)
	// Pod / PodService — pod sayfasının pod'u ve sahibi.
	Pod, PodService string
	Offered         func(tool string) bool
	// Team / Env — turun çözülmüş takım kapsamı ve somut ortamı; Page — açık sayfa.
	Team, Env string
	Page      *agentctx.PageContext
}

// scope — SAF: okumanın servisi ve penceresi.
func (in subjectPrefetchIn) scope() (service string, rangeS int64) {
	rangeS = in.RangeS
	if rs, explicit := guidedRangeSExplicit(normalizeGuidedMsg(in.Question)); explicit && !in.WindowStated {
		rangeS = rs
	}
	if rangeS <= 0 {
		rangeS = subjectPrefetchDefault
	}
	service = in.Service
	if service == "" && !namesIdentifier(in.Question) { // tanınmayan bir ad yazıldıysa sayfanın servisi onun yerine geçmez
		service = in.PageService
	}
	return service, rangeS
}

// subjectPrefetchPlan — SAF: koşulacak tek çağrı (ok=false → koşmaz).
// Yapıştırılan hatanın planı katalog okuması ister (pastedErrorCall).
func subjectPrefetchPlan(in subjectPrefetchIn) (tool string, args json.RawMessage, ok bool) {
	if in.Blocked || in.Offered == nil || strings.TrimSpace(in.Question) == "" || pastedErrorAsk(in.Question) || smallTalkAsk(in.Question) {
		return "", nil, false
	}
	service, rangeS := in.scope()
	if f, ok := fixedQuestionPlan(in, service, rangeS); ok && in.Offered(f.Tool) { // chat_fixed_questions.go
		args, _ = json.Marshal(f.Args)
		return f.Tool, args, true
	}
	pageTool, pageArgs := pageFocusCall(in, rangeS)
	var v any
	switch {
	case in.Topic != "":
		tool, v = mcptools.MessagingFlowName, map[string]any{"topic": in.Topic, "range_s": rangeS}
	case pageTool != "":
		tool, v = pageTool, pageArgs
	case podPageAsk(in):
		tool, v = mcptools.LFServiceHealthName, map[string]any{"service": in.PodService, "aspect": "pods", "range_s": rangeS}
	// "bu kuyruk" taşınan servisi yener; soruda yazılan servis adı yenmez.
	case (in.Service == "" || !dbNameInText(in.Question, in.Service)) && focusAsked(in.Question, in.Focus):
		var a map[string]any
		if tool, a = focusCall(in.Focus, rangeS); a == nil {
			return "", nil, false
		}
		v = a
	case in.Focus != nil && in.WindowStated && in.Baseline == "" && windowOnlyAsk(in.Question):
		// "peki 16 17 arası?" — konu konuşmanın öznesi, yalnız pencere değişti.
		var a map[string]any
		if tool, a = focusCall(in.Focus, rangeS); a == nil {
			return "", nil, false
		}
		a["range_s"] = rangeS
		v = a
	case in.Explained != nil && ongoingAsk(in.Question):
		tool, v = focusCall(in.Explained, rangeS)
	case in.Service == "" && messagingFleetAsk(in.Question):
		tool, v = messagingHealthTool, map[string]any{"range_s": rangeS}
	case fleetSlowedAsk(in.Question):
		// "hangi servisler yavaşladı" değişimdir; şu an en yavaş olanların
		// listesi cevabı değildir.
		tool, v = "get_correlated_changes", fleetChangeArgs(rangeS, in.Baseline)
	case fleetWorse(in.Question):
		tool, v = "get_correlated_changes", fleetChangeArgs(rangeS, in.Baseline)
	case fleetSlowAsk(in.Question):
		tool, v = "list_services", map[string]any{"range_s": rangeS, "limit": fleetSlowShown} // sıra bağlamdan (serviceSortAsk)
	case externalHostsAsk(in.Question):
		a := map[string]any{"view": "outbound", "range_s": rangeS}
		if in.Service != "" && dbNameInText(in.Question, in.Service) {
			a["service"] = in.Service // yalnız soruda yazılan servis daraltır
		}
		tool, v = mcptools.LFDependenciesName, a
	case service != "" && serviceSlowAsk(in.Question, service) && !scopeWiderThanPage(in.Question) && !productSlowAsk(in.Question):
		tool, v = mcptools.LFProblemsName, mcptools.LFProblemsArgs{Service: service, View: "root_cause", RangeS: int(rangeS)}
	case in.Baseline != "" && (in.Operation == "" || dbNameInText(in.Question, service)) && compareServiceAsk(in.Question, service):
		// Pencereyi çözücü seçti (compareTurnWindow); "dün bu saatlerde"nin "saat"i süre değildir.
		tool, v = mcptools.LFCompareWindowsName, mcptools.LFCompareWindowsArgs{Service: service, Baseline: in.Baseline, RangeS: int(compareWindowS(in.Baseline, in.RangeS))}
	case in.WindowStated && in.Baseline == "" && (in.Operation == "" || dbNameInText(in.Question, service)) && compareServiceAsk(in.Question, service):
		// Servis ve pencere belli: o pencereyi sunucu okur. Model aksi hâlde
		// önceki pencerenin sayılarını yeni saatlerle yazıyordu.
		toks := guidedTokens(normalizeGuidedMsg(in.Question))
		switch {
		case hasDeploySignal(toks), hasProblemSignal(toks), pastedErrorAsk(in.Question):
			return "", nil, false
		case hasErrorSignal(toks) && tokenHasPrefix(toks, "hangi", "ne", "neler", "nedir", "kim"):
			tool, v = mcptools.LFTopErrorsName, map[string]any{"service": service, "breakdown": unreadHuntBreakdownDef, "range_s": rangeS}
		default:
			tool, v = mcptools.LFServiceHealthName, map[string]any{"service": service, "range_s": rangeS}
		}
	default:
		return "", nil, false
	}
	if !in.Offered(tool) {
		return "", nil, false
	}
	args, _ = json.Marshal(v)
	return tool, args, true
}

// fleetWorse — SAF: fleetWorseAsk'ın evet/hayır hâli.
func fleetWorse(q string) bool { _, ok := fleetWorseAsk(q); return ok }

// fleetChangeArgs — SAF: get_correlated_changes penceresi; aracın sınırları
// [300, 21600] pencere ve 86400 taban (correlate_deploy.go).
func fleetChangeArgs(rangeS int64, baseline string) map[string]any {
	w := min(max(rangeS, 300), 21600)
	a := map[string]any{"window_s": w, "baseline_s": min(4*w, 86400)}
	if baseline == "yesterday" {
		a["baseline_s"] = 86400
	}
	return a
}

// smallTalkAsk — SAF: "teşekkürler", "tamam sağ ol": veri sorusu değildir.
func smallTalkAsk(q string) bool { return classIsChat(guidedTokens(normalizeGuidedMsg(q))) }

// ongoingAsk — SAF: "hala oluyor mu", "ne zaman başladı", "kaç kere oldu".
func ongoingAsk(q string) bool {
	low := normalizeGuidedMsg(q)
	toks := guidedTokens(low)
	return clockNowRe.MatchString(low) && !clockAdviceRe.MatchString(low) || hasTok(toks, "devam", "düzelmiş", "düzeldi", "bitti", "kaç") ||
		strings.Contains(low, "ne zaman") || tokenHasPrefix(toks, "başla", "basla")
}

// exceptionGroupsSeam — test dikişi (nil → gerçek okuma).
var exceptionGroupsSeam func(ctx context.Context, f chstore.ExceptionGroupFilter) ([]chstore.ExceptionGroup, error)

// pastedErrorCall — yapıştırılan hatanın grubunu bulur ve örneklerini okuyan
// çağrıyı kurar. Grup yoksa ya da okuma düştüyse koşmaz (akış aynen).
func (s *Server) pastedErrorCall(ctx context.Context, in subjectPrefetchIn) (string, json.RawMessage, bool) {
	const tool = "get_exception_samples"
	if in.Blocked || in.Offered == nil || !in.Offered(tool) || !pastedErrorAsk(in.Question) {
		return "", nil, false
	}
	read := exceptionGroupsSeam
	if read == nil {
		if s.store == nil {
			return "", nil, false
		}
		read = s.store.ListExceptionGroups
	}
	rctx, cancel := context.WithTimeout(ctx, depTargetReadTimeout)
	defer cancel()
	now := time.Now()
	for _, term := range pastedSearchTerms(in.Question) {
		groups, err := read(rctx, chstore.ExceptionGroupFilter{Search: term, ActiveFromNs: now.Add(-pastedExcRangeS * time.Second).UnixNano(),
			ActiveToNs: now.UnixNano(), Sort: "occurrences", Dir: "desc", Limit: pastedExcLimit})
		if err != nil {
			return "", nil, false
		}
		if g, ok := pickPastedGroup(in.Question, groups); ok {
			args, _ := json.Marshal(map[string]any{"fingerprint": g.Fingerprint, "range_s": pastedExcRangeS, "limit": pastedExcSamples})
			return tool, args, true
		}
	}
	return "", nil, false
}

// runSubjectPrefetch — plan eşleşirse tek araç döngüden önce koşar.
func (s *Server) runSubjectPrefetch(ctx context.Context, emit func(string, any), exec *agenttools.Executor, in subjectPrefetchIn, conv []copilot.ChatMessage) pastedIDRun {
	if run := s.runDBCompare(ctx, emit, in, conv); run.ran { // chat_compare_read.go
		return run
	}
	tool, args, ok := s.namedSubjectCall(ctx, in) // chat_named_subject_prefetch.go
	if !ok {
		tool, args, ok = s.pastedErrorCall(ctx, in)
	}
	if !ok {
		tool, args, ok = subjectPrefetchPlan(in)
	}
	if !ok {
		return pastedIDRun{}
	}
	if tool == mcptools.MessagingFlowName && in.Baseline != "" {
		var a struct {
			RangeS int64 `json:"range_s"`
		}
		_ = json.Unmarshal(args, &a)
		ctx = mcptools.WithFlowBaseline(ctx, flowBaselineShift(in.Baseline, a.RangeS))
	}
	if tool == "get_correlated_changes" && cosreV2Marked(ctx) {
		_, rangeS := in.scope()
		byErr, _ := fleetWorseAsk(in.Question)
		ctx = mcptools.WithFleetChange(ctx, mcptools.FleetChange{ByError: byErr, AskedS: int(rangeS)})
	}
	fixed, isFixed := fixedQuestion{}, false
	if service, rangeS := in.scope(); !pastedErrorAsk(in.Question) {
		if fixed, isFixed = fixedQuestionPlan(in, service, rangeS); isFixed && fixed.Tool == tool {
			ctx = withFixedQuestion(ctx, in.Page, fixed)
		}
	}
	run := s.runSeededLoopCall(ctx, emit, exec, tool, subjectPrefetchCallID, args, conv, func(string) bool { return true })
	if p := v2LoopPlanFrom(ctx); p != nil && (isFixed && fixed.Narrate && fixed.Tool == tool || pathSeeded(in.Question, tool, args)) && len(run.tools) > 0 {
		p.NarrateOnly = true
	}
	return run
}
