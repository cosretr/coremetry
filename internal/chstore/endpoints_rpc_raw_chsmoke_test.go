//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/config"
)

// TestCHSmokeEndpointsRPCRaw — GERÇEK ClickHouse: RPC & Messaging sekmesi
// ortam süzgeciyle de satır döner, süzgeçsiz (MV) okumayla aynı satırları
// sayar ve başka ortamı, HTTP rotasını, istemci span'ini karıştırmaz.
func TestCHSmokeEndpointsRPCRaw(t *testing.T) {
	addr := os.Getenv("CH_SMOKE_ADDR")
	if addr == "" {
		t.Skip("CH_SMOKE_ADDR verilmedi — gerçek CH testi atlanıyor")
	}
	st, err := New(config.CHConfig{Addr: addr, Database: "default", DialTimeout: "10s"}, config.RetentionConfig{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	svc := fmt.Sprintf("rpcraw%d", time.Now().UnixNano())
	// env-a: 40 gRPC (10 hatalı) + 20 kuyruk; gürültü: HTTP rotası, istemci. env-b: 7 gRPC.
	for _, r := range []struct {
		n                             int
		name, kind, route, env, errIf string
	}{
		{40, "orders.v1.Orders/Get", "server", "", "env-a", "number % 4 = 0"},
		{20, "orders process", "consumer", "", "env-a", "0"},
		{30, "GET /orders", "server", "/orders", "env-a", "0"},
		{30, "orders.v1.Orders/Get", "client", "", "env-a", "0"},
		{7, "orders.v1.Orders/Get", "server", "", "env-b", "0"},
	} {
		if err := st.conn.Exec(ctx, fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code, http_route, deploy_env)
			SELECT concat('%[1]s%[4]s%[6]s', toString(number)), toString(number), '%[3]s', '%[1]s', '%[4]s', now64(9) - toIntervalSecond(600 + number), 5000000,
			       if(%[7]s, 'error', 'ok'), '%[5]s', '%[6]s' FROM numbers(%[2]d)`, svc, r.n, r.name, r.kind, r.route, r.env, r.errIf)); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	read := func(q EndpointsQuery) map[string]EndpointRow {
		t.Helper()
		q.From, q.To, q.Service, q.Entry, q.Limit = now.Add(-time.Hour), now, svc, EntryRPC, 100
		rows, err := st.GetEndpoints(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]EndpointRow{}
		for _, r := range rows {
			out[r.Path] = r
		}
		return out
	}
	a := read(EndpointsQuery{Env: "env-a"})
	if g, k := a["orders.v1.Orders/Get"], a["orders process"]; len(a) != 2 || g.Calls != 40 || g.Errors != 10 || k.Calls != 20 {
		t.Fatalf("env-a: %+v", a)
	}
	b, all := read(EndpointsQuery{Env: "env-b"}), read(EndpointsQuery{})
	if len(all) != 2 {
		t.Fatalf("süzgeçsiz: %+v", all)
	}
	for p, r := range all {
		if r.Calls != a[p].Calls+b[p].Calls || r.Errors != a[p].Errors+b[p].Errors {
			t.Errorf("%s: süzgeçsiz %d/%d, ortamların toplamı %d/%d", p, r.Calls, r.Errors, a[p].Calls+b[p].Calls, a[p].Errors+b[p].Errors)
		}
	}
	if s := read(EndpointsQuery{Env: "env-a", Search: "process"}); len(s) != 1 || s["orders process"].Calls != 20 {
		t.Errorf("arama: %+v", s)
	}
	if s := read(EndpointsQuery{Env: "env-a", BySignature: true, Sort: "p99Ms"}); len(s) != 2 {
		t.Errorf("biçime göre grupla: %+v", s)
	}
}
