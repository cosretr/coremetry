package stackparse

import (
	"strings"
	"testing"
)

// v0.10.2678 — operatör-raporlu: 873 çerçevesi aynı olan StackOverflowError'da
// CoSRE birikmeyi "sonsuz döngü" diye anlattı (repeat.go).

const andThenFrame = "\tat java.base/java.util.function.Consumer.lambda$andThen$0(Consumer.java:65)"

func rep(s string, n int) string { return strings.TrimSuffix(strings.Repeat(s+"\n", n), "\n") }

func TestFoldRepeats(t *testing.T) {
	a, b := "\tat com.acme.A.x(A.java:1)", "\tat com.acme.B.y(B.java:2)"
	tail := "\tat com.acme.Client.call(Client.java:42)"
	cases := []struct{ name, in, want string }{
		{"tekrar yok", "E: x\n" + a + "\n" + b, "E: x\n" + a + "\n" + b},
		{"üç kez katlanmaz", "E: x\n" + rep(a, 3), "E: x\n" + rep(a, 3)},
		{"tek satır, altı korunur", "E: x\n" + rep(andThenFrame, 873) + "\n" + tail,
			"E: x\n" + andThenFrame + "\n\t(üstteki 1 çerçeve art arda 873 kez)\n" + tail},
		{"karşılıklı özyineleme", "E: x\n" + rep(a+"\n"+b, 100), "E: x\n" + a + "\n" + b + "\n\t(üstteki 2 çerçeve art arda 100 kez)"},
		{"çerçeve olmayan tekrar aynen", rep("satır", 20), rep("satır", 20)},
		{"iki bölüm ayrı", "E\n" + rep(a, 5) + "\nCaused by: F\n" + rep(a, 6),
			"E\n" + a + "\n\t(üstteki 1 çerçeve art arda 5 kez)\nCaused by: F\n" + a + "\n\t(üstteki 1 çerçeve art arda 6 kez)"},
	}
	for _, c := range cases {
		if got := FoldRepeats(c.in); got != c.want {
			t.Errorf("%s:\n%s\nbeklenen:\n%s", c.name, got, c.want)
		}
	}
	if n, p := FoldedFrames("\t(üstteki 2 çerçeve art arda 100 kez)"); p != 2 || n != 198 {
		t.Errorf("işaret %d %d", n, p)
	}
	if n, p := FoldedFrames(a); p != 0 || n != 1 {
		t.Errorf("çerçeve %d %d", n, p)
	}
}

func TestRepeatNote(t *testing.T) {
	a, b := "\tat com.acme.A.x(A.java:1)", "\tat com.acme.B.y(B.java:2)"
	n := RepeatNote("java.lang.StackOverflowError: null\n" + rep(andThenFrame, 873))
	for _, want := range []string{"Consumer.andThen", "en az 873 halka", "sonsuz döngü değil", "Olası neden", "kodda doğrulanmalı"} {
		if !strings.Contains(n, want) {
			t.Errorf("not %q taşımalı: %s", want, n)
		}
	}
	if n = RepeatNote("E\n" + rep(a+"\n"+b, 100)); !strings.Contains(n, "özyineleme") || strings.Contains(n, "zincir") {
		t.Errorf("olağan özyineleme: %s", n)
	}
	// Uygulama metodu da her turda dönüyor: gerçek özyineleme olabilir,
	// "sonsuz döngü değil" denmez.
	if n = RepeatNote("E\n" + rep(a+"\n"+andThenFrame, 400)); !strings.Contains(n, "özyineleme") || strings.Contains(n, "sonsuz döngü değil") {
		t.Errorf("karma grup: %s", n)
	}
	// JDK 8: gizli lambda sınıfı da java.util.function'da.
	jdk8 := "\tat java.util.function.Consumer.lambda$andThen$0(Consumer.java:65)\n\tat java.util.function.Consumer$$Lambda$12/123.accept(Unknown Source)"
	if n = RepeatNote("E\n" + rep(jdk8, 400)); !strings.Contains(n, "en az 400 halka") {
		t.Errorf("JDK 8 zinciri: %s", n)
	}
	for name, in := range map[string]string{
		"boş": "", "tekrarsız": "E\n" + a + "\n" + b, "az tekrar": "E\n" + rep(andThenFrame, 10),
	} {
		if n = RepeatNote(in); n != "" {
			t.Errorf("%s: not beklenmez: %s", name, n)
		}
	}
}
