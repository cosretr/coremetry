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

// nlPromptWindow — SAF: sorudaki gün / gün dilimi / saat aralığı. Sohbetin
// çözücüsü (resolveTurnWindow); kayan pencere ("son 1 saat") hazır pencere
// olarak modelde kalır, kıyas deyişi ("düne göre") aralık değildir.
func nlPromptWindow(prompt string, now time.Time, loc *time.Location) nlWindow {
	norm := normalizeGuidedMsg(prompt)
	toks := guidedTokens(norm)
	if compareCueBaseline(norm, toks) != "" {
		return nlWindow{}
	}
	w, ok := resolveTurnWindow(norm, toks, ChatContext{}, now, loc)
	if !ok || w.ToMs <= 0 || w.RangeS <= 0 {
		return nlWindow{}
	}
	to := time.UnixMilli(w.ToMs)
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
