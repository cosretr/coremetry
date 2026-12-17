package copilot

import (
	"strings"
	"testing"
)

const codeAnswerQuote = "```java\n// src/OrderMapper.java:40-44\n41| a\n>>> 42| map(L2)\n43| b\n```"

const codeAnswerModel = "Business hata\nKARAR: Bir.\n\nİki.\nLOGLAR: x.\nBelirleyici satır: L2\n" +
	"Kod bulgusu: OrderMapper.java:42 tutarı boş geçiyor.\n" +
	"Önerilen düzeltme: Boş tutar göndermeden reddedilir.\n```java\nif (amount == null) {\n  // Sonraki adım: L2\n  throw new BadRequest(\"amount\");\n}\n```\n" +
	"Sonraki adım:\n- L2 kaydını üreten isteğe bakın.\n"

func TestWithFindingQuote(t *testing.T) {
	var asked string
	q := func(f string) string { asked = f; return codeAnswerQuote }
	got := WithFindingQuote(codeAnswerModel, q)
	if asked != "OrderMapper.java:42 tutarı boş geçiyor." {
		t.Fatalf("bulgu düzyazısı: %q", asked)
	}
	if !strings.Contains(got, "geçiyor.\n"+codeAnswerQuote+"\nÖnerilen düzeltme:") || strings.Count(got, "```") != 4 {
		t.Fatalf("alıntı bulgunun altında, öneri bloğu korunur:\n%s", got)
	}
	if strings.Contains(got, "\x00") {
		t.Fatal("jeton metinde kaldı")
	}
	for name, p := range map[string]struct{ code, block, fix, fixBlock string }{
		"zincir": func() struct{ code, block, fix, fixBlock string } {
			c := ParseTraceChain(got)
			if len(c.Next) != 1 || c.Karar != "Bir.\n\nİki." {
				t.Errorf("zincir: kalan bölümler %+v", c)
			}
			return struct{ code, block, fix, fixBlock string }{c.Code, c.CodeBlock, c.Fix, c.FixBlock}
		}(),
		"anlatım": func() struct{ code, block, fix, fixBlock string } {
			c := ParseTraceNarrative(got)
			return struct{ code, block, fix, fixBlock string }{c.Code, c.CodeBlock, c.Fix, c.FixBlock}
		}(),
	} {
		if p.code != "OrderMapper.java:42 tutarı boş geçiyor." || p.block != codeAnswerQuote ||
			p.fix != "Boş tutar göndermeden reddedilir." || !strings.Contains(p.fixBlock, "throw new BadRequest") {
			t.Errorf("%s: %+v", name, p)
		}
	}
	// Kodun içindeki "L2" satır kimliği sayılmaz; düzyazıdaki çözülür.
	tidy := TidyTraceChainLogIDs(got, map[string]string{"L2": "10:00 orders"})
	if !strings.Contains(tidy, "map(L2)") || !strings.Contains(tidy, "// Sonraki adım: L2") || !strings.Contains(tidy, "- 10:00 orders kaydını") {
		t.Fatalf("kimlik temizliği:\n%s", tidy)
	}
}

func TestWithFindingQuoteLeavesAnswer(t *testing.T) {
	never := func(string) string { t.Fatal("alıntı istenmemeli"); return "" }
	for _, a := range []string{
		"Business hata\nKARAR: x.\nSonraki adım: y.",
		"KARAR: x.\nKod bulgusu: kaynak çözülemedi: A.java\nSonraki adım: y.",
	} {
		if got := WithFindingQuote(a, never); got != a {
			t.Errorf("değişti: %q", got)
		}
	}
	if got := WithFindingQuote(codeAnswerModel, func(string) string { return "" }); got != codeAnswerModel {
		t.Error("alıntı kurulamazsa cevap aynen kalır")
	}
	// Modelin bulgu altına yazdığı blok kaynağın kendisiyle değişir.
	got := WithFindingQuote("KARAR: x.\nKod bulgusu: A.java:1 y\n```\nuydurma\n```\nSonraki adım: z", func(string) string { return codeAnswerQuote })
	if strings.Contains(got, "uydurma") || !strings.Contains(got, codeAnswerQuote+"\nSonraki adım: z") {
		t.Errorf("model bloğu kaldı:\n%s", got)
	}
}

func TestCodePromptsAskForFix(t *testing.T) {
	for name, p := range map[string]string{
		"trace": SystemPromptTraceWithCode(), "exception": SystemPromptExceptionWithCode(), "operasyon": SystemPromptTraceWithOperationCode(),
		"anlatım": SystemPromptTraceNarrativeWithCode(), "zincir": SystemPromptTraceChainWithCode(), "kod turu": CodeReviewAddendum(),
	} {
		if strings.Count(p, codeFixRules) != 1 || !strings.Contains(p, "Önerilen düzeltme") {
			t.Errorf("%s: düzeltme kuralı bir kez olmalı", name)
		}
	}
	if p := SystemPromptTraceChainWithCode(); !strings.Contains(p, traceChainCodeOrder) || strings.Contains(p, traceNarrativeCodeOrder) {
		t.Error("zincir kod dalı kendi çıktı sırasını taşımalı")
	}
}
