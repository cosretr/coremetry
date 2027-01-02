package api

// chat_slots_context.go — CoSRE sohbeti, chat-improvement dilim 8 (bağlam):
// sorudan göreli gün penceresi, sorudan pod (entity modeliyle doğrulanır) ve
// soru biçimli önerinin konusu. Üçü de DETERMİNİSTİK, model çağrısı yok; üçü
// de yalnız cosre_conversation.argFill açıkken koşar (kapalıyken çağıranlar
// bu dosyaya hiç girmez → istek baytı, durum JSON'u ve argümanlar aynı).
//
//  1. relativeDayWindow — "geçen salı", "N gün önce", "önceki gün",
//     "hafta sonu" / "geçen hafta sonu"; gün dilimiyle birleşir ("2 gün önce
//     sabah", "geçen cuma akşam"). Saat dilimi turun dilimidir
//     (chatLocationNamed: tarayıcının IANA adı > ofseti > COREMETRY_TZ).
//     Bulanık ifade ("geçenlerde", "bir ara", "birkaç gün önce") eşleşmez.
//     Mevcut ifadeler ("dün", "dün gece", "bu sabah", "son 2 saat", saat
//     aralığı, "geçen hafta") resolveTurnWindow'da kalır.
//  2. questionPodCandidate + chatQuestionPodVerify — soruda Kubernetes pod
//     adı biçiminde TEK jeton (wlkind.FromPod; StatefulSet / DaemonSet
//     biçimi yalnız "pod" sözcüğüyle) entity modelinden (Resolver.PodsNamed:
//     süreç içi önbellekli canlı dizin, ıskada entity_seen_5m) doğrulanır.
//     Doğrulanamayan aday yuva olmaz; tur başına en çok bir çözümleme.
//  3. detectOfferExt — öneri türü işaret sözcüğünden sonra yoksa öneri
//     cümlesinin işaretten önceki kısmında aranır ("O sürümün farkına
//     bakayım mı?"); cümledeki süre ("Son 24 saate bakayım mı?") önerinin
//     penceresi olur. Metin kayıtlı asistan cevabından, modelden değil.

import (
	"cmp"
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/entity/wlkind"
)

// ── 1. göreli gün ─────────────────────────────────────────────────────────

// trWeekdays — hafta günü kökleri; uzun kök önce (pazartesi ⊃ pazar,
// cumartesi ⊃ cuma).
var trWeekdays = []struct {
	stem string
	day  time.Weekday
}{
	{"pazartesi", time.Monday}, {"salı", time.Tuesday}, {"sali", time.Tuesday},
	{"çarşamba", time.Wednesday}, {"carsamba", time.Wednesday},
	{"perşembe", time.Thursday}, {"persembe", time.Thursday},
	{"cumartesi", time.Saturday}, {"cuma", time.Friday}, {"pazar", time.Sunday},
}

// trDaySuffixes — gün adına gelebilen ekler (kesme işaretsiz yazım).
var trDaySuffixes = map[string]bool{"": true, "ı": true, "i": true, "a": true, "e": true, "yı": true, "yi": true,
	"ya": true, "ye": true, "ki": true, "da": true, "de": true, "dan": true, "den": true, "daki": true, "deki": true,
	"sı": true, "si": true, "nın": true, "nin": true, "ndan": true, "nden": true, "ndaki": true, "ndeki": true}

// trNumberWords — "N gün önce"nin yazıyla sayıları.
var trNumberWords = map[string]int{"bir": 1, "iki": 2, "üç": 3, "uc": 3, "dört": 4, "dort": 4, "beş": 5, "bes": 5,
	"altı": 6, "alti": 6, "yedi": 7, "sekiz": 8, "dokuz": 9, "on": 10}

// dayPartLabels — gün dilimi anahtarı → etiket sözcüğü.
var dayPartLabels = map[string]string{"sabah": "sabah", "öğlen": "öğlen", "öğleden": "öğleden sonra", "akşam": "akşam", "gece": "gece"}

func weekdayOf(tok string) (time.Weekday, bool) {
	for _, w := range trWeekdays {
		if strings.HasPrefix(tok, w.stem) && trDaySuffixes[tok[len(w.stem):]] {
			return w.day, true
		}
	}
	return 0, false
}

func isGecen(t string) bool { return t == "geçen" || t == "gecen" }

// dayNumber — "3", "bir", "iki" … → 1..31.
func dayNumber(t string) (int, bool) {
	if n, ok := trNumberWords[t]; ok {
		return n, true
	}
	n, err := strconv.Atoi(t)
	if err != nil || n < 1 || n > 31 {
		return 0, false
	}
	return n, true
}

// daysAgoOf — SAF: sorudaki gün kaydırması (kaç gün önce) ve etiketi.
func daysAgoOf(toks []string, today time.Time) (int, string, bool) {
	for i, t := range toks {
		next := ""
		if i+1 < len(toks) {
			next = toks[i+1]
		}
		// "geçen salı"
		if isGecen(t) {
			if wd, ok := weekdayOf(next); ok {
				n := (int(today.Weekday()) - int(wd) + 7) % 7
				if n == 0 {
					n = 7
				}
				return n, "geçen " + trWeekdayName(wd), true
			}
		}
		// "önceki gün" / "evvelki gün" ("bir önceki gün" kıyas deyişidir: yok)
		if (t == "önceki" || t == "evvelki" || t == "evvelsi") && (next == "gün" || next == "günü" || next == "gun") {
			if i > 0 && toks[i-1] == "bir" {
				continue
			}
			return 2, "önceki gün", true
		}
		// "N gün önce(ki)"
		if n, ok := dayNumber(t); ok && (next == "gün" || next == "gun") && i+2 < len(toks) &&
			(toks[i+2] == "önce" || toks[i+2] == "önceki" || toks[i+2] == "once") {
			if i > 0 && toks[i-1] == "son" {
				continue
			}
			return n, strconv.Itoa(n) + " gün önce", true
		}
	}
	return 0, "", false
}

func trWeekdayName(d time.Weekday) string {
	return [...]string{"pazar", "pazartesi", "salı", "çarşamba", "perşembe", "cuma", "cumartesi"}[d]
}

// weekendOf — "hafta sonu" / "haftasonu" (önünde "geçen" olabilir).
func weekendOf(toks []string) (found, past bool) {
	for i, t := range toks {
		hit := strings.HasPrefix(t, "haftasonu") || (t == "hafta" && i+1 < len(toks) && strings.HasPrefix(toks[i+1], "sonu"))
		if hit {
			return true, i > 0 && isGecen(toks[i-1])
		}
	}
	return false, false
}

// mentionMarkers — öncekini sözcük olarak ANAN jetonlar ("dün kelimesi").
var mentionMarkers = map[string]bool{"kelimesi": true, "kelimesini": true, "sözcüğü": true, "sözcüğünü": true,
	"diye": true, "yazan": true, "yazısı": true, "ifadesi": true}

// dropMentionedWords — SAF: sözcük olarak anılan jetonu (ve işaretini)
// pencere ayrıştırmasından çıkarır: "loglarda dün kelimesi geçen satırlar".
func dropMentionedWords(toks []string) []string {
	out := make([]string, 0, len(toks))
	for i := 0; i < len(toks); i++ {
		if i+1 < len(toks) && mentionMarkers[toks[i+1]] {
			i++
			continue
		}
		out = append(out, toks[i])
	}
	return out
}

// relativeDayWindow — SAF: dilim 8'in göreli gün ifadeleri (yoksa ok=false;
// çağıran resolveTurnWindow'a düşer). Pencere mutlak bitişle tutulur.
func relativeDayWindow(toks []string, now time.Time, loc *time.Location) (stateWindow, bool) {
	today := dayStart(now, loc)
	if found, past := weekendOf(toks); found {
		wd := int(today.Weekday())
		sat := today.AddDate(0, 0, -((wd + 1) % 7)) // bugün ya da önceki cumartesi
		label := "hafta sonu"
		if past {
			label = "geçen hafta sonu"
			if wd == int(time.Saturday) || wd == int(time.Sunday) {
				sat = sat.AddDate(0, 0, -7)
			}
		}
		to := sat.AddDate(0, 0, 2)
		return windowFrom(sat, to, now, label+" ("+sat.Format("02.01")+"–"+sat.AddDate(0, 0, 1).Format("02.01")+")", false)
	}
	n, label, ok := daysAgoOf(toks, today)
	if !ok {
		return stateWindow{}, false
	}
	day := today.AddDate(0, 0, -n)
	if key := dayPartOf(toks); key != "" {
		p := dayParts[key]
		from, to := day.Add(time.Duration(p.from)*time.Hour), day.Add(time.Duration(p.to)*time.Hour)
		if key == "gece" { // "salı gecesi" = salı 22:00 → ertesi 06:00 ("dün gece" ile aynı kural)
			from, to = day.Add(22*time.Hour), day.Add(30*time.Hour)
		}
		return windowFrom(from, to, now, label+" "+dayPartLabels[key]+" ("+day.Format("02.01")+" "+clockSpan(from, to, loc)+")", false)
	}
	return windowFrom(day, day.AddDate(0, 0, 1), now, label+" ("+day.Format("02.01")+")", false)
}

// ── 2. sorudan pod ────────────────────────────────────────────────────────

// podNameShapeRe — Kubernetes ad biçimi (DNS etiketi, harfle başlar).
var podNameShapeRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,251}[a-z0-9]$`)

// questionPodCandidate — SAF: soruda pod adı biçiminde TEK jeton ("" = yok
// ya da birden çok aday). Deployment biçimi (<ad>-<hash>-<5>) her zaman;
// StatefulSet (<ad>-<sıra>) ve tek sonekli biçim yalnız "pod" sözcüğüyle.
// Canlı servis adı ve tırnak içi metin aday değildir. Biçim YALNIZ aday
// seçer; yuva entity doğrulamasından sonra yazılır.
func questionPodCandidate(q string, services []string) string {
	norm := quotedTextRe.ReplaceAllString(normalizeGuidedMsg(q), " ")
	toks := guidedTokens(norm)
	podWord := hasPodWord(toks)
	live := make(map[string]bool, len(services))
	for _, s := range services {
		live[strings.ToLower(s)] = true
	}
	cand := ""
	for _, t := range toks {
		t = strings.Trim(t, ".-_")
		if live[t] || !podNameShapeRe.MatchString(t) {
			continue
		}
		kind, _, ok := wlkind.FromPod(t)
		if !ok || (kind != wlkind.Deployment && !podWord) {
			continue
		}
		if cand != "" && cand != t {
			return "" // iki aday: hangisi belli değil
		}
		cand = t
	}
	return cand
}

// podOwnerOf — SAF: çözülen pod kayıtları → doğrulandı mı ve tek sahibi
// servis ("" = sahibi yok ya da cluster'lar arasında farklı).
func podOwnerOf(pods []entity.ResolvedPod) (bool, string) {
	if len(pods) == 0 {
		return false, ""
	}
	owner := ""
	for _, p := range pods {
		if len(p.Services) == 0 {
			continue
		}
		if owner != "" && owner != p.Services[0] {
			return true, ""
		}
		owner = p.Services[0]
	}
	return true, owner
}

// chatQuestionPodVerifyTimeout — doğrulamanın tavanı (turu bekletmez).
const chatQuestionPodVerifyTimeout = 2 * time.Second

// chatQuestionPodVerify — test dikişi: aday pod entity modelinde var mı ve
// sahibi servis. Üretimde Resolver.PodsNamed ("şimdi": canlı dizin, süreç
// içi önbellek LiveLocalTTL; ıska / Redis yok → entity_seen_5m, cluster
// başına bir okuma).
var chatQuestionPodVerify = func(ctx context.Context, s *Server, pod string) (bool, string) {
	if s == nil || s.thanos == nil {
		return false, ""
	}
	cids := s.entityClusterIDs()
	if len(cids) == 0 {
		return false, ""
	}
	ctx, cancel := context.WithTimeout(ctx, chatQuestionPodVerifyTimeout)
	defer cancel()
	pods, _ := s.entityResolver().PodsNamed(ctx, pod, cids, time.Time{})
	return podOwnerOf(pods)
}

// ── 3. soru biçimli öneri ─────────────────────────────────────────────────

// offerKindWindow — dilim 8: yalnız pencereyi değiştiren öneri ("Son 24
// saate bakayım mı?"); kabulde önceki soru önerinin penceresiyle yürür.
// offerKinds'ta YOK: istemci yankısı bu türü taşıyamaz.
const offerKindWindow = "window"

// offerCueExtRe — öneri dili; offerCueRe + soru biçimli fiiller.
var offerCueExtRe = regexp.MustCompile(`(?i)(istersen|isterseniz|ister misin|ister misiniz|bakayım mı|bakalım mı|bakabilirim|bakabiliriz|sonraki adım|bir sonraki adım|bakmamı ister|genişleteyim mi|açayım mı|göstereyim mi|getireyim mi|inceleyeyim mi|kontrol edeyim mi|karşılaştırayım mı)`)

// offerAdviceRe — işi kullanıcıya bırakan cümle.
var offerAdviceRe = regexp.MustCompile(`(bakabilirsin|bakabilirsiniz|inceleyebilirsin|inceleyebilirsiniz|edebilirsin|edebilirsiniz|görebilirsin|görebilirsiniz|açabilirsin|açabilirsiniz)`)

// offerSentenceStopRe — cümle / yan cümle sınırı (ondalık "2.840" bölmez).
var offerSentenceStopRe = regexp.MustCompile(`[.!?…;:](?:\s|$)|\n`)

// offerRangeRe — öneri cümlesindeki süre.
var offerRangeRe = regexp.MustCompile(`(\d{1,3})\s*(saat|gün|gun|dakika|dk|hafta)`)

// offerKindsIn — SAF: metindeki öneri türleri (offerKindRes sırası). "hata
// logları" log önerisidir: logs + errors birlikteyse logs.
func offerKindsIn(s string) []string {
	var out []string
	for _, k := range offerKindRes {
		if k.re.MatchString(s) {
			out = append(out, k.kind)
		}
	}
	if len(out) == 2 && out[0] == "logs" && out[1] == "errors" {
		return out[:1]
	}
	return out
}

func offerRangeS(s string) int64 {
	m := offerRangeRe.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	n, _ := strconv.ParseInt(m[1], 10, 64)
	if n <= 0 {
		return 0
	}
	switch {
	case strings.HasPrefix(m[2], "saat"):
		n *= 3600
	case strings.HasPrefix(m[2], "g"):
		n *= 86400
	case m[2] == "hafta":
		n *= 7 * 86400
	default:
		n *= 60
	}
	if n < 300 || n > 30*86400 {
		return 0
	}
	return n
}

// detectOfferExt — SAF: detectOffer'ın dilim 8 hâli. Son paragrafta öneri
// dili; tür önce işaretten SONRA (eski kural), yoksa işaretin cümlesinde
// işaretten ÖNCE aranır. Birden çok tür → nil. Tür yoksa cümlede süre
// varsa pencere önerisi; o da yoksa nil.
func detectOfferExt(answer, service string, now time.Time) *chatOffer {
	return detectOfferIn(answer, service, now, ChatContext{}, nil)
}

// detectOfferIn — prev: konuşmanın penceresi; öneri cümlesi saat aralığı
// söylüyorsa ("18:00–19:00 arasına bakayım mı?") günü ondan gelir.
func detectOfferIn(answer, service string, now time.Time, prev ChatContext, loc *time.Location) *chatOffer {
	t := normalizeGuidedMsg(strings.TrimSpace(answer))
	if i := strings.LastIndex(t, "\n\n"); i >= 0 {
		t = t[i+2:]
	}
	if r := []rune(t); len(r) > 400 {
		t = string(r[len(r)-400:])
	}
	cue := offerCueExtRe.FindStringIndex(t)
	if cue == nil {
		return nil
	}
	start := 0
	for _, m := range offerSentenceStopRe.FindAllStringIndex(t[:cue[0]], -1) {
		start = m[1]
	}
	end, from := len(t), cue[1]
	if from < len(t) && t[from] == ':' { // "Sonraki adım: …" cümlenin başıdır
		from++
	}
	if m := offerSentenceStopRe.FindStringIndex(t[from:]); m != nil {
		end = from + m[1]
	}
	if offerAdviceRe.MatchString(t[start:end]) {
		return nil // "trace'lerden bakabilirsin" tavsiyedir, öneri değil
	}
	kinds := offerKindsIn(t[cue[0]:end])
	if len(kinds) == 0 {
		kinds = offerKindsIn(t[start:cue[0]])
	}
	if len(kinds) > 1 {
		return nil
	}
	rs, toMs, label := offerRangeS(t[start:end]), int64(0), ""
	if loc != nil {
		if c := resolveTurnClock(t[start:end], prev, prev.WinToMs > 0, false, now, loc); c.Set && c.Base == "" && c.Win.ToMs > 0 {
			rs, toMs, label = c.Win.RangeS, c.Win.ToMs, c.Win.Label
		}
	}
	o := &chatOffer{Service: service, At: now.UnixMilli(), RangeS: rs, ToMs: toMs}
	switch {
	case len(kinds) == 1:
		o.Kind, o.Label = kinds[0], offerKinds[kinds[0]]
	case rs > 0:
		o.Kind, o.Label = offerKindWindow, cmp.Or(label, fmtRangeTR(rs))
	default:
		return nil
	}
	if service != "" {
		o.Label = service + " " + o.Label
	}
	return o
}

// offerAcceptExtPhrases — dilim 8: ek çıplak kabuller (yalnız argFill açıkken).
var offerAcceptExtPhrases = map[string]bool{
	"evet bakalım": true, "evet bakalim": true, "olur bakalım": true, "tamam bakalım": true, "evet göster": true,
	"evet devam": true, "evet olur": true, "olur tabii": true, "tabii": true, "tabi": true, "elbette": true,
	"evet genişlet": true, "genişlet": true, "evet aç": true, "aç": true, "evet getir": true, "evet incele": true,
	"evet karşılaştır": true, "yes": true, "sure": true, "ok bak": true, "evet tamam": true,
}

func isOfferAcceptExt(norm string) bool {
	t := strings.Join(strings.Fields(strings.TrimFunc(norm, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == '.' || r == '!' || r == ',' || r == '?'
	})), " ")
	return offerAcceptExtPhrases[t]
}
