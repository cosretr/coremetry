package copilot

// trace_chain.go — v0.10.2511: zincir biçimi (SystemPromptTraceChain) çıktısının
// ayrıştırıcısı (FE frontend/src/lib/traceChain.ts parseTraceChain ikizi).
// Model: TÜR satırı, KARAR (iki paragraf), LOGLAR (5-6 cümle; v0.10.2524), Belirleyici
// satır (kanıttaki "[L3]" kimlikleri), [Kod bulgusu], Sonraki adım (maddeler).
// Belirleyici satırın metnini model YAZMAZ: UI kimliği kanıt künyesinden
// (traceEvidenceView.logIndex) çözer; bilinmeyen kimlik atılır.

import (
	"regexp"
	"strings"
)

// TraceChain — ayrıştırılmış zincir cevabı.
type TraceChain struct {
	Label   string
	Karar   string   // 1–2 paragraf, aralarında "\n\n"
	Logs    string   // LOGLAR cümleleri
	LogRefs []string // ["L2", "L1"] — tekil, ≤ TraceChainLogRefsMax, yazıldığı sırayla
	Code    string   // "Kod bulgusu" düzyazısı
	// CodeBlock / FixBlock — çitli bloklar (çit satırları dahil): kaynaktan alıntı
	// ve modelin önerdiği kod. Fix — "Önerilen düzeltme" cümlesi.
	CodeBlock string
	Fix       string
	FixBlock  string
	Next      []string // maddeler, ≤ TraceChainNextMax
}

// Zincir cevabının tavanları (istemle aynı sayılar).
const (
	TraceChainLogRefsMax = 2
	TraceChainNextMax    = 2
)

var (
	tcLogsRe    = regexp.MustCompile(`(?im)^[ \t]*(?:[*_#>-]+[ \t]*)*loglar(?:[ \t]+ne[ \t]+diyor)?[ \t]*(?:\*\*|__)?[ \t]*:[ \t]*(?:\*\*|__)?`)
	tcRefsRe    = regexp.MustCompile(`(?im)^[ \t]*(?:[*_#>-]+[ \t]*)*belirleyici[ \t]+satır(?:lar)?(?:ı)?[ \t]*(?:\*\*|__)?[ \t]*:[ \t]*(?:\*\*|__)?`)
	tcRefIDRe   = regexp.MustCompile(`\b[Ll](\d{1,3})\b`)
	tcBulletRe  = regexp.MustCompile(`^\s*(?:[-*•]|\d+[.)])\s+`)
	tcSectionRe = []*regexp.Regexp{tnKararRe, tcLogsRe, tcRefsRe, tnCodeRe, tnNextRe, tnFixRe}
)

// ParseTraceChain — SAF: model çıktısı → parçalar. Sıra dışı yazılmış
// bölümler de bulunur (her başlık kendi satırının başında).
func ParseTraceChain(text string) TraceChain {
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		if !tnWaitRe.MatchString(l) {
			lines = append(lines, l)
		}
	}
	i := 0
	for i < len(lines) && strings.TrimSpace(lines[i]) == "" {
		i++
	}
	var out TraceChain
	if i < len(lines) {
		if out.Label = MatchTraceNarrativeLabel(lines[i]); out.Label != "" {
			i++
		}
	}
	rest, fences := liftFences(strings.Join(lines[i:], "\n"))
	type cut struct{ at, body, idx int }
	var cuts []cut
	for k, re := range tcSectionRe {
		if m := re.FindStringIndex(rest); m != nil {
			cuts = append(cuts, cut{m[0], m[1], k})
		}
	}
	// başlıklar metindeki sırasıyla; ilk başlıktan önceki metin KARAR'dır.
	for a := 0; a < len(cuts); a++ {
		for b := a + 1; b < len(cuts); b++ {
			if cuts[b].at < cuts[a].at {
				cuts[a], cuts[b] = cuts[b], cuts[a]
			}
		}
	}
	part := func(k int) (string, bool) {
		for j, c := range cuts {
			if c.idx != k {
				continue
			}
			end := len(rest)
			if j+1 < len(cuts) {
				end = cuts[j+1].at
			}
			return rest[c.body:end], true
		}
		return "", false
	}
	if karar, ok := part(0); ok {
		out.Karar = tcParas(karar)
	} else if len(cuts) > 0 {
		out.Karar = tcParas(rest[:cuts[0].at])
	} else {
		out.Karar = tcParas(rest)
	}
	if s, ok := part(1); ok {
		out.Logs = tnFlat(s)
	}
	if s, ok := part(2); ok {
		out.LogRefs = ParseTraceChainRefs(s)
	}
	if s, ok := part(3); ok {
		out.Code, out.CodeBlock = splitFences(s, fences)
	}
	if s, ok := part(5); ok {
		out.Fix, out.FixBlock = splitFences(s, fences)
	}
	if s, ok := part(4); ok {
		out.Next = tcBullets(s)
	}
	out.Karar, out.Logs = unliftFlat(out.Karar, fences), unliftFlat(out.Logs, fences)
	for k := range out.Next {
		out.Next[k] = unliftFlat(out.Next[k], fences)
	}
	return out
}

// tcParas — KARAR en çok iki paragraf; fazlası ikinciye katılır.
func tcParas(s string) string { return tnParas(s) }

// ParseTraceChainRefs — SAF: "L2, L5" → ["L2","L5"] (tekil, ≤2). "yok" → nil.
func ParseTraceChainRefs(s string) []string {
	var out []string
	for _, m := range tcRefIDRe.FindAllStringSubmatch(s, -1) {
		id := "L" + strings.TrimLeft(m[1], "0")
		if id == "L" || containsString(out, id) {
			continue
		}
		out = append(out, id)
		if len(out) >= TraceChainLogRefsMax {
			break
		}
	}
	return out
}

// tcBullets — SAF: Sonraki adım maddeleri (madde işareti yoksa tek madde).
func tcBullets(s string) []string {
	var out []string
	for _, ln := range strings.Split(s, "\n") {
		t := strings.TrimSpace(ln)
		if t == "" {
			continue
		}
		if tcBulletRe.MatchString(t) || len(out) == 0 {
			if p := tnPlain(tcBulletRe.ReplaceAllString(t, "")); p != "" {
				out = append(out, p)
			}
			continue
		}
		out[len(out)-1] += " " + tnPlain(t) // madde devamı
	}
	if len(out) > TraceChainNextMax {
		out = out[:TraceChainNextMax]
	}
	return out
}

func containsString(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// tcLeakIDRe — metne sızmış satır kimliği ("[L2]", "L2"; yalnız büyük L).
var tcLeakIDRe = regexp.MustCompile(`\[?\bL(\d{1,3})\b\]?`)

// tcHeadRes — bölüm başlıkları (Belirleyici satır bölümünün bittiği yer).
var tcOtherHeadRes = []*regexp.Regexp{tnKararRe, tcLogsRe, tnCodeRe, tnFixRe, tnNextRe}

// TidyTraceChainLogIDs — SAF (v0.10.2523, operatör-bildirimli: "L2 ve L8
// satırları …" okurun çözemediği kimlik metne sızdı). KARAR / LOGLAR /
// Kod bulgusu / Sonraki adım metnindeki "[Ln]" ya da "Ln" belirteci, kimlik
// çözülüyorsa rows[id] ("<saat> <servis>") ile değişir, çözülmüyorsa
// silinir. "Belirleyici satır" bölümündeki kimliklere dokunulmaz (UI onları
// çözer). FE traceChain.ts replaceTraceLogIds ikizi.
func TidyTraceChainLogIDs(answer string, rows map[string]string) string {
	lines := strings.Split(answer, "\n")
	inRefs, inFence := false, false
	for i, ln := range lines {
		if isFenceLine(ln) {
			inFence = !inFence
			continue
		}
		if inFence { // kodun içindeki "L2" satır kimliği değildir
			continue
		}
		if tcRefsRe.MatchString(ln) {
			inRefs = true
			continue
		}
		for _, re := range tcOtherHeadRes {
			if re.MatchString(ln) {
				inRefs = false
				break
			}
		}
		if inRefs || !tcLeakIDRe.MatchString(ln) {
			continue
		}
		out := tcLeakIDRe.ReplaceAllStringFunc(ln, func(m string) string {
			id := "L" + strings.TrimLeft(tcLeakIDRe.FindStringSubmatch(m)[1], "0")
			return rows[id]
		})
		lines[i] = tcTidySpaces(out)
	}
	return strings.Join(lines, "\n")
}

// tcFaultDenialRe — "arıza değil, [bir ]" girişi: istemdeki Business hata
// örneğinin ("Bu bir arıza değil, business hata: …") kalıbı.
var tcFaultDenialRe = regexp.MustCompile(`(?i)\barıza değil,[ \t]+(?:bir[ \t]+)?`)

// traceChainFaultDenialOK — "arıza değil" diyebilen TÜR'ler (istem, 2. paragraf kuralı).
var traceChainFaultDenialOK = []string{"Business hata", "Başarılı"}

// TidyTraceChainFaultDenial — SAF (v0.10.2628). v0.10.2519'da operatörün
// bildirdiği "arıza değil, bağımlılık hatası" çelişkisi istem kuralıyla
// kapatılmıştı; prod küçük modeli örnekteki kalıbı ara sıra başka TÜR'e de
// taşıyor (prod eval trace-chain-root-ok-child-failed). TÜR Business hata /
// Başarılı DEĞİLSE çelişkili giriş silinir: "Bu bir arıza değil, bağımlılık
// hatasıdır" → "Bu bir bağımlılık hatasıdır". Yalnız virgüllü kalıp; başka
// yazım, TÜR'süz metin ve izinli TÜR aynen.
func TidyTraceChainFaultDenial(answer string) string {
	label := ParseTraceChain(answer).Label
	if label == "" || containsString(traceChainFaultDenialOK, label) || !tcFaultDenialRe.MatchString(answer) {
		return answer
	}
	return tcFaultDenialRe.ReplaceAllString(answer, "")
}

var (
	tcMultiSpaceRe = regexp.MustCompile(`[ \t]{2,}`)
	tcSpacePunctRe = regexp.MustCompile(`[ \t]+([,.;:)])`)
	tcEmptyParenRe = regexp.MustCompile(`\(\s*\)`)
)

// tcTidySpaces — silinen kimliğin bıraktığı çift boşluk / boş parantez.
func tcTidySpaces(s string) string {
	lead := s[:len(s)-len(strings.TrimLeft(s, " \t"))]
	body := tcEmptyParenRe.ReplaceAllString(strings.TrimLeft(s, " \t"), "")
	body = tcSpacePunctRe.ReplaceAllString(tcMultiSpaceRe.ReplaceAllString(body, " "), "$1")
	return lead + strings.TrimRight(body, " \t")
}

// PlainText — zincir cevabının düz metin hâli (MCP / eval).
func (c TraceChain) PlainText() string {
	var b strings.Builder
	if c.Label != "" {
		b.WriteString(c.Label + "\n")
	}
	if c.Karar != "" {
		b.WriteString("KARAR: " + c.Karar + "\n")
	}
	if c.Logs != "" {
		b.WriteString("LOGLAR: " + c.Logs + "\n")
	}
	if len(c.LogRefs) > 0 {
		b.WriteString("Belirleyici satır: " + strings.Join(c.LogRefs, ", ") + "\n")
	}
	if c.Code != "" {
		b.WriteString("Kod bulgusu: " + c.Code + "\n")
	}
	if c.Fix != "" {
		b.WriteString("Önerilen düzeltme: " + c.Fix + "\n")
	}
	if len(c.Next) > 0 {
		b.WriteString("Sonraki adım:\n- " + strings.Join(c.Next, "\n- ") + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}
