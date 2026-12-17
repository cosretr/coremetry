package devops

import (
	"strings"
	"testing"
)

// v0.10.544 — kod alıntısı ±1 satır bağlam + vurgu (operatör isteği).
func TestExpandQuotes(t *testing.T) {
	cc := CodeContext{Repo: "r", Windows: []CodeWindow{{
		Path: "DCManagement/src/com/example/util/HostResponseControlUtil.java", FromLine: 60, ToLine: 66,
		Content: "60| a\n61| b\n62| HostResponseControlUtil.HandleHostResponse(retcode, response);\n63| c\n64| d\n65| e\n66| f",
	}}}
	in := "Kök neden: …\n```java\n// /DCManagement/src/com/example/util/HostResponseControlUtil.java:62\n62| HostResponseControlUtil.HandleHostResponse(retcode, resp);\n```\nSonuç."
	got := ExpandQuotes(in, cc)
	want := "Kök neden: …\n```java\n// /DCManagement/src/com/example/util/HostResponseControlUtil.java:62\n61| b\n>>> 62| HostResponseControlUtil.HandleHostResponse(retcode, response);\n63| c\n```\nSonuç."
	if got != want {
		t.Fatalf("tek satır → ±1 + vurgu, pencere metni:\n%s\nwant\n%s", got, want)
	}
	// Pencere kenarı: 60 alıntısı → 60-61 (59 yok).
	edge := "```java\n// HostResponseControlUtil.java:60\n60| a\n```"
	if got := ExpandQuotes(edge, cc); got != "```java\n// HostResponseControlUtil.java:60\n>>> 60| a\n61| b\n```" {
		t.Fatalf("kenar: %q", got)
	}
	// Gövdedeki >>> işaretleri vurgu kümesidir (aralık 2 satır, biri işaretli).
	marked := "```java\n// HostResponseControlUtil.java:62-63\n62| x\n>>> 63| y\n```"
	if got := ExpandQuotes(marked, cc); got != "```java\n// HostResponseControlUtil.java:62-63\n61| b\n62| HostResponseControlUtil.HandleHostResponse(retcode, response);\n>>> 63| c\n64| d\n```" {
		t.Fatalf("işaretli vurgu: %q", got)
	}
	// Uzun blok, bilinmeyen yol, pencere dışı aralık, kapanmamış çit → aynen.
	for _, keep := range []string{
		"```java\n// HostResponseControlUtil.java:60-64\n60| a\n61| b\n62| c\n63| d\n64| e\n```",
		"```java\n// Other.java:62\n62| z\n```",
		"```java\n// HostResponseControlUtil.java:99\n99| z\n```",
		"```java\n// HostResponseControlUtil.java:62\n62| z",
		"düz metin ```inline``` yok",
	} {
		if got := ExpandQuotes(keep, cc); got != keep {
			t.Errorf("aynen kalmalı:\n%s\ngot\n%s", keep, got)
		}
	}
	if ExpandQuotes(in, CodeContext{}) != in {
		t.Fatal("pencere yokken dokunma")
	}
	if !strings.Contains(ExpandQuotes("```\n// HostResponseControlUtil.java:62 (frame)\n62| q\n```", cc), ">>> 62| HostResponseControlUtil") {
		t.Fatal("parantezli başlık da çözülmeli")
	}
}

func TestFindingQuote(t *testing.T) {
	body := "38| a\n39| b\n40| c\n41| d\n>>> 42| map(x);\n43| e\n44| f\n45| g\n46| h\n47| i"
	cc := CodeContext{Windows: []CodeWindow{{Path: "orders:src/OrderMapper.java", Line: 42, FromLine: 38, ToLine: 47, Content: body}}}
	want := "```java\n// src/OrderMapper.java:38-46\n38| a\n39| b\n40| c\n41| d\n>>> 42| map(x);\n43| e\n44| f\n45| g\n46| h\n```"
	for _, f := range []string{"OrderMapper.java:42 boş geçiyor", "src/OrderMapper.java:42", "OrderMapper.java:999 uydurma satır", "dosya anılmadı"} {
		if got := cc.FindingQuote(f); got != want {
			t.Errorf("%q:\n%s", f, got)
		}
	}
	if got := cc.FindingQuote("OrderMapper.java:44-45 arası"); !strings.Contains(got, ">>> 44| f\n>>> 45| g\n46| h") {
		t.Errorf("aralık:\n%s", got)
	}
	op := CodeContext{Windows: []CodeWindow{{Path: "A.cs", Operation: true, Content: "1| a\n2| b"}}}
	if got := op.FindingQuote("A.cs:2"); got != "```csharp\n// A.cs:1-2\n1| a\n2| b\n```" {
		t.Errorf("operasyon kodunda satır işaretlenmez:\n%s", got)
	}
	if op.FindingQuote("satır yok") != "" {
		t.Error("operasyon kodunda anılmayan satır gösterilmez")
	}
	// Önerilen düzeltme bloğu kaynakla değiştirilmez.
	fix := "**Önerilen düzeltme:** x\n```java\n// OrderMapper.java:42\nmap(y);\n```"
	if got := ExpandQuotes(fix, cc); got != fix {
		t.Errorf("öneri kaynakla ezildi:\n%s", got)
	}
}
