package mcptools

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Karşı tarafı görünmeyen çağrı ve eksik okunan trace hatanın kaynağı sayılmaz.
func TestErrorOriginSaysWhatWasNotSeen(t *testing.T) {
	sp := func(id, parent, svc, kind, status string) chstore.SpanRow {
		return chstore.SpanRow{SpanID: id, ParentSpanID: parent, ServiceName: svc, Name: "op-" + id, Kind: kind, StatusCode: status, StartTime: 1, EndTime: 2}
	}
	meaning := func(spans []chstore.SpanRow, capped bool) string {
		out := explainTracePayload("t", buildTraceToolAnalysis(spans, capped), nil, false)
		o, _ := out["error_origin"].(map[string]any)
		s, _ := o["meaning"].(string)
		return s
	}
	call := sp("b", "a", "web", "client", "error")
	call.Attributes = map[string]string{"server.address": "partner.example"}
	ext := []chstore.SpanRow{sp("a", "", "web", "server", "error"), call}
	if got := meaning(ext, false); !strings.Contains(got, "web → partner.example") || !strings.Contains(got, "izlenmiyor") || strings.Contains(got, "nereden geldiği budur") {
		t.Errorf("dış çağrı: %s", got)
	}
	inner := []chstore.SpanRow{sp("a", "", "web", "server", "error"), sp("b", "a", "web", "client", "error"), sp("c", "b", "loan", "server", "error")}
	if got := meaning(inner, false); !strings.Contains(got, "nereden geldiği budur") {
		t.Errorf("izlenen zincir: %s", got)
	}
	if got := meaning(inner, true); !strings.Contains(got, "tamamı okunamadı") || strings.Contains(got, "nereden geldiği budur") {
		t.Errorf("tavan: %s", got)
	}
}

func TestYearSlipNewYearNightUTC(t *testing.T) {
	now := time.Date(2026, 12, 31, 22, 30, 0, 0, time.UTC) // yerelde 1 Ocak 2027 01:30
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	hint := yearSlipHint(context.Background(), Deps{}, "from_iso", from, now)
	if !strings.Contains(hint, "2027-01-01T00:00:00Z") || !strings.Contains(hint, "henüz gelmedi") {
		t.Errorf("Z ile yazılan geçen yıl yakalanmadı: %q", hint)
	}
	ist := time.FixedZone("", 3*3600)
	if got := yearSlipHint(context.Background(), Deps{}, "from_iso", from.In(ist).Add(-3*time.Hour), now); strings.Contains(got, "henüz gelmedi") || !strings.Contains(got, "2027-01-01T00:00:00+03:00") {
		t.Errorf("yerel ofset: %q", got)
	}
	if got := yearSlipHint(context.Background(), Deps{}, "from_iso", time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC), now); got != "" {
		t.Errorf("doğru pencere: %q", got)
	}
}

// Bilerek sorulan geçen yıl bugüne çevrilmez; dış istemci hata değil not alır.
func TestCheckWindowYearChatAndExternal(t *testing.T) {
	now := time.Date(2027, 1, 6, 17, 0, 0, 0, time.UTC)
	from := now.AddDate(-1, 0, 0)
	note, err := checkWindowYear(WithChatReads(context.Background()), Deps{}, "ref_from_iso", from, now)
	if err == nil || note != "" || !strings.Contains(err.Error(), "bilerek o yılı sorduysa") || !strings.Contains(err.Error(), "artık saklanmıyor") {
		t.Errorf("sohbet: %q %v", note, err)
	}
	if note, err = checkWindowYear(context.Background(), Deps{}, "ref_from_iso", from, now); err != nil || !strings.Contains(note, "Yıl yanlış olabilir") {
		t.Errorf("dış istemci: %q %v", note, err)
	}
}

func TestSingleDatabaseSaysNetworkUnmeasured(t *testing.T) {
	for name, v := range map[string]any{
		"tek":  DBTargetHealthPayload(&chstore.DBErrorSummary{System: "oracle", Instance: "ora-1", Calls: 5}, 900),
		"aday": dbTargetCandidates(nil, nil, "x"),
	} {
		if raw, _ := json.Marshal(v); !strings.HasPrefix(string(raw), `{"about_network":"AĞ ÖLÇÜLMEDİ`) {
			t.Errorf("%s: %.120s", name, raw)
		}
	}
}

// Store somut tip olduğundan sahte okuyucu verilemiyor: bulunamayan kimliğin
// dönüş yolları kaynaktan denetlenir.
func TestMissingProblemReturnsValidIDs(t *testing.T) {
	for file, want := range map[string][]string{
		"problem_tools.go": {
			`return withOpenProblemRefs(ctx, d, map[string]any{"problemId": a.ProblemID, "found": false`,
			`return problemNotFound(ctx, d, a.ProblemID), nil`,
			`return withOpenProblemRefs(ctx, d, map[string]any{"problemId": id, "found": false`,
		},
		"tools.go":           {`return problemNotFound(ctx, d, a.ProblemID), nil`},
		"knowledge_tools.go": {`return withOpenProblemRefs(ctx, d, map[string]any{"found": false, "note": "problem not found"}), nil`},
	} {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range want {
			if !strings.Contains(string(src), w) {
				t.Errorf("%s: %q yok", file, w)
			}
		}
	}
}
