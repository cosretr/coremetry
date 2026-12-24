package api

import (
	"encoding/csv"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const exportT0 = int64(1_795_000_000) * 1e9

// Dosya: BOM + başlık + satır; mesaj AYNEN (maskeleme yok), 0 zaman boş.
func TestExceptionExportCSV(t *testing.T) {
	res := exportT0 + 60e9
	recs := exceptionExportRecords([]chstore.ExceptionGroup{
		{Fingerprint: "f1", Type: "AppException", Message: "kayıt 1234567890, \"x\"\nbulunamadı", Service: "orders-api",
			State: "new", FirstSeen: exportT0, Occurrences: 7, Priority: "P3", Spread: 2},
		{Fingerprint: "f2", Type: "T", Message: "=HYPERLINK(1)", ResolvedAt: &res, ResolveSource: "auto"},
	})
	w := httptest.NewRecorder()
	writeTriageCSV(w, "exceptions", exceptionExportHeader, recs, true)
	body := w.Body.String()
	if !strings.HasPrefix(body, "\ufeff") || w.Header().Get("X-Coremetry-Truncated") != "1" ||
		!strings.Contains(w.Header().Get("Content-Disposition"), "coremetry-exceptions-") {
		t.Fatalf("BOM / başlıklar eksik: %v", w.Header())
	}
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(body, "\ufeff"))).ReadAll()
	if err != nil || len(rows) != 3 {
		t.Fatalf("CSV okunmadı: %v, satır %d", err, len(rows))
	}
	col := func(row int, name string) string {
		for i, h := range rows[0] {
			if h == name {
				return rows[row][i]
			}
		}
		t.Fatalf("%s sütunu yok", name)
		return ""
	}
	for _, c := range []struct {
		row        int
		name, want string
	}{
		{1, "message", "kayıt 1234567890, \"x\"\nbulunamadı"},
		{1, "first_seen", "2026-11-18T11:06:40Z"},
		{1, "last_seen", ""}, {1, "resolved_at", ""},
		{1, "occurrences", "7"}, {1, "spread_services", "2"}, {1, "priority", "P3"},
		{2, "message", "'=HYPERLINK(1)"},
		{2, "resolved_at", "2026-11-18T11:07:40Z"}, {2, "resolve_source", "auto"},
	} {
		if got := col(c.row, c.name); got != c.want {
			t.Errorf("satır %d %s = %q, beklenen %q", c.row, c.name, got, c.want)
		}
	}
}

func TestInboxExportRecords(t *testing.T) {
	recs := inboxExportRecords([]InboxItem{
		{ID: "problem:p1", Kind: "problem", Service: "orders-api", StartedAt: exportT0, Clusters: []string{"a", "b"},
			Problem: &InboxProblemRef{ID: "p1", RuleID: "r", Metric: "error_rate", Value: 18.2, Threshold: 5}},
		{ID: "exception:f1", Kind: "exception"},
	})
	for _, r := range recs {
		if len(r) != len(inboxExportHeader) {
			t.Fatalf("sütun sayısı %d, başlık %d", len(r), len(inboxExportHeader))
		}
	}
	if got := strings.Join(recs[0][12:16], "|"); got != "r|error_rate|18.2|5" {
		t.Errorf("kural alanları = %q", got)
	}
	if recs[0][len(recs[0])-1] != "a b" || recs[1][14] != "" {
		t.Errorf("cluster / boş değer yanlış: %v %v", recs[0], recs[1])
	}
}

// Beklenmeyen gövde sessiz BOŞ dosya değil, hata.
func TestInboxExportBody(t *testing.T) {
	items, trunc, err := inboxExportBody(map[string]any{"items": []InboxItem{{ID: "x"}}, "truncated": false, "scanCapped": true})
	if err != nil || len(items) != 1 || !trunc {
		t.Fatalf("items=%d trunc=%v err=%v", len(items), trunc, err)
	}
	for _, bad := range []any{nil, map[string]any{}, []InboxItem{}} {
		if _, _, err := inboxExportBody(bad); err == nil {
			t.Errorf("%T için hata beklenirdi", bad)
		}
	}
}

func TestCSVCell(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "-12.5": "-12.5", "+90": "+90", "-1 rows": "'-1 rows", "@a": "'@a", "=1+1": "'=1+1", "a=b": "a=b",
	} {
		if got := csvCell(in); got != want {
			t.Errorf("csvCell(%q) = %q, beklenen %q", in, got, want)
		}
	}
}
