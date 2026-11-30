package api

// trace_explain_tidy.go — v0.10.2505 (operatör-bildirimli: "Trace açıklaması
// bu haliyle karışık gözüküyor, bazı CLIENT SERVER POST tekrar ediyor.
// Sadeleştirelim, daha okunabilir yapalım ve karar kısmındaki yazıyı da
// uzatalım.").
//
// Bölümlü trace açıklamasını MODEL yazar (copilot.systemTraceBody); biçimi
// istem belirler. İstem v0.10.2505'de sadeleşti, ama küçük yerel modeller
// biçim kuralını her zaman tutmaz. "Sunucu toplar, model anlatır" emsaliyle
// (trace_explain_latency_owner.go) iki şey mekanik garanti edilir — ikisi de
// SAF, yalnız biçim; hiçbir olgu eklenmez ya da silinmez:
//
//  1. Süre biçimi: "1624.722704 ms" gibi ham süre ürünün süre biçimine
//     (tracechain.FmtMs: 1 sn altı ms, üstü saniye ve iki ondalık) çevrilir.
//     Tırnak, ters tırnak ve kod çiti içi DOKUNULMAZ (log / exception
//     alıntısı birebir kalır — copilot quoteVerbatimRule).
//  2. Kritik Yol: "Operasyon" ve "En yavaş bileşen" satırları aynı bileşeni
//     söylüyorsa (kök istek en yavaş bileşenin kendisi) tek satır olur:
//     "Operasyon ve en yavaş bileşen: …" (hatalı trace'te kök "Giriş"). Birleştirme yalnız Operasyon
//     satırının her sözcüğü En yavaş bileşen satırında da geçiyorsa yapılır
//     (bilgi kaybı yok).
//
// Anlatım biçimine uygulanmaz (orada model yalnız TÜR + KARAR yazar, kanıtı
// UI çizer). Arşivdeki eski cevaplar değişmez: son işlem yalnız üretimde.

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/cilcenk/coremetry/internal/tracechain"
)

// tidyTraceSectionsAnswer — SAF: bölümlü trace cevabının mekanik son işlemi.
// Boş cevap ve değişecek yeri olmayan cevap bayt bayt aynı döner.
func tidyTraceSectionsAnswer(answer string) string {
	if strings.TrimSpace(answer) == "" {
		return answer
	}
	return tidyTraceCritPath(tidyTraceDurations(answer))
}

var (
	tidyFenceRe = regexp.MustCompile("^\\s{0,3}(```|~~~)")
	// Alıntı / kod aralıkları: içleri süre biçiminden muaf.
	tidyQuotedRe = regexp.MustCompile("\"[^\"\n]*\"|“[^”\n]*”|«[^»\n]*»|`[^`\n]*`")
	// "<sayı> ms": sayının önünde rakam / nokta / virgül / harf yok (kimlik,
	// sürüm ve binlik ayraçlı sayı parçası süre sayılmaz).
	tidyMsRe = regexp.MustCompile(`(^|[^0-9A-Za-z_.,])(\d+(?:\.\d+)?)[ \x{00a0}]?ms\b`)
)

// tidyTraceDurations — SAF: çit ve alıntı dışındaki ham süreleri biçimler.
func tidyTraceDurations(s string) string {
	lines := strings.Split(s, "\n")
	inFence := false
	for i, ln := range lines {
		if tidyFenceRe.MatchString(ln) {
			inFence = !inFence
			continue
		}
		if inFence || !strings.Contains(ln, "ms") {
			continue
		}
		var b strings.Builder
		last := 0
		for _, q := range tidyQuotedRe.FindAllStringIndex(ln, -1) {
			b.WriteString(tidyMsSegment(ln[last:q[0]]))
			b.WriteString(ln[q[0]:q[1]])
			last = q[1]
		}
		b.WriteString(tidyMsSegment(ln[last:]))
		lines[i] = b.String()
	}
	return strings.Join(lines, "\n")
}

// tidyMsSegment — SAF: yalnız HAM süreler değişir: ≥ 1000 ms ya da en az iki
// ondalık hane. "850 ms", "6.6 ms" aynen kalır.
func tidyMsSegment(seg string) string {
	return tidyMsRe.ReplaceAllStringFunc(seg, func(m string) string {
		sub := tidyMsRe.FindStringSubmatch(m)
		v, err := strconv.ParseFloat(sub[2], 64)
		if err != nil {
			return m
		}
		frac := 0
		if _, f, ok := strings.Cut(sub[2], "."); ok {
			frac = len(f)
		}
		if v < 1000 && frac < 2 {
			return m
		}
		return sub[1] + tracechain.FmtMs(v)
	})
}

var (
	tidyOpRe   = regexp.MustCompile(`(?i)^(\s{0,3}[-*•]\s+)(?:\*\*|__)?\s*(operasyon|giriş)\s*(?:\*\*|__)?\s*:\s*(?:\*\*|__)?\s*(.+)$`)
	tidySlowRe = regexp.MustCompile(`(?i)^\s{0,3}[-*•]\s+(?:\*\*|__)?\s*en yavaş bileşen\s*(?:\*\*|__)?\s*:\s*(?:\*\*|__)?\s*(.+)$`)
)

// tidyTraceCritPath — SAF: Kritik Yol bölümünde aynı bileşeni söyleyen iki
// satırı teke indirir (dosya başlığı 2. madde).
func tidyTraceCritPath(s string) string {
	lines := strings.Split(s, "\n")
	in, op, slow := false, -1, -1
	for i, ln := range lines {
		if name, ok := tidySectionHead(ln); ok {
			if in {
				break // Kritik Yol bitti
			}
			in = strings.EqualFold(name, "kritik yol")
			continue
		}
		if !in {
			continue
		}
		if op < 0 && tidyOpRe.MatchString(ln) {
			op = i
		} else if slow < 0 && tidySlowRe.MatchString(ln) {
			slow = i
		}
	}
	if op < 0 || slow < 0 {
		return s
	}
	om, sm := tidyOpRe.FindStringSubmatch(lines[op]), tidySlowRe.FindStringSubmatch(lines[slow])
	if !tidySameComponent(om[3], sm[1]) {
		return s
	}
	label := "Operasyon" // hatalı trace'te kök "Giriş" diye anılır (v0.10.2505)
	if !strings.EqualFold(om[2], "operasyon") {
		label = "Giriş"
	}
	lines[op] = om[1] + label + " ve en yavaş bileşen: " + strings.TrimSpace(sm[1])
	return strings.Join(append(lines[:slow:slow], lines[slow+1:]...), "\n")
}

// tidySectionHead — SAF: satır tek başına bir bölüm başlığı mı ("**Ad**",
// "**Ad:**", "## Ad" ya da düz "Kritik Yol"); madde ve düzyazı değildir.
func tidySectionHead(ln string) (string, bool) {
	t := strings.TrimSpace(ln)
	switch {
	case strings.HasPrefix(t, "#"):
		t = strings.TrimLeft(t, "# ")
	case len(t) > 4 && (strings.HasPrefix(t, "**") || strings.HasPrefix(t, "__")) && (strings.HasSuffix(strings.TrimRight(t, ": "), "**") || strings.HasSuffix(strings.TrimRight(t, ": "), "__")):
	case strings.EqualFold(strings.TrimRight(t, ": "), "kritik yol"):
	default:
		return "", false
	}
	t = strings.TrimSpace(strings.Trim(strings.TrimSpace(t), "*_: "))
	return t, t != "" && !strings.ContainsAny(t, "*")
}

// tidySameComponent — SAF: Operasyon satırının HER sözcüğü En yavaş bileşen
// satırında geçiyor mu (o satır süre ve payı ekler). Giden çağrı türü
// (CLIENT / PRODUCER / CONSUMER) yalnız yavaş bileşende varsa bileşen kök
// istek değildir → birleştirilmez.
func tidySameComponent(op, slow string) bool {
	ot, st := tidyTokens(op), tidyTokens(slow)
	if len(ot) == 0 {
		return false
	}
	has := make(map[string]bool, len(st))
	for _, t := range st {
		has[t] = true
	}
	for _, t := range ot {
		if !has[t] {
			return false
		}
	}
	oh := make(map[string]bool, len(ot))
	for _, t := range ot {
		oh[t] = true
	}
	for _, k := range []string{"client", "producer", "consumer"} {
		if has[k] && !oh[k] {
			return false
		}
	}
	return true
}

func tidyTokens(s string) []string {
	s = strings.NewReplacer("**", " ", "__", " ", "`", " ", "·", " ", "→", " ").Replace(strings.ToLower(s))
	var out []string
	for _, f := range strings.Fields(s) {
		if t := strings.Trim(f, ".,;:()"); t != "" {
			out = append(out, t)
		}
	}
	return out
}
