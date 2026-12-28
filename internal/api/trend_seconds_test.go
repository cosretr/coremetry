package api

import (
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// v0.5.187 kuralı: önbellek anahtarı her girdiyi taşır.
func TestTrendSecondsKeyCarriesEveryInput(t *testing.T) {
	from := time.Unix(1_800_000_000, 0)
	base := chstore.SecondTrendQuery{Kind: "endpoint", Service: "shop", Path: "/pay", From: from, To: from.Add(5 * time.Minute)}
	seen := map[string]string{trendSecondsKey(base): "taban"}
	for name, mut := range map[string]func(*chstore.SecondTrendQuery){
		"kind": func(q *chstore.SecondTrendQuery) { q.Kind = "service" }, "service": func(q *chstore.SecondTrendQuery) { q.Service = "cart" },
		"env": func(q *chstore.SecondTrendQuery) { q.Env = "uat" }, "entry": func(q *chstore.SecondTrendQuery) { q.EntryOnly = true },
		"path": func(q *chstore.SecondTrendQuery) { q.Path = "/x" }, "rpc": func(q *chstore.SecondTrendQuery) { q.RPC = true },
		"method": func(q *chstore.SecondTrendQuery) { q.Method = "GET" }, "system": func(q *chstore.SecondTrendQuery) { q.System = "oracle" },
		"instance": func(q *chstore.SecondTrendQuery) { q.Instance = "db1" }, "dbName": func(q *chstore.SecondTrendQuery) { q.DBName = "core" },
		"from": func(q *chstore.SecondTrendQuery) { q.From = from.Add(-time.Minute) }, "to": func(q *chstore.SecondTrendQuery) { q.To = from.Add(time.Minute) },
	} {
		q := base
		mut(&q)
		k := trendSecondsKey(q)
		if other, dup := seen[k]; dup {
			t.Errorf("%s ile %s aynı anahtarı paylaşıyor", name, other)
		}
		seen[k] = name
	}
}
