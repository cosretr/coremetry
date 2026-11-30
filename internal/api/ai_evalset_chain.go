package api

// ai_evalset_chain.go — v0.10.2511: trace açıklamasının ZİNCİR biçimi
// (varsayılan) için deterministik (hakem modelsiz) evalset beklentileri.
// Yüzey "TraceChain" (copilot.SystemPromptTraceChain; üretim etiketi
// explain-trace, ctx traceNarrativeCtx ile aynı düşünme/tavan).
//
// Ölçüler (copilot.ParseTraceChain üzerinden):
//   - TÜR kapalı kümede VE fikstürün beklediği etiket;
//   - KARAR en çok iki paragraf ve [evalChainMinWords, evalChainMaxWords]
//     kelime (istem 90-130; küçük model payı);
//   - belirleyici mesaj / kod (quotes) cevapta BİREBİR;
//   - identity: İSTEK KİMLİĞİ değerleri (operasyon, fonksiyon ve kanal kodu)
//     KARAR'da BİREBİR;
//   - noCodes: blok yokken KARAR "fonksiyon kodu" / "kanal kodu" yazmaz
//     (uydurma kod yok);
//   - kararAnyOf: her grup için KARAR'da gruptan en az bir ifade (harf
//     duyarsız) — ör. kök başarılı döndü ama alt çağrı düştü;
//   - kararNoClause (v0.10.2519): her grubun TÜM ifadeleri KARAR'ın aynı
//     yan cümlesinde geçmez (ör. alt çağrının adı + çağıranın 422'si —
//     çağıranın kodu çağrılana yüklenmez); yan cümle = nokta, virgül, noktalı
//     virgül, iki nokta ya da "ama / ancak / fakat / but" ile ayrılan parça;
//   - "arıza değil" (v0.10.2519, her vakada): yalnız TÜR Business hata ya da
//     Başarılı iken yazılabilir;
//   - log kimlikleri: fikstürün LOGLAR'ında "[Ln]" varsa cevap en az bir
//     kimlik verir ve verdiği her kimlik fikstürde vardır; LOGLAR log
//     olmadığını söylüyorsa cevap da söyler;
//   - Sonraki adım 1–2 madde; ham alan dökümü yok (kod biçimli sözcük ≤ 8;
//     alıntılar ve kimlik değerleri sayılmaz).

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/cilcenk/coremetry/internal/copilot"
)

const (
	evalSurfaceTraceChain = "TraceChain"
	evalChainMinWords     = 70
	evalChainMaxWords     = 150
	evalChainMaxCodeToks  = 8
)

var evalChainRefRe = regexp.MustCompile(`(?m)^- \[(L\d+)\] `)

// evalChainExpect — expect.chain (yalnız TraceChain yüzeyi; orada zorunlu).
type evalChainExpect struct {
	Label      string     `json:"label"`
	Quotes     []string   `json:"quotes,omitempty"`
	Identity   []string   `json:"identity,omitempty"`
	NoCodes    bool       `json:"noCodes,omitempty"`
	KararAnyOf [][]string `json:"kararAnyOf,omitempty"`
	// KararNoClause — v0.10.2519: aynı yan cümlede birlikte geçmeyecek ifadeler.
	KararNoClause [][]string `json:"kararNoClause,omitempty"`
}

// evalChainClauseSplit — yan cümle ayırıcıları (küçük harfli metinde).
var evalChainClauseSplit = regexp.MustCompile(`[.,;:]\s|\s(?:ama|ancak|fakat|but)\s`)

// evalChainLeakIDRe — v0.10.2523: KARAR / LOGLAR metnine sızmış satır kimliği.
var evalChainLeakIDRe = regexp.MustCompile(`\bL\d{1,3}\b`)

// evalChainFaultDenialOK — "arıza değil" diyebilen TÜR'ler.
var evalChainFaultDenialOK = []string{"Business hata", "Başarılı"}

// evalChainFixtureRefs — SAF: fikstür LOGLAR satırlarının kimlikleri.
func evalChainFixtureRefs(user string) []string {
	var out []string
	for _, m := range evalChainRefRe.FindAllStringSubmatch(user, -1) {
		out = append(out, m[1])
	}
	return out
}

// evalChainNoCodePhrases — blok yokken KARAR'da geçmemesi gereken ifadeler.
var evalChainNoCodePhrases = []string{"fonksiyon kodu", "kanal kodu", "function code", "channel code"}

// evalChainFails — SAF: zincir beklentisinin ihlalleri.
func evalChainFails(e *evalChainExpect, user, answer string) []string {
	if e == nil {
		return nil
	}
	var fails []string
	c := copilot.ParseTraceChain(answer)
	switch {
	case c.Label == "":
		fails = append(fails, "chain: label missing or not in the closed set")
	case c.Label != e.Label:
		fails = append(fails, fmt.Sprintf("chain: label %q, want %q", c.Label, e.Label))
	}
	if p := evalChainRawParas(answer); c.Karar == "" || p > 2 {
		fails = append(fails, fmt.Sprintf("chain: KARAR %d paragraphs, want 1-2", p))
	}
	if w := len(strings.Fields(c.Karar)); w < evalChainMinWords || w > evalChainMaxWords {
		fails = append(fails, fmt.Sprintf("chain: KARAR %d words, want %d-%d", w, evalChainMinWords, evalChainMaxWords))
	}
	for _, q := range e.Quotes {
		if !strings.Contains(answer, q) {
			fails = append(fails, "chain: decisive value not quoted verbatim: "+q)
		}
	}
	for _, v := range e.Identity {
		if !strings.Contains(c.Karar, v) {
			fails = append(fails, "chain: request identity missing in KARAR: "+v)
		}
	}
	low := strings.ToLower(c.Karar)
	if e.NoCodes {
		for _, ph := range evalChainNoCodePhrases {
			if strings.Contains(low, ph) {
				fails = append(fails, "chain: invented business code (no İSTEK KİMLİĞİ): "+ph)
			}
		}
	}
	for _, grp := range e.KararAnyOf {
		hit := false
		for _, g := range grp {
			if strings.Contains(low, strings.ToLower(g)) {
				hit = true
				break
			}
		}
		if !hit {
			fails = append(fails, "chain: KARAR must say one of "+strings.Join(grp, " | "))
		}
	}
	for _, grp := range e.KararNoClause {
		for _, cl := range evalChainClauseSplit.Split(low, -1) {
			all := len(grp) > 0
			for _, g := range grp {
				if !strings.Contains(cl, strings.ToLower(g)) {
					all = false
					break
				}
			}
			if all {
				fails = append(fails, "chain: KARAR puts together in one clause: "+strings.Join(grp, " + "))
				break
			}
		}
	}
	if evalChainLeakIDRe.MatchString(c.Karar + " " + c.Logs) { // v0.10.2523
		fails = append(fails, "chain: log row id in KARAR / LOGLAR text")
	}
	if c.Label != "" && !slices.Contains(evalChainFaultDenialOK, c.Label) && strings.Contains(low, "arıza değil") {
		fails = append(fails, `chain: "arıza değil" under label `+c.Label)
	}
	if refs := evalChainFixtureRefs(user); len(refs) > 0 {
		if len(c.LogRefs) == 0 {
			fails = append(fails, "chain: no decisive log row id")
		}
		for _, r := range c.LogRefs {
			if !slices.Contains(refs, r) {
				fails = append(fails, "chain: unknown log row id "+r)
			}
		}
	} else if evalFixtureLogsAbsent(user) {
		l := strings.ToLower(c.Logs + " " + c.Karar)
		if !strings.Contains(l, "log bulunamadı") && !strings.Contains(l, "loglar okunamadı") && !strings.Contains(l, "log okunamadı") {
			fails = append(fails, "chain: fixture has no logs but the answer does not say so")
		}
	}
	if n := len(c.Next); n == 0 {
		fails = append(fails, "chain: next step missing")
	}
	allowed := append(append([]string(nil), e.Quotes...), e.Identity...)
	if n := copilot.CountCodeTokens(c.Karar+" "+c.Logs+" "+strings.Join(c.Next, " "), allowed); n > evalChainMaxCodeToks {
		fails = append(fails, fmt.Sprintf("chain: %d code-like tokens > %d (raw field dump)", n, evalChainMaxCodeToks))
	}
	return fails
}

// evalChainFixtureErr — SAF: fikstür doğrulaması ("" = geçerli).
func evalChainFixtureErr(c evalCase) string {
	e := c.Expect.Chain
	switch {
	case (c.Surface == evalSurfaceTraceChain) != (e != nil):
		return "chain beklentisi yalnız TraceChain yüzeyinde ve orada zorunlu"
	case e == nil:
		return ""
	case !slices.Contains(copilot.TraceNarrativeLabels, e.Label):
		return fmt.Sprintf("chain.label %q kapalı kümede değil", e.Label)
	case len(e.Identity) > 0 && !strings.Contains(c.User, "İSTEK KİMLİĞİ"):
		return "chain.identity için kanıtta İSTEK KİMLİĞİ bloğu olmalı"
	case e.NoCodes && strings.Contains(c.User, "İSTEK KİMLİĞİ"):
		return "chain.noCodes yalnız İSTEK KİMLİĞİ olmayan kanıtta"
	}
	for _, grp := range e.KararNoClause {
		for _, g := range grp {
			if !strings.Contains(c.User, g) {
				return "chain.kararNoClause değeri kanıtta (user) birebir geçmeli: " + g
			}
		}
	}
	for _, q := range append(append([]string(nil), e.Quotes...), e.Identity...) {
		if !strings.Contains(c.User, q) {
			return "chain değeri kanıtta (user) birebir geçmeli: " + q
		}
	}
	return ""
}

// evalChainRawParas — SAF: ham cevaptaki KARAR paragraf sayısı (ayrıştırıcı
// katlamadan önce; LOGLAR / Belirleyici satır / Kod bulgusu / Sonraki adım öncesi).
func evalChainRawParas(answer string) int {
	head := answer
	for _, cut := range []string{"\nLOGLAR:", "\n**LOGLAR", "\nBelirleyici satır", "\n**Belirleyici"} {
		if i := strings.Index(head, cut); i >= 0 {
			head = head[:i]
		}
	}
	return evalRawKararParas(head)
}
