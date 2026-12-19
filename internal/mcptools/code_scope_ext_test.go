package mcptools

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/cilcenk/coremetry/internal/devops"
)

// 2026-12-19 (spec cosre-code-scope): referans depo okuması ve açılan
// referans depolar tarayıcıya giden referansta görünür; alan yoksa zarf eski.
func TestSourceCodeReferenceShowsScopeBasis(t *testing.T) {
	req := SourceCodeRequest{Service: "bank-common", File: "AccountGuard.java", Line: 40}
	sr := SourceCodeRead{SourceRead: devops.SourceRead{Outcome: devops.SourceOK, Repo: "bank-common", Path: "src/main/java/com/bank/common/AccountGuard.java",
		Content: "40| return null;", Line: 40, FromLine: 40, ToLine: 40, TotalLines: 60}, ScopeBasis: "referans depo: bank-common ← ledger-service (com.bank:bank-common)"}
	b, _ := json.Marshal(sourceCodeResultFor(req, sr, nil))
	ref := SourceCodeReference(string(b))
	if !strings.Contains(ref, "referans depo: bank-common ← ledger-service") || strings.Contains(ref, "return null") {
		t.Fatalf("reference: %s", ref)
	}
	repo, path, from, to, runes, ok := SourceCodeReadStats(string(b))
	if !ok || repo != "bank-common" || !strings.HasSuffix(path, "AccountGuard.java") || from != 40 || to != 40 || runes == 0 {
		t.Fatalf("stats: %s %s %d %d %d %v", repo, path, from, to, runes, ok)
	}
	sr.ScopeBasis = ""
	b, _ = json.Marshal(sourceCodeResultFor(req, sr, nil))
	if strings.Contains(string(b), "scope_basis") {
		t.Fatal("empty scope basis must not appear in the envelope")
	}
}

func TestRepoOverviewReferenceListsReferencedRepos(t *testing.T) {
	rd := RepoOverviewRead{RepoOverview: devops.RepoOverview{Outcome: devops.SourceOK, Repo: "ledger-service", Branch: "main", SourceFiles: 9}}
	b, _ := json.Marshal(repoOverviewResultFor("ledger-service", rd))
	if strings.Contains(string(b), "referenced_repos") {
		t.Fatal("no refs → no field")
	}
	rd.Referenced = []devops.ReferencedRepo{{Repo: "bank-common", Project: "demo", Coord: "com.bank:bank-common"}}
	b, _ = json.Marshal(repoOverviewResultFor("ledger-service", rd))
	if !strings.Contains(string(b), `"referenced_repos":[{"repo":"bank-common"`) {
		t.Fatalf("envelope: %s", b)
	}
	if ref := RepoOverviewReference(string(b)); !strings.Contains(ref, "referans depolar: bank-common (com.bank:bank-common)") {
		t.Fatalf("reference: %s", ref)
	}
}

func TestCapSourceCodeRunes(t *testing.T) {
	var lines []string
	for i := 1; i <= 40; i++ {
		lines = append(lines, fmt.Sprintf("%d| line number %d of the file", i, i))
	}
	sr := SourceCodeRead{SourceRead: devops.SourceRead{Outcome: devops.SourceOK, Repo: "r", Path: "A.java",
		Content: strings.Join(lines, "\n"), Line: 20, FromLine: 1, ToLine: 40, TotalLines: 40}}
	res := sourceCodeResultFor(SourceCodeRequest{Service: "s", File: "A.java", Line: 20}, sr, nil)
	capSourceCodeRunes(&res, sr, 300)
	if n := utf8.RuneCountInString(res.Code); n == 0 || n > 300 || res.FromLine > 20 || res.ToLine < 20 {
		t.Fatalf("capped: %d runes, %d-%d", n, res.FromLine, res.ToLine)
	}
	capSourceCodeRunes(&res, sr, 0)
	if res.Code != "" {
		t.Fatal("zero cap must drop code")
	}
}
