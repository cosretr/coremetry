package stackparse

// repeat.go — v0.10.2678: KENDİNİ TEKRARLAYAN YIĞIN.
//
// Operatör-raporlu: bir StackOverflowError yığını 873 kez aynı satırdı
// (Consumer.lambda$andThen$0) ve modele o satırın onlarca kopyası gidiyordu;
// cevap "sonsuz döngü" dedi. Gerçekte zincir istek başına UZUYORDU (paylaşılan
// builder'a her istekte andThen). İki SAF yardımcı:
//   - FoldRepeats: art arda tekrarlayan çerçeve grubunu tek kopya + sayı yazar
//     (altındaki farklı satırlar da böylece bütçeye sığar);
//   - RepeatNote: tekrarın ne anlama geldiğini, kanıtın izin verdiği kadar söyler.

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const (
	// repeatMaxPeriod — aranan en uzun çerçeve grubu (karşılıklı özyineleme).
	repeatMaxPeriod = 12
	// repeatMinTimes — bundan az tekrar katlanmaz (olağan yığın bayt bayt kalır).
	repeatMinTimes = 4
	// repeatNoteMinFrames — not ancak tekrar yığına hâkimse yazılır.
	repeatNoteMinFrames = 50
)

var (
	repeatMarkRe = regexp.MustCompile(`^\s*\(üstteki (\d+) çerçeve art arda (\d+) kez\)$`)
	// composeFrameRe — java.util.function birleştirme lambdaları. Her çağrısı
	// zincire bir halka ekler; yığındaki derinlik = zincirin uzunluğu.
	composeFrameRe = regexp.MustCompile(`java\.util\.function\.(\w+)\.lambda\$(andThen|compose|and|or)\$\d+\(`)
	// functionFrameRe — çerçevenin kendisi java.util.function'da (modül öneki olabilir).
	functionFrameRe = regexp.MustCompile(`^at (?:[^\s(]*/)?java\.util\.function\.`)
)

type repeatRun struct{ start, period, times int }

func isStackFrameLine(ln string) bool { return strings.HasPrefix(strings.TrimSpace(ln), "at ") }

// repeatAt — i'den başlayan en çok satır kaplayan tekrar (yoksa times 0).
func repeatAt(trimmed []string, frame []bool, i int) repeatRun {
	best := repeatRun{start: i}
	for p := 1; p <= repeatMaxPeriod && i+p < len(trimmed); p++ {
		if !frame[i+p-1] {
			break
		}
		n := i + p
		for n < len(trimmed) && frame[n] && trimmed[n] == trimmed[n-p] {
			n++
		}
		times := (n - i) / p
		if times >= repeatMinTimes && times*p > best.times*best.period {
			best.period, best.times = p, times
		}
	}
	return best
}

func splitTrim(stack string) (lines, trimmed []string, frame []bool) {
	lines = strings.Split(stack, "\n")
	trimmed, frame = make([]string, len(lines)), make([]bool, len(lines))
	for i, ln := range lines {
		trimmed[i], frame[i] = strings.TrimSpace(ln), isStackFrameLine(ln)
	}
	return lines, trimmed, frame
}

// FoldRepeats — SAF: tekrar yoksa girdi AYNEN döner.
func FoldRepeats(stack string) string {
	lines, trimmed, frame := splitTrim(stack)
	out, folded := make([]string, 0, len(lines)), false
	for i := 0; i < len(lines); {
		r := repeatRun{}
		if frame[i] {
			r = repeatAt(trimmed, frame, i)
		}
		if r.times == 0 {
			out = append(out, lines[i])
			i++
			continue
		}
		folded = true
		out = append(out, lines[i:i+r.period]...)
		out = append(out, fmt.Sprintf("\t(üstteki %d çerçeve art arda %d kez)", r.period, r.times))
		i += r.period * r.times
	}
	if !folded {
		return stack
	}
	return strings.Join(out, "\n")
}

// FoldedFrames — satırın temsil ettiği çerçeve sayısı: FoldRepeats işareti
// katlanan kopyalar kadar (period = grubun satır sayısı), öbür satırlar 1
// (period 0).
func FoldedFrames(line string) (n, period int) {
	m := repeatMarkRe.FindStringSubmatch(line)
	if m == nil {
		return 1, 0
	}
	p, _ := strconv.Atoi(m[1])
	t, _ := strconv.Atoi(m[2])
	return p * (t - 1), p
}

// RepeatNote — SAF: yığına hâkim tekrarın kısa açıklaması ("" = yok). Sayı
// "en az": JVM ve log hattı yığını kesebilir. Neden iddia edilmez, "olası"
// denir: yığın zincirin uzadığını kanıtlar, nerede uzadığını değil.
func RepeatNote(stack string) string {
	trimmed, top, ok := dominantRepeat(stack)
	if !ok {
		return ""
	}
	if iface, method := composeOf(trimmed, top); method != "" {
		return fmt.Sprintf("YIĞIN NOTU: %s.%s zinciri en az %d halka; sonsuz döngü değil, uzamış zincir. Olası neden: paylaşılan bir nesneye (ör. ortak builder) her istekte yeniden ekleme; kodda doğrulanmalı.", iface, method, top.times)
	}
	return fmt.Sprintf("YIĞIN NOTU: aynı %d çerçeve en az %d kez; derin özyineleme (bitmeyen çağrı ya da çok derin / döngüsel veri; hangisi olduğu yığından belli değil).", top.period, top.times)
}

// ComposeChain — SAF (v0.10.2683): yığına hâkim tekrar bir java.util.function
// birleştirme zinciri mi ("Consumer", "andThen")? RepeatNote'un zincir dalıyla
// aynı koşul; depoda desen araması bunu tetik sayar.
func ComposeChain(stack string) (iface, method string, ok bool) {
	trimmed, top, dom := dominantRepeat(stack)
	if !dom {
		return "", "", false
	}
	iface, method = composeOf(trimmed, top)
	return iface, method, method != ""
}

// dominantRepeat — yığının en az yarısını ve repeatNoteMinFrames çerçeveyi
// kaplayan tekrar.
func dominantRepeat(stack string) (trimmed []string, top repeatRun, ok bool) {
	_, trimmed, frame := splitTrim(stack)
	total := 0
	for i := 0; i < len(trimmed); {
		if !frame[i] {
			i++
			continue
		}
		r := repeatAt(trimmed, frame, i)
		if r.times == 0 {
			total, i = total+1, i+1
			continue
		}
		if r.times*r.period > top.times*top.period {
			top = r
		}
		total, i = total+r.times*r.period, i+r.times*r.period
	}
	n := top.times * top.period
	return trimmed, top, n >= repeatNoteMinFrames && n*2 >= total
}

// composeOf — tekrar eden grup bir birleştirme zinciriyse arayüz + metot.
func composeOf(trimmed []string, top repeatRun) (iface, method string) {
	// Zincir notu YALNIZ grubun tamamı java.util.function ise: araya uygulama
	// metodu giriyorsa bu andThen'den geçen gerçek özyineleme olabilir.
	var m []string
	for _, ln := range trimmed[top.start : top.start+top.period] {
		if !functionFrameRe.MatchString(ln) {
			return "", ""
		}
		if c := composeFrameRe.FindStringSubmatch(ln); c != nil && m == nil {
			m = c
		}
	}
	if m == nil {
		return "", ""
	}
	return m[1], m[2]
}
