package chstore

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestProblemFilterOngoing(t *testing.T) {
	f := ProblemFilter{Status: "open", Service: "orders-api", Limit: 5}.Ongoing()
	if f.Status != "" || !slices.Equal(f.NotStatuses, []string{"resolved"}) || f.Service != "orders-api" || f.Limit != 5 {
		t.Errorf("yalnız durum süzgeci değişmeli: %+v", f)
	}
}

// CoSRE ve MCP okumaları üstlenilmiş Problem'i düşürmez: süzgeçte
// `Status: "open"` yazılmaz, Ongoing() kullanılır.
func TestCosreProblemReadsKeepAcknowledged(t *testing.T) {
	bad := regexp.MustCompile(`(?s)ProblemFilter\{[^}]*Status:\s*"open"`)
	n := 0
	for _, g := range []string{"../mcptools/*.go", "../api/copilot_*.go", "../api/chat_*.go", "../api/guided_*.go"} {
		files, err := filepath.Glob(g)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range files {
			if strings.HasSuffix(p, "_test.go") {
				continue
			}
			src, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			n++
			if m := bad.Find(src); m != nil {
				t.Errorf("%s: Ongoing() kullanın: %s", p, m)
			}
		}
	}
	if n < 20 {
		t.Fatalf("taranan dosya %d: kalıplar bayat", n)
	}
}
