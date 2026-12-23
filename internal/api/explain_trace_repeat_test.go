package api

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// v0.10.2678 — operatör-raporlu: 873 çerçevesi aynı olan StackOverflowError'da
// modele aynı satırın kopyaları gidiyordu; altındaki uygulama çerçevesi ve
// birikme bilgisi kayboluyordu.
func TestRepeatedStackReachesPromptFolded(t *testing.T) {
	const frame = "\tat java.base/java.util.function.Consumer.lambda$andThen$0(Consumer.java:65)"
	stack := "java.lang.StackOverflowError: null\n" + strings.Repeat(frame+"\n", 873) + "\tat com.acme.auth.SessionClient.open(SessionClient.java:42)"
	logCut := traceLogStackCut(stack, 900)
	if len(logCut) > 900 {
		t.Errorf("log yığını %d B > 900", len(logCut))
	}
	event := strings.Join(exceptionStackHead(stack, "java.lang.StackOverflowError", traceStackRestLines, traceStackRestRunes), "\n")
	for name, got := range map[string]string{"log": logCut, "event": event} {
		if n := strings.Count(got, "lambda$andThen$0"); n != 1 {
			t.Errorf("%s: çerçeve %d kez:\n%s", name, n, got)
		}
		for _, want := range []string{"art arda 873 kez", "YIĞIN NOTU: Consumer.andThen", "SessionClient.java:42"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: %q yok:\n%s", name, want, got)
			}
		}
	}
	// Bütçe katlanan grubu keserse atlanan sayı gerçek çerçeve sayısıdır:
	// yazılan "at" satırı + "+N frame" = 60 + 40.
	many := "E: x\n"
	for i := 0; i < 60; i++ {
		many += fmt.Sprintf("\tat com.acme.gen.Step%02d.run(Step.java:1)\n", i)
	}
	got := traceLogStackCut(many+strings.Repeat(frame+"\n", 40), 600)
	m := regexp.MustCompile(`\+(\d+) frame`).FindStringSubmatch(got)
	if m == nil {
		t.Fatalf("kesim işareti yok:\n%s", got)
	}
	if rest, _ := strconv.Atoi(m[1]); strings.Count(got, "\tat ")+rest != 100 {
		t.Errorf("yazılan %d + atlanan %d ≠ 100:\n%s", strings.Count(got, "\tat "), rest, got)
	}
}

// Grubun uygulama çerçevesi yazıldıysa tekrar sayısı da yazılır; yalnız
// tamamı atlanan grup "çerçeve satırı atlandı" sayısına katılır.
func TestEventStackKeepsRepeatCountOfShownGroup(t *testing.T) {
	const spring = "\tat org.springframework.web.X.run(X.java:1)\n"
	head := "E: x\n" + "\tat org.springframework.a.A.a(A.java:1)\n\tat org.springframework.b.B.b(B.java:1)\n\tat org.springframework.c.C.c(C.java:1)\n"
	got := strings.Join(exceptionStackHead(head+strings.Repeat("\tat com.acme.S.walk(S.java:9)\n"+spring, 20), "E", traceStackMaxLines, traceStackMaxRunes), "\n")
	if !strings.Contains(got, "S.walk") || !strings.Contains(got, "üstteki 2 çerçeve art arda 20 kez") {
		t.Errorf("tekrar bilgisi kayboldu:\n%s", got)
	}
	got = strings.Join(exceptionStackHead(head+strings.Repeat(spring, 20), "E", traceStackMaxLines, traceStackMaxRunes), "\n")
	if strings.Contains(got, "üstteki") || !strings.Contains(got, "… 20 çerçeve satırı atlandı") {
		t.Errorf("atlanan grup:\n%s", got)
	}
}
