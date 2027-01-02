package copilot

// trace_chain_guard.go — zincir cevabında sunucunun kesin bildiği parçalar.
// Küçük model TÜR'ü yanlış seçiyor, log yokken LOGLAR'a span'leri yeniden
// anlatıyordu. Kanıttan hesaplanan karar (api/trace_explain_verdict.go) burada
// cevaba işlenir; akan ve akmayan yol aynı satır makinesinden geçer.

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// TraceChainGuard — sunucunun dayattığı parçalar; boş alan = karışma.
type TraceChainGuard struct {
	Label  string // TÜR
	NoLogs string // LOGLAR'ın sabit cümlesi (log yok / okunamadı)
	Lead   string // KARAR isteğin başarılı bittiğini söylemiyorsa başına eklenir
}

// traceGuardHoldRunes — satırın başlık olup olmadığı bu kadar harften önce
// belli değilse bekletilir (en uzun başlık "Belirleyici satırlar:" + işaretler).
const traceGuardHoldRunes = 40

var (
	tcSaysOKRe = regexp.MustCompile(`(?i)başarı(?:lı|yla)`)
	// Metnin TÜR'ü başka söylediği kalıp: "Bu bir bağımlılık hatasıdır".
	tcOtherKindRe = regexp.MustCompile(`Bu bir (?:(?:bağımlılık|altyapı|uygulama|yetki|zaman aşımı) (hatası\p{L}*)|zaman aşımı|arıza(?:dır)?[;:.])`)
)

// fixKind — TÜR sunucudan geldiyse "Bu bir <başka tür>" cümlesi ona uyar:
// iş hatasında tür değişir, başarılı istekte söz alttaki çağrıya bağlanır.
func (g TraceChainGuard) fixKind(s string) string {
	switch g.Label {
	case "Business hata":
		return tcOtherKindRe.ReplaceAllStringFunc(s, func(m string) string {
			if sub := tcOtherKindRe.FindStringSubmatch(m); sub[1] != "" {
				return "Bu bir business " + sub[1]
			}
			return m
		})
	case "Başarılı":
		return tcOtherKindRe.ReplaceAllStringFunc(s, func(m string) string {
			return "Alttaki çağrıdaki sorun bir " + strings.TrimPrefix(m, "Bu bir ")
		})
	}
	return s
}

// Apply — SAF: bitmiş cevaba uygular.
func (g TraceChainGuard) Apply(answer string) string {
	if g == (TraceChainGuard{}) {
		return answer
	}
	var b strings.Builder
	write, done := g.Stream(func(s string) { b.WriteString(s) })
	write(answer)
	done()
	out := b.String()
	karar := tnKararRe.FindStringIndex(out)
	if karar == nil { // biçimsiz (odaklı soruya düz) cevap
		return out
	}
	if g.NoLogs != "" && !tcLogsRe.MatchString(out) {
		at := len(out)
		for _, re := range []*regexp.Regexp{tcRefsRe, tnCodeRe, tnFixRe, tnNextRe} {
			if m := re.FindStringIndex(out); m != nil && m[0] > karar[1] {
				at = min(at, m[0])
			}
		}
		out = strings.TrimRight(out[:at], "\n") + "\nLOGLAR: " + g.NoLogs + "\n" + out[at:]
	}
	out = g.fixKind(out)
	if g.Lead != "" && !tcSaysOKRe.MatchString(ParseTraceChain(out).Karar) {
		out = out[:karar[1]] + g.Lead + " " + strings.TrimLeft(out[karar[1]:], " \t")
	}
	return out
}

// Stream — akan cevabın süzgeci: write parça alır, done kalanı boşaltır.
func (g TraceChainGuard) Stream(emit func(string)) (write func(string), done func()) {
	if g == (TraceChainGuard{}) {
		return emit, func() {}
	}
	s := &traceGuardStream{g: g, emit: emit}
	return s.write, s.done
}

type traceGuardStream struct {
	g         TraceChainGuard
	emit      func(string)
	cur       string // satırın bekleyen kısmı
	decided   bool   // satırın ne olduğu belli
	drop      bool   // satırın kalanı atılır
	labelDone bool
	skip      bool // sabitlenen bölümün içi: sonraki başlığa dek at
	logsDone  bool
	fence     bool
}

func (s *traceGuardStream) write(d string) {
	for {
		i := strings.IndexByte(d, '\n')
		if i < 0 {
			s.cur += d
			s.flush(false)
			return
		}
		s.cur += d[:i]
		s.flush(true)
		if !s.drop {
			s.emit("\n")
		}
		s.decided, s.drop = false, false
		d = d[i+1:]
	}
}

func (s *traceGuardStream) done() { s.flush(true) }

// flush — end: satır bitti. Karar verilmişse bekleyen kısmı yazar ya da atar.
func (s *traceGuardStream) flush(end bool) {
	if !s.decided && !s.decide(end) {
		return
	}
	s.decided = true
	if !s.drop && s.cur != "" {
		s.emit(s.cur)
	}
	s.cur = ""
}

// decide — satırın türü; false = daha çok harf gerek.
func (s *traceGuardStream) decide(end bool) bool {
	line := s.cur
	short := !end && utf8.RuneCountInString(line) < traceGuardHoldRunes
	if !s.labelDone {
		if tnWaitRe.MatchString(line) || (end && strings.TrimSpace(line) == "") {
			return true
		}
		if short {
			return false
		}
		s.labelDone = true
		if s.g.Label != "" {
			if MatchTraceNarrativeLabel(line) != "" {
				s.cur = s.g.Label
				return true
			}
			if tnKararRe.MatchString(line) {
				s.emit(s.g.Label + "\n")
				return true
			}
		}
	}
	if s.g.NoLogs == "" {
		return true
	}
	if isFenceLine(line) && !s.skip {
		s.fence = !s.fence
		return true
	}
	if s.fence {
		return true
	}
	switch {
	case tcLogsRe.MatchString(line):
		if !s.logsDone {
			s.emit("LOGLAR: " + s.g.NoLogs + "\n")
		}
		s.logsDone, s.skip, s.drop = true, true, true
	case tcRefsRe.MatchString(line):
		s.emit("Belirleyici satır: yok")
		s.skip, s.drop = true, true
		s.emit("\n")
	case tnKararRe.MatchString(line), tnCodeRe.MatchString(line), tnFixRe.MatchString(line), tnNextRe.MatchString(line):
		s.skip = false
	case short:
		return false
	case s.skip:
		s.drop = true
	}
	return true
}

var (
	tcSpanIDParenRe = regexp.MustCompile(`(?i)[ \t]*\(span(?:[ _]?id| kimliği)?[: ]*[0-9a-f]{16}\)`)
	tcPrevalenceRe  = regexp.MustCompile(`(YAYGINLIK|Yaygınlık|yaygınlık) verisi(ne|nden|nin|nde|ni)?`)
	tcSelfTimeRe    = regexp.MustCompile(`(^|[^\p{L}])(?:servis içi )?(öz|Öz) süre`)
	tcPrevSuffix    = map[string]string{"": "", "ne": "na", "nden": "ndan", "nin": "nın", "nde": "nda", "ni": "nı"}
)

// TidyTraceChainInternalNames — SAF: kanıtın iç adları ("YAYGINLIK verisi",
// "span id 3a4a…", "öz süre") okurun diline çevrilir; kod bloğuna dokunulmaz.
func TidyTraceChainInternalNames(answer string) string {
	lines, fence := strings.Split(answer, "\n"), false
	for i, ln := range lines {
		if isFenceLine(ln) {
			fence = !fence
			continue
		}
		if fence {
			continue
		}
		ln = tcSpanIDParenRe.ReplaceAllString(ln, "")
		ln = tcPrevalenceRe.ReplaceAllStringFunc(ln, func(m string) string {
			p := tcPrevalenceRe.FindStringSubmatch(m)
			head := "Çağrı sayımı"
			if p[1] == "yaygınlık" {
				head = "çağrı sayımı"
			}
			return head + tcPrevSuffix[p[2]]
		})
		ln = tcSelfTimeRe.ReplaceAllStringFunc(ln, func(m string) string {
			p := tcSelfTimeRe.FindStringSubmatch(m)
			if p[2] == "Öz" {
				return p[1] + "Servis içi süre"
			}
			return p[1] + "servis içi süre"
		})
		lines[i] = ln
	}
	return strings.Join(lines, "\n")
}
