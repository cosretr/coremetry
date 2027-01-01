package api

// chat_error_message_prefetch.go — hata mesajı ön-getirmesi (döngü-önce sohbeti).
//
// Canlı QA turu 7 (2026-12-20, operatör onaylı): "X'te timeout var mı?"
// sorusunda model iki koşuda da yalnız search_logs çağırıp "yok" dedi; span
// durum mesajlarında 20–26 "valuation timed out" hatası vardı. top_errors
// contains= araması (chat_error_message_search.go) doğru araçtı ama modelin
// seçimine kalıyordu (JWT / fraud sorularında seçti, timeout'ta seçmedi).
//
// Kök neden: aracı seçmek modele bırakılmıştı; varlık / "ne zamandan beri"
// şekilli soruda span mesajı araması koşulsuz gerekli. Sunucu soruyu tanır
// (errMsgAskDetect, SAF), servisi çözer (sorudaki katalog adı, yoksa
// konuşmanın öznesi) ve top_errors contains= çağrısını döngüden ÖNCE koşar;
// çağrı + sonuç konuşmaya tohumlanır (yapıştırılan kimlik kalıbının ikizi,
// runSeededLoopCall). Model başka araç çağırmakta serbest.
//
// Kapı: yalnız döngü-önce tur; Derin, Problem kapsamı, kod / trace / çekmece
// açıklaması, operasyon ön-getirmesi ve guided devri turları koşmaz. Servis
// yoksa hiçbir şey yapılmaz (takımsız / filo kuralları aracın kendisinde).
// Okuma hatası tohumlanmaz.

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"

	agenttools "github.com/cilcenk/coremetry/internal/ai/agent/tools"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

const (
	errMsgPrefetchCallID   = "loop-first-errmsg-id"
	errMsgPresenceRangeS   = 3600  // "var mı": son 1 sa
	errMsgSinceWhenRangeS  = 86400 // "ne zamandan beri": son 24 sa (aracın servisli tavanı)
	errMsgKeywordMaxTokens = 4
)

// errMsgAsk — tanınan soru: aranacak metin + şekil.
type errMsgAsk struct {
	Keyword   string
	SinceWhen bool
}

var (
	errMsgQuoteRe    = regexp.MustCompile("[\"“”«»`]([^\"“”«»`]{2,100})[\"“”«»`]")
	errMsgPresenceRe = regexp.MustCompile(`(^|\s)(var\s*m[ıi]|görülüyor\s+mu|görünüyor\s+mu|alıyor\s+mu|alınıyor\s+mu|oluyor\s+mu|yaşanıyor\s+mu|çıkıyor\s+mu)(\s|$)|(^|\s)(any|is there|are there|do we have|seeing)(\s|$)`)
	errMsgSinceRe    = regexp.MustCompile(`ne zamandan beri|ne zamandır|ne zaman başla|ilk ne zaman|since when|when did .* (start|begin)`)
	errMsgTimeTokRe  = regexp.MustCompile(`^\d+([.,]\d+)?(sa|saat\p{L}*|h|hr|hrs|hours?|m|min|mins|dk|dakika\p{L}*|gün\p{L}*|g|d|days?|sn|s)?$|^\dxx$`)
)

// errMsgRejectTok — bu sözcüklerden biri varsa soru varlık sorusu değildir
// (sağlık / nasıl / neden / kıyas / log / hangi).
var errMsgRejectTok = map[string]bool{
	"nasıl": true, "neden": true, "niye": true, "niçin": true, "why": true, "how": true,
	"compare": true, "vs": true, "versus": true, "hangi": true, "which": true, "health": true,
}

// errMsgRejectPrefix — önek eşleşmesiyle reddedilen sözcük kökleri.
var errMsgRejectPrefix = []string{"kıyas", "karşılaştır", "sağlı"}

// errMsgLogTokRe — log sözcüğü ("loglarda", "logs"; "login" değil): log
// sorusu search_logs'un işi.
var errMsgLogTokRe = regexp.MustCompile(`^log(s|lar\p{L}*|da|ta|a|u\p{L}*|un\p{L}*)?$`)

// errMsgDropTok — anahtar kelime olmayan dolgu: şekil, edat, pencere, servis
// ve hata sözcükleri.
var errMsgDropTok = setOf(
	"var", "mı", "mi", "mu", "mü", "varmı", "varmi", "ne", "zamandan", "zamandır", "zaman", "beri", "başladı", "başlamış", "ilk",
	"görülüyor", "görünüyor", "alıyor", "alınıyor", "oluyor", "yaşanıyor", "çıkıyor", "geliyor",
	"son", "saat", "saatte", "saattir", "saatlik", "dakika", "dakikada", "dakikadır", "gün", "günde", "gündür", "bugün", "dün", "dünden",
	"gece", "geceden", "sabah", "sabahtan", "sabahleyin", "akşam", "akşamdan", "öğlen", "öğle", "öğleden", "sonra", "önce", "gündüz", "şimdi", "şuan", "geçen",
	"hafta", "haftada", "haftadır", "içinde", "içerisinde", "de", "da", "te", "ta", "ve", "ya", "veya", "ile", "bu", "şu", "o", "bir",
	"hiç", "herhangi", "servis", "servisi", "servisinde", "serviste", "servisin", "servisinin", "uygulama", "uygulamasında",
	"hata", "hatası", "hatasi", "hataları", "hatalari", "hatalar", "hatalarını", "mesajı", "mesajları", "mesaj",
	"any", "are", "is", "there", "do", "we", "have", "has", "seeing", "see", "in", "on", "for", "the", "a", "an", "of", "at",
	"since", "when", "did", "start", "started", "begin", "began", "last", "hour", "hours", "today", "yesterday", "minutes",
	"service", "error", "errors", "message", "messages", "and", "or", "with", "still",
)

// errMsgNonMessageTok — mesaj araması değil: genel sözcük, ölçü, olay türü.
var errMsgNonMessageTok = setOf(
	"sorun", "sorunu", "sorunlar", "problem", "problemi", "problemler", "exception", "exceptions", "issue", "issues",
	"failure", "failures", "fail", "arıza", "hatalı", "sıkıntı", "sıkıntılı", "anormallik", "terslik", "durum", "şey", "birşey",
	"p99", "p95", "p90", "p75", "p50", "gecikme", "latency", "yavaşlık", "yavaş", "slow", "oran", "oranı", "rate",
	"trafik", "traffic", "throughput", "cpu", "memory", "bellek", "ram", "heap", "gc", "restart", "deploy", "alarm", "alert",
	"incident", "anomali", "anomaly", "olay", "yüksek", "düşük", "artış", "trace", "traces", "span", "spans", "veri", "data",
	"istek", "request", "requests", "telemetri", "metric", "metrik",
)

// errMsgTokBase — SAF: sözcüğün noktalamasız, kesme ekinden arınmış hâli
// (orijinal yazım) + kesme eki var mı.
func errMsgTokBase(tok string) (string, bool) {
	t := strings.Trim(tok, "?!.,;:()[]\"“”«»`")
	if i := strings.IndexAny(t, "'’"); i > 0 {
		return t[:i], true
	}
	return strings.Trim(t, "'’"), false
}

// errMsgIsServiceTok — SAF: sözcük servis adı mı (tam ad; ya da turun
// çözülmüş servisinin ad öneki ve ardından kesme eki / "servis" geliyor).
func errMsgIsServiceTok(low string, suffixed bool, next string, services []string, resolved string) bool {
	for _, sv := range services {
		if strings.EqualFold(sv, low) {
			return true
		}
	}
	r := strings.ToLower(resolved)
	if r == "" || low == "" {
		return false
	}
	if r == low {
		return true
	}
	prefix := strings.HasPrefix(r, low+"-") || strings.HasPrefix(r, low+"_") || strings.HasPrefix(r, low+".")
	return prefix && (suffixed || strings.HasPrefix(next, "servis") || next == "service")
}

// errMsgKeywordOK — SAF: aday metin mesaj araması için anlamlı mı.
func errMsgKeywordOK(kw string, services []string) bool {
	if n := utf8.RuneCountInString(kw); n < errSearchMinRunes || n > errSearchMaxRunes {
		return false
	}
	low := normalizeGuidedMsg(kw)
	for _, w := range strings.Fields(low) {
		if errMsgNonMessageTok[w] {
			return false
		}
	}
	for _, sv := range services {
		if sv != "" && strings.Contains(low, strings.ToLower(sv)) {
			return false
		}
	}
	return !errMsgDropTok[low]
}

// errMsgAskDetect — SAF: soru bir hata / mesaj varlık ya da "ne zamandan
// beri" sorusu mu; öyleyse aranacak metin. services: canlı katalog (anahtar
// kelime servis adı olamaz); resolved: turun çözülmüş servisi (ad öneki
// "pricing'de" gibi yazımlar için).
func errMsgAskDetect(q string, services []string, resolved string) (errMsgAsk, bool) {
	q = strings.TrimSpace(q)
	if q == "" || utf8.RuneCountInString(q) > 300 {
		return errMsgAsk{}, false
	}
	low := normalizeGuidedMsg(q)
	lowClean := strings.Join(strings.FieldsFunc(low, func(r rune) bool { return strings.ContainsRune(" \t\n?!.,;:", r) }), " ")
	for _, w := range strings.Fields(lowClean) {
		b, _ := errMsgTokBase(w)
		if errMsgRejectTok[b] || errMsgLogTokRe.MatchString(b) {
			return errMsgAsk{}, false
		}
		for _, p := range errMsgRejectPrefix {
			if strings.HasPrefix(b, p) {
				return errMsgAsk{}, false
			}
		}
	}
	since := errMsgSinceRe.MatchString(lowClean)
	if !since && !errMsgPresenceRe.MatchString(lowClean) {
		return errMsgAsk{}, false
	}
	if m := errMsgQuoteRe.FindStringSubmatch(q); m != nil {
		kw := strings.TrimSpace(m[1])
		if !errMsgKeywordOK(kw, services) {
			return errMsgAsk{}, false
		}
		return errMsgAsk{Keyword: kw, SinceWhen: since}, true
	}
	toks := strings.Fields(q)
	var runs [][]string
	var cur []string
	flush := func() {
		if len(cur) > 0 {
			runs = append(runs, cur)
			cur = nil
		}
	}
	for i, tok := range toks {
		base, suffixed := errMsgTokBase(tok)
		lb := normalizeGuidedMsg(base)
		next := ""
		if i+1 < len(toks) {
			nb, _ := errMsgTokBase(toks[i+1])
			next = normalizeGuidedMsg(nb)
		}
		switch {
		case lb == "":
			flush()
		case errMsgIsServiceTok(lb, suffixed, next, services, resolved), errMsgDropTok[lb], errMsgTimeTokRe.MatchString(lb):
			flush()
		default:
			cur = append(cur, base)
		}
	}
	flush()
	if len(runs) != 1 || len(runs[0]) > errMsgKeywordMaxTokens {
		return errMsgAsk{}, false
	}
	kw := strings.Join(runs[0], " ")
	if !errMsgKeywordOK(kw, services) {
		return errMsgAsk{}, false
	}
	return errMsgAsk{Keyword: kw, SinceWhen: since}, true
}

// errMsgPrefetchIn — ön-getirmenin tur girdileri.
type errMsgPrefetchIn struct {
	LoopFirst bool // döngü-önce tur
	Offered   bool // top_errors bu turun kataloğunda
	// Blocked — Derin, Problem kapsamı, kod / trace / çekmece açıklaması,
	// operasyon ön-getirmesi ya da guided devri.
	Blocked  bool
	Question string
	Service  string // sorudaki ad, yoksa konuşma öznesi ("" = koşmaz)
}

// errMsgPrefetchPlan — SAF: koşulacak top_errors argümanları (ok=false → koşmaz).
// Pencere: soruda açıksa o (24 sa tavanı), değilse "ne zamandan beri" 24 sa,
// varlık 1 sa.
func errMsgPrefetchPlan(in errMsgPrefetchIn, services []string) (json.RawMessage, bool) {
	svc := strings.TrimSpace(in.Service)
	if !in.LoopFirst || !in.Offered || in.Blocked || svc == "" {
		return nil, false
	}
	ask, ok := errMsgAskDetect(in.Question, services, svc)
	if !ok {
		return nil, false
	}
	rangeS := int64(errMsgPresenceRangeS)
	if ask.SinceWhen {
		rangeS = errMsgSinceWhenRangeS
	}
	if rs, explicit := guidedRangeSExplicit(normalizeGuidedMsg(in.Question)); explicit {
		rangeS = min(rs, errMsgSinceWhenRangeS)
	}
	args, _ := json.Marshal(mcptools.LFTopErrorsArgs{Service: svc, Contains: ask.Keyword, RangeS: int(rangeS)})
	return args, true
}

// errMsgSeedKeep — SAF: sonuç tohumlanır mı (okuma hatası metni tohumlanmaz).
func errMsgSeedKeep(content string) bool {
	var r struct {
		Evidence string `json:"evidence"`
	}
	if json.Unmarshal([]byte(content), &r) != nil {
		return true
	}
	return !strings.HasPrefix(r.Evidence, errSearchUnreadHead)
}

// errMsgPrefetchService — turun servisi: sorudaki katalog adı, yoksa konuşma öznesi.
func (s *Server) errMsgPrefetchService(ctx context.Context, q string, stt *chatStateTurn) string {
	if svc := extractServiceEntity(q, s.guidedServiceNames(ctx), s.guidedEnvNames(ctx)); svc != "" {
		return svc
	}
	return stt.toolService()
}

// runErrMsgPrefetch — plan eşleşirse top_errors contains= döngüden önce koşar
// ve çift konuşmaya eklenir; eşleşmezse ran=false (akış aynen).
func (s *Server) runErrMsgPrefetch(ctx context.Context, emit func(string, any), exec *agenttools.Executor, in errMsgPrefetchIn, conv []copilot.ChatMessage) pastedIDRun {
	args, ok := errMsgPrefetchPlan(in, s.guidedServiceNames(ctx))
	if !ok {
		return pastedIDRun{}
	}
	return s.runSeededLoopCall(ctx, emit, exec, mcptools.LFTopErrorsName, errMsgPrefetchCallID, args, conv, errMsgSeedKeep)
}
