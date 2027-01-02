package mcptools

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/cilcenk/coremetry/internal/devops"
)

func relatedRead(n, width int) SourceCodeRead {
	sr := scOK(scWindow(1, 20, 10, 40), 1, 20, 10)
	for i := 0; i < n; i++ {
		sr.Related = append(sr.Related, devops.RelatedSource{Path: "src/loan/Client" + string(rune('A'+i)) + ".java", FromLine: 1, ToLine: 2,
			Content: "1| class Client {\n2|   int TIMEOUT_MS = 8000; " + strings.Repeat("x", width)})
	}
	return sr
}

// Bulgu 79: bağlı sınıflar zarfa kalan yere eklenir; asıl pencere daralmaz,
// sığmayan adıyla söylenir.
func TestReadSourceCodeRelatedFitsEnvelope(t *testing.T) {
	cases := []struct {
		name     string
		n, width int
		runeCap  int
		want     int
	}{
		{"hepsi sığar", 3, 10, -1, 3},
		{"sığmayan düşer", 3, 900, -1, 2},
		{"derin bütçenin kalanı aşılmaz", 3, 10, 1, 0},
	}
	for _, c := range cases {
		sr := relatedRead(c.n, c.width)
		r := &scReader{out: sr}
		ctx := t.Context()
		if c.runeCap >= 0 {
			ctx = WithSourceCodeRuneCap(ctx, utf8.RuneCountInString(sr.Content)+c.runeCap)
		}
		v, err := scTool(t, Deps{SourceCode: r.read}).Handler(ctx, json.RawMessage(`{"service":"orders-api","file":"A.java","line":10}`))
		if err != nil {
			t.Fatal(err)
		}
		res := v.(sourceCodeResult)
		b, _ := json.Marshal(res)
		if len(res.Related) != c.want || res.FromLine != 1 || res.ToLine != 20 || utf8.RuneCount(b) > SourceResultMaxRunes {
			t.Errorf("%s: related=%d pencere %d-%d, %d rune", c.name, len(res.Related), res.FromLine, res.ToLine, utf8.RuneCount(b))
		}
		if c.want < c.n && !strings.Contains(res.RelatedNote, "ClientC.java") {
			t.Errorf("%s: düşen sınıf söylenmeli: %q", c.name, res.RelatedNote)
		}
	}
}

// Kod tarayıcıya ve kayda gitmez; alıntı denetimi bağlı sınıfı da okunmuş sayar.
func TestReadSourceCodeRelatedViews(t *testing.T) {
	r := &scReader{out: relatedRead(1, 10)}
	v, err := scTool(t, Deps{SourceCode: r.read}).Handler(t.Context(), json.RawMessage(`{"service":"orders-api","file":"A.java","line":10}`))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(v)
	content := string(b)
	ref := SourceCodeReference(content)
	if strings.Contains(ref+SourceCodeLogSummary(content)+SourceCodeRefLine(content), "TIMEOUT_MS") {
		t.Fatalf("kod görünüme sızdı: %s", ref)
	}
	if !strings.Contains(ref, "src/loan/ClientA.java:1-2") {
		t.Errorf("okunan bağlı sınıf adıyla görünmeli: %s", ref)
	}
	if code, _, _ := SourceCodeVerifyEvidence(content); !strings.Contains(code, "int TIMEOUT_MS = 8000;") || strings.Contains(code, "2| ") {
		t.Errorf("alıntı kanıtı: %s", code)
	}
	if l := SourceCodeRelatedLines(content); len(l) != 2 || l[1] != 2 {
		t.Errorf("satır numaraları: %v", l)
	}
	if _, _, _, _, runes, _ := SourceCodeReadStats(content); runes <= utf8.RuneCountInString(r.out.Content) {
		t.Errorf("derin bütçe bağlı sınıfı da saymalı: %d", runes)
	}
}
