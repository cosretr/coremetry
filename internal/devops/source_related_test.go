package devops

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

const relLoan = `package com.example.loan;

public class LoanService {
    private final CreditClient bureau;
    private final List<PriceRule> rules;
    private final LedgerClient ledger;

    public LoanResult apply(LoanApplication app) {
        // KycClient kyc.verify(app) kaldırıldı
        CreditReport report = bureau.pull(app.customerId());
        ledger.disburse(app.id(), "x.close(");
        Money.of(3);
        return new LoanResult(app.id());
    }
}
`

// Bulgu 79: okunan pencerenin çağırdığı proje içi tipler.
func TestRelatedTypeRefs(t *testing.T) {
	cases := []struct {
		name, ext, body  string
		from, to, center int
		want             []relatedRef
	}{
		{"alan üzerinden çağrı, sonra statik, sonra new", "java", relLoan, 1, 15, 0, []relatedRef{
			{Type: "CreditClient", Methods: []string{"pull"}}, {Type: "LoanApplication", Methods: []string{"customerId", "id"}},
			{Type: "LedgerClient", Methods: []string{"disburse"}}, {Type: "Money", Methods: []string{"of"}}, {Type: "LoanResult"}}},
		{"merkeze yakın önce", "java", relLoan, 1, 15, 12, []relatedRef{
			{Type: "Money", Methods: []string{"of"}}, {Type: "LedgerClient", Methods: []string{"disburse"}},
			{Type: "LoanApplication", Methods: []string{"id", "customerId"}}, {Type: "LoanResult"}, {Type: "CreditClient", Methods: []string{"pull"}}}},
		{"pencere dışındaki çağrı sayılmaz", "java", relLoan, 11, 11, 0, []relatedRef{
			{Type: "LedgerClient", Methods: []string{"disburse"}}, {Type: "LoanApplication", Methods: []string{"id"}}}},
		{"kotlin ad: Tip", "kt", "class A(private val bureau: CreditClient) {\n  fun go() = bureau.pull()\n}\n", 1, 3, 0,
			[]relatedRef{{Type: "CreditClient", Methods: []string{"pull"}}}},
		{"tipsiz dil", "py", "bureau.pull()\n", 1, 1, 0, nil},
	}
	for _, c := range cases {
		if got := relatedTypeRefs(c.body, c.ext, c.from, c.to, c.center); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestRelatedPathFor(t *testing.T) {
	paths := []string{"/a/src/LoanService.java", "/a/src/CreditClient.java", "/a/src/Port.java", "/a/src/PortImpl.java",
		"/a/src/Dup.java", "/b/src/Dup.java", "/b/src/Two.java", "/c/src/Two.java", "/a/src/SecretStore.java", "/a/src/CreditClient.kt"}
	for typ, want := range map[string]string{
		"CreditClient": "/a/src/CreditClient.java", "Port": "/a/src/PortImpl.java", "Dup": "/a/src/Dup.java",
		"Two": "", "SecretStore": "", "LoanService": "", "String": "",
	} {
		if got := relatedPathFor(paths, "/a/src/LoanService.java", typ); got != want {
			t.Errorf("%s → %q, beklenen %q", typ, got, want)
		}
	}
}

func TestRelatedWindow(t *testing.T) {
	small := "class CreditClient {\n  static final int TIMEOUT_MS = 8000;\n  R pull() { return null; }\n}\n"
	if w := relatedWindow(small, []string{"pull"}, 900); w.FromLine != 1 || w.ToLine != 4 || !strings.Contains(w.Content, "2|   static final int TIMEOUT_MS = 8000;") {
		t.Errorf("küçük dosya bütünüyle: %+v", w)
	}
	big := "class Big {\n  private static final int TIMEOUT_MS = 8000;\n" + strings.Repeat("  // dolgu\n", 80) +
		"  void other() { pull(1); }\n  public R pull(String id) {\n    return http.get(id, TIMEOUT_MS);\n  }\n" + strings.Repeat("  // dolgu\n", 80) + "}\n"
	w := relatedWindow(big, []string{"pull"}, 900)
	if w.FromLine > 84 || w.ToLine < 86 || !strings.Contains(w.Content, "84|   public R pull(String id) {") ||
		!strings.Contains(w.Content, "2|   private static final int TIMEOUT_MS = 8000;") {
		t.Errorf("metot penceresi + sabitler: %+v", w)
	}
	if len([]rune(w.Content)) > 900 {
		t.Errorf("tavan aşıldı: %d", len([]rune(w.Content)))
	}
}

func TestReadSourceRelatedBounded(t *testing.T) {
	f, svc := sourceFixture(t)
	f.tree = append(f.tree, "/src/loan/LoanService.java", "/src/loan/CreditClient.java", "/src/loan/LedgerClient.java")
	f.files["/src/loan/LoanService.java"] = relLoan
	f.files["/src/loan/CreditClient.java"] = "class CreditClient {\n  static final int TIMEOUT_MS = 8000;\n  CreditReport pull(String id) { return null; }\n}\n"
	read := func(n int, allow func() bool) SourceRead {
		return svc.ReadSource(context.Background(), SourceRequest{Repo: "core-service", File: "LoanService.java", Related: n, AllowRelated: allow})
	}
	if r := read(0, nil); r.Outcome != SourceOK || len(r.Related) != 0 || f.countReqs("CreditClient") != 0 {
		t.Fatalf("istenmedikçe ek okuma yok: %+v", r)
	}
	r := read(3, nil)
	if r.Outcome != SourceOK || len(r.Related) != 1 || r.Related[0].Path != "src/loan/CreditClient.java" || !strings.Contains(r.Related[0].Content, "TIMEOUT_MS = 8000") {
		t.Fatalf("bağlı sınıf: %+v", r.Related)
	}
	if !strings.Contains(r.RelatedNote, "LedgerClient.java") || strings.Contains(r.Reason, "LedgerClient") {
		t.Errorf("ağaçta olup okunamayan sınıf söylenmeli: %q", r.RelatedNote)
	}
	if r := read(3, func() bool { return false }); r.Outcome != SourceOK || len(r.Related) != 0 || !strings.Contains(r.RelatedNote, "CreditClient.java") {
		t.Errorf("hız sınırında asıl okuma kalır, atlanan söylenir: %+v", r)
	}
}
