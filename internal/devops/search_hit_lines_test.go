package devops

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

// Bulgu 77: şirket içi Azure DevOps çoğu zaman yalnız charOffset döner; isabetin
// satır numarası ve metni dosyanın kendisinden çıkarılır.
func TestMatchHitLines(t *testing.T) {
	body := "package x;\nimport com.example.LedgerService;\n\nclass A {\n    ledger.post(id, 5); // LedgerService\n    repost(id);\n    journal.append(\"ACM-29\", id);\n}\n"
	cases := []struct {
		name, query string
		want        []int
	}{
		{"düz metin", "ledger.post(", []int{5}},
		{"harf duyarsız", "LEDGER.POST", []int{5}},
		{"tırnaklı metin", `"ledger.post("`, []int{5}},
		{"ref tam sözcük (repost değil)", "ref:post", []int{5}},
		{"import satırı yalnız başka satır yoksa", "class:LedgerService", []int{5}},
		{"bütün sözcükler aynı satırda", "ACM-29 append", []int{7}},
		{"uzantı süzgeci metin değildir", "post ext:java", []int{5, 6}},
		{"yok", "disburse", nil},
		{"boş", "ext:java", nil},
	}
	for _, c := range cases {
		var got []int
		for _, l := range matchHitLines(body, c.query, 3) {
			got = append(got, l.Line)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, beklenen %v", c.name, got, c.want)
		}
	}
	if l := matchHitLines(strings.Repeat("post()\n", 9), "post", 3); len(l) != 3 || l[2] != (CodeHitLine{Line: 3, Text: "post()"}) {
		t.Errorf("tavan ve satır metni: %+v", l)
	}
	if l := matchHitLines("import a.B;\n", "B", 3); len(l) != 1 {
		t.Errorf("yalnız import varsa import satırı verilir: %+v", l)
	}
}

func TestFillHitLinesReadsBounded(t *testing.T) {
	f, svc := sourceFixture(t)
	f.files["/src/A.java"] = "class A {\n  ledger.post(x);\n}\n"
	f.files["/src/B.java"] = "class B {\n\n  ledger.post(y);\n}\n"
	f.files["/conf/app.yml"] = "ledger.post(z)\n"
	mk := func(paths ...string) []HitLineTarget {
		out := make([]HitLineTarget, 0, len(paths))
		for _, p := range paths {
			out = append(out, HitLineTarget{Repo: "core-service", Hit: &ServiceCodeHit{Path: p, Branch: "release"}})
		}
		return out
	}
	ts := mk("conf/app.yml", "src/A.java", "src/B.java")
	ts = append(ts, HitLineTarget{Repo: "core-service", Hit: &ServiceCodeHit{Path: "src/C.java", Line: 9, Snippet: "sunucu verdi"}})
	n := 0
	unread := svc.FillHitLines(context.Background(), ProjectHint{}, ts, "ledger.post(", 2, func() bool { n++; return true })
	if n != 2 || unread != 0 {
		t.Fatalf("izin %d kez istendi, okunamayan %d", n, unread)
	}
	if h := ts[1].Hit; h.Line != 2 || h.Snippet != "ledger.post(x);" {
		t.Errorf("A: %+v", h)
	}
	if h := ts[2].Hit; h.Line != 3 || h.Lines != nil {
		t.Errorf("B: %+v", h)
	}
	if h := ts[0].Hit; h.Line != 0 || f.countReqs("app.yml") != 0 {
		t.Errorf("yapılandırma dosyası okunmamalı: %+v", h)
	}
	if h := ts[3].Hit; h.Line != 9 || h.Snippet != "sunucu verdi" {
		t.Errorf("sunucunun satırı değişmez: %+v", h)
	}
	// Tavan, hız sınırı ve okuma hatası aramayı düşürmez; kaç dosyanın okunmadığı döner.
	if u := svc.FillHitLines(context.Background(), ProjectHint{}, mk("src/A.java", "src/B.java"), "ledger.post(", 1, nil); u != 1 {
		t.Errorf("tavan: okunmayan %d", u)
	}
	if u := svc.FillHitLines(context.Background(), ProjectHint{}, mk("src/A.java"), "ledger.post(", 2, func() bool { return false }); u != 1 {
		t.Errorf("hız sınırı: okunmayan %d", u)
	}
	if u := svc.FillHitLines(context.Background(), ProjectHint{}, mk("src/Yok.java"), "ledger.post(", 2, nil); u != 1 {
		t.Errorf("okunamayan: %d", u)
	}
}
