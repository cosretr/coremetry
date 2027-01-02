package mcptools

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Açık problemler satır tavanından bağımsız ve öncelik sırasındadır: en eski
// P1, en yeni N satırın dışında kaldığında da devirde görünür.
func TestProblemWindowOpenByPriority(t *testing.T) {
	done := int64(900)
	d := problemWindowData([]chstore.Problem{
		{ID: "p3", Status: "open", Priority: "P3", StartedAt: 500},
		{ID: "x", Status: "open", StartedAt: 450},
		{ID: "ok", Status: "resolved", Priority: "P1", StartedAt: 400, ResolvedAt: &done},
		{ID: "p1", Status: "acknowledged", Priority: "P1", StartedAt: 100},
	}, 50, 1)
	var ids []string
	for _, r := range d.Open {
		ids = append(ids, r.ID)
	}
	if got := strings.Join(ids, ","); got != "p1,p3,x" || len(d.Rows) != 1 || len(d.Open) != d.StillOpen {
		t.Errorf("açık sırası %q, satır %d, sayaç %d", got, len(d.Rows), d.StillOpen)
	}
}

func TestHealthPayloadsSayNetworkUnmeasured(t *testing.T) {
	for name, body := range map[string]map[string]any{
		"db":        dbHealthPayload(DBHealthData{Rows: []DBHealthRow{{System: "oracle"}}}, 3600),
		"messaging": messagingHealthPayload(MessagingHealthData{Rows: []MessagingHealthRow{{System: "kafka"}}}, 3600),
	} {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(raw), `{"about_network":"AĞ ÖLÇÜLMEDİ`) {
			t.Errorf("%s: ağ notu ilk alan değil: %.200s", name, raw)
		}
	}
}

func TestExplainTraceErrorOrigin(t *testing.T) {
	sp := func(id, parent, svc, msg string) chstore.SpanRow {
		return chstore.SpanRow{SpanID: id, ParentSpanID: parent, ServiceName: svc, Name: "op-" + id, StatusCode: "error", StatusMessage: msg, StartTime: 1, EndTime: 2}
	}
	chain := []chstore.SpanRow{sp("a", "", "bff", "declined"), sp("b", "a", "loan", "DECLINE"), sp("c", "b", "scoring", "above cutoff")}
	if o := ttErrorOrigin(chain, []int{0, 1, 2}, 100); o == nil || o.Service != "scoring" || o.StatusMessage != "above cutoff" {
		t.Errorf("dip: %+v", o)
	}
	two := append(chain, sp("d", "b", "rates", "timeout"))
	if o := ttErrorOrigin(two, []int{0, 1, 2, 3}, 100); o != nil {
		t.Errorf("iki dipte seçim yapılmamalı: %+v", o)
	}
	an := traceToolAnalysis{ErrorSpanCount: 3, ErrorOrigin: ttErrorOrigin(chain, []int{0, 1, 2}, 100)}
	raw, _ := json.Marshal(explainTracePayload("t", an, nil, false))
	if !strings.Contains(string(raw), `"error_origin":{"meaning":"hata zincirinin dibi`) || !strings.Contains(string(raw), `"message":"above cutoff"`) {
		t.Errorf("gövde: %s", raw)
	}
}
