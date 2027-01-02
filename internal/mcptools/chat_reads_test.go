package mcptools

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestKnowledgeGuideFallback(t *testing.T) {
	g, ok := knowledgeGuide("alarm kurmak istiyorum")
	if !ok || len(g.Steps) == 0 || len(g.Links) == 0 || !strings.HasPrefix(g.Links[0].Href, "/") {
		t.Fatalf("yol tarifi bağlantıyla gelmeli: %+v", g)
	}
	if _, ok := knowledgeGuide("zzqx"); ok {
		t.Error("eşleşmeyen aramada tarif uydurulmaz")
	}
	if ChatReadsOn(context.Background()) || !ChatReadsOn(WithChatReads(context.Background())) {
		t.Error("ek okumalar yalnız işaretli bağlamda")
	}
}

func TestMessagingProblems(t *testing.T) {
	rows := []MessagingHealthRow{{Destination: "stock.daily"}, {Destination: "a"}}
	probs := []chstore.Problem{
		{Service: "orders", Metric: "kafka_lag_max", RuleName: "lag"},
		{Service: "stock", Metric: "error_rate", Description: "Consumer of stock.daily is failing"},
		{Service: "cart", Metric: "error_rate", Description: "a b"},
	}
	got := messagingProblems(probs, rows)
	if len(got) != 2 || got[0].Service != "orders" || got[1].Service != "stock" {
		t.Fatalf("%+v", got)
	}
	if s := messagingProblemsTR(got, false, time.Now()); !strings.Contains(s, "problemi 2") || !strings.Contains(s, "orders: lag") {
		t.Errorf("%q", s)
	}
	if s := messagingProblemsTR(nil, true, time.Now()); !strings.Contains(s, "ilk 200") {
		t.Errorf("tavan söylenmeli: %q", s)
	}
}
