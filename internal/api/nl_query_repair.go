package api

// nl_query_repair.go — "sor, süzgeç kur" kutusunun iki sunucu işi: bozuk JSON'u
// onarmak ve "dün akşam" gibi sözleri kesin aralığa çevirmek. Model
// {"k":"service.name","op":"LIKE","%loan%",[]} yazınca düğme boş kalıyordu;
// "dün akşam" için de son 24 saat seçiyordu.

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"
)

// nlRetryLine — bozuk çıktıdan sonraki tek denemenin eki.
const nlRetryLine = "\n\nÖnceki çıktın geçerli JSON değildi. Yalnız tek JSON nesnesi yaz; her filtrede k, op ve v alanları adıyla bulunsun, v metin dizisi olsun."

// nlBareValueRe — op'tan sonra adı yazılmamış değerler ("%loan%",[] ya da
// ["a","b"]). "v": doğruysa ":" yüzünden eşleşmez.
var nlBareValueRe = regexp.MustCompile(`("op"\s*:\s*"[^"]*")\s*,\s*((?:"(?:[^"\\]|\\.)*"|\[[^\[\]]*\])(?:\s*,\s*(?:"(?:[^"\\]|\\.)*"|\[[^\[\]]*\]))*)\s*\}`)

var nlStringRe = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

// repairNLJSON — SAF: adsız değerleri "v" alanına toplar. Değer eklemez.
func repairNLJSON(s string) string {
	return nlBareValueRe.ReplaceAllStringFunc(s, func(m string) string {
		g := nlBareValueRe.FindStringSubmatch(m)
		return g[1] + `,"v":[` + strings.Join(nlStringRe.FindAllString(g[2], -1), ",") + "]}"
	})
}

// parseNLQuery — SAF: gevezelik ve çit kırpılır, gerekirse onarılır.
func parseNLQuery(out string) (nlToQueryResponse, bool) {
	out = strings.TrimSpace(out)
	// v0.10.399 (CoSRE denetimi P3) — gevezelik küçük modelde beklenen hâl
	// ("İşte JSON: {…} umarım yardımcı olur"): ilk `{` … son `}`.
	if obj, ok := salvageJSONObject(out); ok {
		out = obj
	}
	for _, s := range []string{out, repairNLJSON(out)} {
		var p nlToQueryResponse
		if json.Unmarshal([]byte(s), &p) == nil {
			return p, true
		}
	}
	return nlToQueryResponse{}, false
}

// nlWindow — sunucunun çözdüğü aralık (sıfır = çözülmedi).
type nlWindow struct {
	From, To time.Time
	Label    string
}

var (
	// nlLastRe — yazılı kayan pencere ("son 7 günde", "son bir saat").
	nlLastRe = regexp.MustCompile(`(?:^|\s)son\s+(?:(?:\d+(?:[.,]\d+)?|yarım|çeyrek|bir|iki|üç|dört|beş|altı|yedi|sekiz|dokuz|on)\s*(?:bu[çc]uk\s+)?)?(?:dakika|dk|saat|gün|gun|hafta|ay)`)
	// nlClockMarkRe — sayı çiftini saat yapan işaret; "süresi 10-20 arası" ölçüdür.
	nlClockMarkRe = regexp.MustCompile(`\d:\d|(?:^|\s)(?:saat|dakika|önce|beri|yana|itibaren)`)
	// nlAfterPartRe — "akşamdan sonra": başı belli, sonu belirsiz.
	nlAfterPartRe = regexp.MustCompile(`(?:sabah|akşam|gece)[dt][ae]n\s+sonra`)
	nlDigitsRe    = regexp.MustCompile(`\d+`)
)

// nlPromptWindow — SAF: sorudaki gün / gün dilimi / saat aralığı; sıra sohbetin
// sırasıdır (saat, göreli gün, resolveTurnWindow). Sonuç kesin söz olarak
// modele ve ekrana gittiğinden emin olunmayan her biçim boş döner ve modelin
// hazır penceresi kalır: kayan pencere ("son 1 saat"), kıyas ("düne göre"),
// tekrar ("her gece"), birden çok gün dilimi.
func nlPromptWindow(prompt string, now time.Time, loc *time.Location) nlWindow {
	loc = chatLocOr(loc)
	norm := quotedTextRe.ReplaceAllString(normalizeGuidedMsg(prompt), " ")
	s := clockText(norm) // servis adı ("sabah-batch") gün dilimi sayılmaz
	toks := guidedTokens(s)
	if compareCueBaseline(norm, guidedTokens(norm)) != "" || nlLastRe.MatchString(s) || recurringPeriod(toks) {
		return nlWindow{}
	}
	days, bare := clockDays(s, now, loc)
	part := clockPartOf(bare)
	since := hasTok(toks, "beri", "itibaren", "yana")
	if !since || part == "" || clockSinceRe.MatchString(bare) {
		if len(days) > 0 || part != "" || nlClockMarkRe.MatchString(s) || clockSinceRe.MatchString(bare) {
			c := resolveTurnClock(norm, ChatContext{}, false, false, now, loc)
			if c.Set && c.Base == "" {
				return nlWindowOf(c.Win, now)
			}
			if c.Set || c.Future != "" {
				return nlWindow{}
			}
		}
		if since {
			return nlWindow{}
		}
	}
	if dayPartCount(toks) > 1 || hasTok(toks, "karşı") || nlAfterPartRe.MatchString(s) {
		return nlWindow{}
	}
	w, ok := periodWindow(toks, now, loc)
	if !ok || w.ToMs <= 0 {
		return nlWindow{}
	}
	out := nlWindowOf(w, now)
	if since { // "dün akşamdan beri": dilimin başından şimdiye
		out.To, out.Label = now, clockSinceLabel(out.From, loc)
	}
	return out
}

func nlWindowOf(w stateWindow, now time.Time) nlWindow {
	if w.RangeS <= 0 {
		return nlWindow{}
	}
	to := now
	if w.ToMs > 0 {
		to = time.UnixMilli(w.ToMs)
	}
	return nlWindow{From: to.Add(-time.Duration(w.RangeS) * time.Second), To: to, Label: w.Label}
}

func (w nlWindow) promptLine() string {
	if w.Label == "" {
		return ""
	}
	return "\n\nZaman aralığını sunucu uyguladı: " + w.Label + `. Zaman için filtre yazma; "explain" içinde bu aralığı söyle.`
}

// nlRollingRe — modelin explain'inde çözülen aralıkla çelişen kayan pencere.
var nlRollingRe = regexp.MustCompile(`(?i)son\s+(?:24\s+saat|(?:1|bir)\s+gün)(?:lük|lik|teki|deki|te|de)?`)

// apply — aralığı cevaba yazar. Hazır pencere eski istemci için kalır.
func (w nlWindow) apply(r *nlToQueryResponse) {
	if w.Label == "" {
		return
	}
	r.Range.FromMs, r.Range.ToMs, r.Range.Label = w.From.UnixMilli(), w.To.UnixMilli(), w.Label
	r.Explain = nlRollingRe.ReplaceAllString(r.Explain, w.Label)
}
