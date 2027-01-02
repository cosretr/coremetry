package copilot

// trace_chain_guard.go — zincir cevabında sunucunun kesin bildiği parçalar.
// Küçük model TÜR'ü yanlış seçiyor, log yokken LOGLAR'a span'leri yeniden
// anlatıyordu. Kanıttan hesaplanan karar (api/trace_explain_verdict.go) burada
// cevaba işlenir; akan ve akmayan yol aynı satır makinesinden geçer.

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// TraceChainGuard — sunucunun dayattığı parçalar; boş alan = karışma.
type TraceChainGuard struct {
	Label  string // TÜR
	NoLogs string // LOGLAR'ın sabit cümlesi (log yok / okunamadı / hatayla bağı yok)
	Lead   string // KARAR isteğin başarılı bittiğini söylemiyorsa başına eklenir
	Check  string // KARAR doğrulama gereğini söylemiyorsa sonuna eklenir
}

// traceGuardHoldRunes — satırın başlık olup olmadığı bu kadar harften önce
// belli değilse bekletilir (en uzun başlık "Belirleyici satırlar:" + işaretler).
const traceGuardHoldRunes = 40

var (
	// Başarı sözü ve ondan sonraki yan cümle; olumsuzu başarı sayılmaz.
	tcSaysOKRe  = regexp.MustCompile(`(?i)başarı(?:lı|yla)[^.,;:(\n]*`)
	tcNegatedRe = regexp.MustCompile(`(?i)değil|\p{L}m[ae](?:d[ıi]|m[ıi]ş|z(?:\P{L}|$)|yan|yen)|\p{L}[ae]m[ae]d|\p{L}m[ıiuü]yor`)
	// "TÜR: …", "TÜR (sunucu saptadı): …" — kanıttaki satırın kopyası da.
	tcLabelHeadRe   = regexp.MustCompile(`(?i)^\s*(?:[*_#>-]+\s*)*(?:tür|tur|type|etiket)\s*(?:\([^)]*\))?\s*(?:\*\*|__)?\s*:`)
	tcInlineKararRe = regexp.MustCompile(`(?:\*\*|__)?KARAR[ \t]*(?:\*\*|__)?[ \t]*:`)
	// Sonraki adım'ın tanınmayan yazımları; sabitlenen bölümü onlar da bitirir.
	tcNextLooseRe = regexp.MustCompile(`(?i)^[ \t]*(?:[*_#>-]+[ \t]*)*(?:(?:önerilen[ \t]+)?(?:sonraki[ \t]+)?ad[ıi]m(?:lar)?|öneri(?:ler)?|aksiyon(?:lar)?|yapılacaklar)[ \t]*(?:\*\*|__)?[ \t]*(?::|$)`)
	// Tek başına duran başlık: "Kontrol listesi:" ya da "**Yapılacaklar**".
	tcLoneHeadRe = regexp.MustCompile(`^\s*(?:#{1,6}\s*\S.*|(?:\*\*|__)[^*_]+(?:\*\*|__)\s*:?|[^-*•\s][^:]*:)\s*$`)
	// LOGLAR sabitlenirken atılmayan, loglarla ilgisiz satır başları.
	tcKeepHeadRe = regexp.MustCompile(`(?i)^[ \t]*(?:[*_#>-]+[ \t]*)*(?:etki(?:si|lenen\p{L}*)?|kapsam|yaygınlık|çağrı sayımı|kök neden|risk)[ \t]*(?:\*\*|__)?[ \t]*:`)
	// Ardına cümle eklenince bozulan satır: kod çiti, tablo satırı.
	tcBlockTailRe = regexp.MustCompile("(?:^|\n)[ \\t]*(?:```[^\n]*|\\|[^\n]*)$")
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

// tcSaysOK — SAF: metin başarıyı olumlu söylüyor mu ("başarılı olmadı" değil).
func tcSaysOK(s string) bool {
	for _, m := range tcSaysOKRe.FindAllString(s, -1) {
		if !tcNegatedRe.MatchString(m) {
			return true
		}
	}
	return false
}

// tcLooseLabel — SAF: satır bir türle başlıyor ve ardından en çok üç söz
// geliyor ("Bağımlılık hatası - arıza"); daha uzunu cümledir.
func tcLooseLabel(line string) bool {
	s := strings.ToLower(tnPlain(line))
	for _, lab := range TraceNarrativeLabels {
		rest, ok := strings.CutPrefix(s, strings.ToLower(lab))
		if !ok {
			continue
		}
		if r, _ := utf8.DecodeRuneInString(rest); rest == "" || !unicode.IsLetter(r) {
			return len(strings.FieldsFunc(rest, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })) <= 3
		}
	}
	return false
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
	if g.Label != "" && ParseTraceChain(out).Label != g.Label { // uzun giriş sözü akmış
		out = g.Label + "\n" + out
		karar = tnKararRe.FindStringIndex(out)
	}
	if g.NoLogs != "" && !tcLogsRe.MatchString(out) {
		at := tcKararEnd(out, karar[1])
		out = strings.TrimRight(out[:at], "\n") + "\nLOGLAR: " + g.NoLogs + "\n" + out[at:]
	}
	out = g.fixKind(out)
	if g.Lead != "" && !tcSaysOK(ParseTraceChain(out).Karar) {
		out = out[:karar[1]] + g.Lead + " " + strings.TrimLeft(out[karar[1]:], " \t")
	}
	if g.Check != "" && !tcAsksCheck(ParseTraceChain(out).Karar, g.Check) {
		at := tcKararEnd(out, karar[1])
		body := strings.TrimRight(out[:at], " \t\n")
		tail, sep := out[len(body):], " "
		if tcFenceOpen(body) {
			body += "\n```"
		}
		if tcBlockTailRe.MatchString(body) {
			sep = "\n\n"
		}
		out = body + sep + g.Check + tail
	}
	return out
}

// tcFenceOpen — SAF: metin kapanmamış kod bloğuyla mı bitiyor.
func tcFenceOpen(s string) bool {
	open := false
	for _, ln := range strings.Split(s, "\n") {
		if isFenceLine(ln) {
			open = !open
		}
	}
	return open
}

// tcKararEnd — SAF: KARAR'dan sonraki ilk bölüm başlığının yeri ("Öneriler:"
// gibi tanınmayan yazımlar dahil); kapanan kod bloğunun içi başlık sayılmaz.
func tcKararEnd(s string, from int) int {
	at, fence, closed := from, false, !tcFenceOpen(s[from:])
	for i, ln := range strings.SplitAfter(s[from:], "\n") {
		line := strings.TrimRight(ln, "\r\n")
		switch {
		case isFenceLine(line):
			fence = !fence && closed
		case i == 0 || fence: // KARAR satırının kalanı, kod
		case tcLogsRe.MatchString(line), tcRefsRe.MatchString(line), tnCodeRe.MatchString(line), tnFixRe.MatchString(line),
			tnNextRe.MatchString(line), tcNextLooseRe.MatchString(line):
			return at
		}
		at += len(ln)
	}
	return len(s)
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
	// held — türe uymayan ilk satır ve ardındaki boşlar. KARAR gelirse türe
	// çevrilir, gelmezse (biçimsiz cevap) aynen yazılır.
	held      string
	heldLabel bool // held tür satırının bozuk hâli: yerine TÜR yazılır
	final     bool // cevap bitti, ardından satır gelmez
	skip      bool // sabitlenen bölümün içi: sonraki başlığa dek at
	refs      bool // skip, Belirleyici satır bölümünde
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

func (s *traceGuardStream) done() {
	s.final = true
	if s.held != "" && strings.TrimSpace(s.cur) == "" { // ardından satır gelmedi
		s.emit(s.held + s.cur)
		s.held, s.cur = "", ""
		return
	}
	s.flush(true)
}

// decideHeld — bekletilen ilk satırdan sonraki satır; false = daha çok harf gerek.
func (s *traceGuardStream) decideHeld(line string, end, short bool) bool {
	if end && strings.TrimSpace(line) == "" {
		s.held += line + "\n"
		s.drop = true
		return true
	}
	isKarar, isLabel := tnKararRe.MatchString(line), MatchTraceNarrativeLabel(line) != ""
	if short && !isKarar {
		return false
	}
	held := s.held
	s.held = ""
	if isKarar || (isLabel && end) {
		if s.heldLabel {
			held = held[strings.IndexByte(held, '\n')+1:]
		}
		s.emit(s.g.Label + "\n" + held)
		s.drop = !isKarar
		return true
	}
	s.emit(held)
	return s.decideBody(line, end, short)
}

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
	if s.held != "" {
		return s.decideHeld(line, end, short)
	}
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
			head := tcLabelHeadRe.MatchString(line)
			if s.heldLabel = head || tcLooseLabel(line); s.heldLabel && !end {
				s.labelDone = false
				return false
			}
			if at := tcInlineKararRe.FindStringIndex(line); head && at != nil {
				s.cur = s.g.Label + "\n" + line[at[0]:]
				return true
			}
			if end && !s.final && !tcLogsRe.MatchString(line) && !tcRefsRe.MatchString(line) && !isFenceLine(line) {
				s.held, s.drop = line+"\n", true
				return true
			}
		}
	}
	return s.decideBody(line, end, short)
}

// decideBody — tür satırından sonraki satırlar: log yokken LOGLAR sabitlenir.
func (s *traceGuardStream) decideBody(line string, end, short bool) bool {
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
		s.logsDone, s.skip, s.refs, s.drop = true, true, false, true
	case tcRefsRe.MatchString(line):
		s.emit("Belirleyici satır: yok")
		s.skip, s.refs, s.drop = true, true, true
		s.emit("\n")
	case tnKararRe.MatchString(line), tnCodeRe.MatchString(line), tnFixRe.MatchString(line), tnNextRe.MatchString(line):
		s.skip = false
	case s.skip && (end || !short) && tcNextLooseRe.MatchString(line), s.skip && s.refs && end && tcLoneHeadRe.MatchString(line):
		s.skip = false
	case s.skip && (end || !short) && tcKeepHeadRe.MatchString(line):
		s.emit("\n") // sabit cümleden ayrı paragraf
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
	tcPrevalenceRe  = regexp.MustCompile(`(YAYGINLIK|Yaygınlık|yaygınlık) (?:verisi|satırı)(ne|nden|nin|nde|ni|na|ndan|nın|nda|nı)?`)
	// Kanıtı kimin hesapladığı okura bir şey söylemez; yan söz düşer, cümle kalır.
	tcServerSaysRe = regexp.MustCompile(`(^|[^\p{L}])(?:[Ss]unucu(?:nun)? (?:notuna|hesabına|hesaplamasına|hesaplamalarına|verisine|kaydına) göre|[Ss]üre çelişkisi nedeniyle),? (\p{L})`)
	tcSelfTimeRe   = regexp.MustCompile(`(^|[^\p{L}])(?:servis içi )?(öz|Öz) süre`)
	tcPrevSuffix   = map[string]string{"": "", "ne": "na", "nden": "ndan", "nin": "nın", "nde": "nda", "ni": "nı",
		"na": "na", "ndan": "ndan", "nın": "nın", "nda": "nda", "nı": "nı"}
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
		ln = tcDropServerSays(ln)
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

// tcDropServerSays — "Sunucu notuna göre bu kayıt…" → "Bu kayıt…".
func tcDropServerSays(ln string) string {
	return tcServerSaysRe.ReplaceAllStringFunc(ln, func(m string) string {
		p := tcServerSaysRe.FindStringSubmatch(m)
		if said := strings.TrimPrefix(m, p[1]); !strings.HasPrefix(said, "S") {
			return p[1] + p[2]
		}
		if p[2] == "i" {
			return p[1] + "İ"
		}
		return p[1] + strings.ToUpper(p[2])
	})
}

var tcStepMarkRe = regexp.MustCompile(`^\s*(?:[-*•]|\d+[.)])\s+`)

// DropTraceStepsAbout — SAF: Sonraki adım'da hatayla bağı kesin olmayan kaydı
// konu eden maddeyi çıkarır (quotes: kayıtların alıntısı). Tek madde kaldıysa
// dokunmaz: bölüm boş kalmaz.
func DropTraceStepsAbout(answer string, quotes []string) string {
	words := map[string]bool{}
	for _, q := range quotes {
		for _, w := range tcLongWords(q) {
			words[w] = true
		}
	}
	lines, in, steps := strings.Split(answer, "\n"), false, 0
	about := map[int]bool{}
	for i, ln := range lines {
		if !in {
			in = tcNextLooseRe.MatchString(ln)
			continue
		}
		if !tcStepMarkRe.MatchString(ln) {
			continue
		}
		steps++
		n, seen := 0, map[string]bool{}
		for _, w := range tcLongWords(ln) {
			if words[w] && !seen[w] {
				seen[w], n = true, n+1
			}
		}
		about[i] = n >= 2
	}
	var out []string
	for i, ln := range lines {
		if about[i] && steps > 1 {
			steps--
			continue
		}
		out = append(out, ln)
	}
	return strings.Join(out, "\n")
}

func tcLongWords(s string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if utf8.RuneCountInString(w) >= 5 {
			out = append(out, w)
		}
	}
	return out
}

var tcAsksCheckRe = regexp.MustCompile(`(?i)beklen[^.\n]*doğrulan|doğrulan[^.\n]*beklen`)

// tcAsksCheck — SAF: KARAR doğrulama gereğini söylüyor mu (kendi sözüyle de
// olsa); söylüyorsa sunucu cümlesi ikinci kez eklenmez.
func tcAsksCheck(karar, check string) bool {
	return strings.Contains(karar, check) || (strings.Contains(check, "beklenen") && tcAsksCheckRe.MatchString(karar))
}

var (
	tcSentenceRe   = regexp.MustCompile(`[^.!?\n]+(?:[.!?](?:\p{L}|\d)[^.!?\n]*)*[.!?]*`)
	tcSaysSingleRe = regexp.MustCompile(`(?i)yaygın değil|(?:^|[^\p{L}])tekil(?:dir)?(?:[^\p{L}]|$)`)
	tcNotSingleRe  = regexp.MustCompile(`(?i)tekil (?:bir \p{L}+ )?(?:değil|olma)`)
)

// FixTraceSingleClaim — SAF: çağrı sayımı "yaygın" derken cevap "tekil" diyorsa
// o cümlenin yerine sayım yazılır. fact "" ise metin aynen kalır.
func FixTraceSingleClaim(answer, fact string) string {
	if fact == "" {
		return answer
	}
	lines, fence, said := strings.Split(answer, "\n"), false, false
	for i, ln := range lines {
		if isFenceLine(ln) {
			fence = !fence
			continue
		}
		if fence || !tcSaysSingleRe.MatchString(ln) {
			continue
		}
		lines[i] = strings.TrimRight(tcSentenceRe.ReplaceAllStringFunc(ln, func(m string) string {
			if !tcSaysSingleRe.MatchString(m) || tcNotSingleRe.MatchString(m) {
				return m
			}
			if said {
				return ""
			}
			said = true
			return m[:len(m)-len(strings.TrimLeft(m, " "))] + fact
		}), " ")
	}
	return strings.Join(lines, "\n")
}
