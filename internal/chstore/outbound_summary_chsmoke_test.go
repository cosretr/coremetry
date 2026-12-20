//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"
)

// outbound_summary_chsmoke_test.go — v0.10.2668 (External audit Dilim 2).
// outbound_summary_{5m,1m} GERÇEK ClickHouse'a karşı:
//
//   - MV'ler boot'ta yaratılıyor ve span INSERT'iyle doluyor (bozuk MV
//     ifadesi her span INSERT'ini write_failed ile düşürürdü — tohum
//     INSERT'inin hatasız dönmesi bunun kanıtı);
//   - Go↔SQL eşliği: MV'nin path / status_class kolonu Go'daki
//     outboundPathOf / outboundStatusClass ile AYNI; host topoloji düğüm
//     adı (geçit dönüşümü dahil);
//   - popülasyon kapıları: db / server / hostsuz span MV'ye girmez;
//   - kolon tipleri: host/path String, method/status_class LowCardinality;
//   - EXPLAIN indexes=1: host süzgeci birincil anahtarı kullanıyor.
//
// v0.10.2670 (Dilim 2b) — yeni vakalar: geçit önekli yol (öneki sökülür,
// query'li ve derin/kesilmiş biçimleri), URL'siz RPC yolu (rpc.service attr
// + rpc_method kolonu; yalnız metot), 4 segmentte kesilen yol ("/…",
// kesim '/' üstüne düşen 200 bayt vakası). Ham geri dönüş okuması
// (GetExternalHostPaths) her host için MV ile AYNI yol anahtarlarını verir.

func chLit(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s) + "'"
}

func chArr(xs []string) string {
	q := make([]string, len(xs))
	for i, x := range xs {
		q[i] = chLit(x)
	}
	return "[" + strings.Join(q, ", ") + "]"
}

func TestCHSmokeOutboundSummary(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	stamp := time.Now().UnixNano()
	svc := fmt.Sprintf("smoke-outbound-%d", stamp)
	base := time.Now().UTC().Add(-20 * time.Minute).Truncate(time.Minute)
	z70 := strings.Repeat("z", 70)
	q60 := strings.Repeat("q", 60)
	y64 := strings.Repeat("y", 64)

	type seed struct {
		kind, dbSystem, method, rpc, rpcMethod, peer, status string
		httpStatus                                           uint16
		keys, vals                                           []string
		// beklenen MV satırı (dahilse)
		in   bool
		host string
	}
	seeds := []seed{
		{kind: "client", method: "GET", status: "ok", httpStatus: 200,
			keys: []string{"server.address", "url.full"}, vals: []string{"api.vendor.test", "https://api.vendor.test/v1/orders/12345/items/x?token=abc#f"},
			in: true, host: "api.vendor.test"},
		{kind: "client", method: "POST", peer: "payments-ext", status: "error", httpStatus: 503,
			keys: []string{"http.url"}, vals: []string{"/a//b/"},
			in: true, host: "payments-ext"},
		{kind: "client", method: "GET", status: "ok", httpStatus: 201,
			keys: []string{"server.address", "url.full"}, vals: []string{"gw.example.test", "https://gw.example.test/10.0.0.1_8080/OrderSvc/api/v1/z"},
			in: true, host: "OrderSvc@10.0.0.1:8080"},
		{kind: "client", method: "GET", status: "ok", httpStatus: 200,
			keys: []string{"server.address", "url.full"}, vals: []string{"gw.example.test", "https://gw.example.test/10.0.0.1_8080/OrderSvc?x=1"},
			in: true, host: "OrderSvc@10.0.0.1:8080"},
		{kind: "client", method: "POST", status: "ok", httpStatus: 200,
			keys: []string{"server.address", "http.url"}, vals: []string{"gw.example.test", "https://gw.example.test/svc.example.test_443/Pay/a/b/c/d/e"},
			in: true, host: "Pay@svc.example.test:443"},
		{kind: "client", rpc: "grpc", status: "error",
			keys: []string{"net.peer.name"}, vals: []string{"rpc.vendor.test"},
			in: true, host: "rpc.vendor.test"},
		{kind: "client", rpc: "grpc", rpcMethod: "GetOrder", status: "ok",
			keys: []string{"net.peer.name", "rpc.service"}, vals: []string{"rpc.vendor.test", "shop.v1.OrderService"},
			in: true, host: "rpc.vendor.test"},
		{kind: "client", rpc: "grpc", rpcMethod: "shop.v1.Stock/Check", status: "ok",
			keys: []string{"net.peer.name"}, vals: []string{"rpc.vendor.test"},
			in: true, host: "rpc.vendor.test"},
		{kind: "client", method: "GET", status: "ok", httpStatus: 200,
			keys: []string{"server.address", "url.full"}, vals: []string{"trunc.vendor.test", "https://trunc.vendor.test/v1/a/b/c/d/e/f"},
			in: true, host: "trunc.vendor.test"},
		{kind: "client", method: "GET", status: "ok", httpStatus: 200,
			keys: []string{"server.address", "url.full"}, vals: []string{"trunc.vendor.test", "https://trunc.vendor.test" + strings.Repeat("/"+y64, 5)},
			in: true, host: "trunc.vendor.test"},
		{kind: "client", method: "PUT", status: "unset", httpStatus: 404,
			keys: []string{"server.address", "url.full"}, vals: []string{"long.vendor.test", "https://long.vendor.test/" + z70 + "/y"},
			in: true, host: "long.vendor.test"},
		{kind: "client", method: "GET", status: "ok", httpStatus: 302,
			keys: []string{"server.address", "url.full"}, vals: []string{"cap.vendor.test", "https://cap.vendor.test/" + q60 + "/" + q60 + "/" + q60 + "/" + q60 + "/" + q60},
			in: true, host: "cap.vendor.test"},
		{kind: "client", method: "DELETE", status: "ok", httpStatus: 204,
			keys: []string{"server.address", "url.path"}, vals: []string{"rel.vendor.test", "a/b"},
			in: true, host: "rel.vendor.test"},
		{kind: "client", method: "GET", status: "ok", httpStatus: 200,
			keys: []string{"server.address", "url.full"}, vals: []string{"root.vendor.test", "https://root.vendor.test"},
			in: true, host: "root.vendor.test"},
		// Dışarıda kalanlar: db span'i, server span'i, hostsuz client.
		{kind: "client", dbSystem: "postgresql", status: "ok", keys: []string{"server.address"}, vals: []string{"db.vendor.test"}},
		{kind: "server", method: "GET", status: "ok", httpStatus: 200, keys: []string{"server.address"}, vals: []string{"srv.vendor.test"}},
		{kind: "client", method: "GET", status: "ok", httpStatus: 200, keys: []string{"url.full"}, vals: []string{"https://nohost.test/a"}},
	}
	rows := make([]string, 0, len(seeds))
	for i, s := range seeds {
		rows = append(rows, fmt.Sprintf("(%s, %s, 'call', %s, %s, toDateTime64(%d, 9, 'UTC'), %d, %s, %s, %s, %d, %s, %s, %s, 'smoke-env', %s, %s)",
			chLit(fmt.Sprintf("%s-%d", svc, i)), chLit(fmt.Sprintf("%s-%d", svc, i)), chLit(svc), chLit(s.kind),
			base.Unix()+int64(i), (i+1)*1_000_000, chLit(s.status), chLit(s.dbSystem), chLit(s.method), s.httpStatus,
			chLit(s.rpc), chLit(s.rpcMethod), chLit(s.peer), chArr(s.keys), chArr(s.vals)))
	}
	q := `INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code,
		db_system, http_method, http_status, rpc_system, rpc_method, peer_service, deploy_env, attr_keys, attr_values) VALUES ` +
		strings.Join(rows, ", ")
	if err := st.conn.Exec(ctx, q); err != nil {
		t.Fatalf("tohum INSERT düştü — MV ifadesi ingest'i kırıyor olabilir: %v", err)
	}

	// Beklenen satırlar: Go ikizleri (outboundPathOf / outboundStatusClass)
	// span alanlarından; aynı anahtar iki kez düşerse sayım toplanır.
	wantN := map[string]int{}
	wantPaths := map[string]map[string]bool{} // host → yol (boş hariç): geri dönüş eşliği
	for _, s := range seeds {
		if !s.in {
			continue
		}
		m := s.method
		if m == "" {
			m = s.rpc
		}
		attrs := map[string]string{}
		for i, k := range s.keys {
			attrs[k] = s.vals[i]
		}
		p := outboundPathOf(outboundSpanFromAttrs(attrs, "", s.rpcMethod, s.peer))
		wantN[strings.Join([]string{s.host, p, m, outboundStatusClass(s.httpStatus, s.status), "smoke-env"}, "|")]++
		if p != "" {
			if wantPaths[s.host] == nil {
				wantPaths[s.host] = map[string]bool{}
			}
			wantPaths[s.host][p] = true
		}
	}
	want := []string{}
	for k, n := range wantN {
		want = append(want, k+"|"+fmt.Sprint(n))
	}
	sort.Strings(want)
	t.Logf("beklenen MV satırları:\n%s", strings.Join(want, "\n"))

	for _, mv := range outboundRetentionMVs {
		var got []string
		for i := 0; i < 20; i++ {
			got = got[:0]
			r, err := st.conn.Query(ctx, `
				SELECT host, path, method, status_class, deploy_env, countMerge(span_count_state)
				FROM `+mv+`
				WHERE service_name = ? AND time_bucket >= ?
				GROUP BY host, path, method, status_class, deploy_env
				ORDER BY host, path
				LIMIT 100
				SETTINGS max_execution_time = 10`, svc, base.Add(-10*time.Minute))
			if err != nil {
				t.Fatalf("%s okunamadı: %v", mv, err)
			}
			for r.Next() {
				var h, p, m, sc, env string
				var n uint64
				if err := r.Scan(&h, &p, &m, &sc, &env, &n); err != nil {
					t.Fatalf("%s scan: %v", mv, err)
				}
				got = append(got, strings.Join([]string{h, p, m, sc, env, fmt.Sprint(n)}, "|"))
			}
			r.Close()
			if len(got) >= len(want) {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		sort.Strings(got)
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Fatalf("%s Go↔SQL eşliği bozuk:\n got:\n%s\nwant:\n%s", mv, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}

		// Kolon tipleri (clickhouse-schema C2/C3).
		types := map[string]string{}
		r, err := st.conn.Query(ctx, `SELECT name, type FROM system.columns
			WHERE database = currentDatabase() AND table = ? AND name IN ('host', 'path', 'method', 'status_class')`, mv)
		if err != nil {
			t.Fatalf("%s system.columns: %v", mv, err)
		}
		for r.Next() {
			var n, ty string
			if err := r.Scan(&n, &ty); err != nil {
				t.Fatal(err)
			}
			types[n] = ty
		}
		r.Close()
		for col, ty := range map[string]string{"host": "String", "path": "String",
			"method": "LowCardinality(String)", "status_class": "LowCardinality(String)"} {
			if types[col] != ty {
				t.Errorf("%s.%s tipi %q, want %q", mv, col, types[col], ty)
			}
		}

		// EXPLAIN: host süzgeci birincil anahtarı kullanır.
		r, err = st.conn.Query(ctx, `EXPLAIN indexes = 1
			SELECT countMerge(span_count_state) FROM `+mv+`
			WHERE host = 'api.vendor.test' AND time_bucket >= now() - INTERVAL 1 HOUR`)
		if err != nil {
			t.Fatalf("%s EXPLAIN: %v", mv, err)
		}
		var plan []string
		for r.Next() {
			var ln string
			if err := r.Scan(&ln); err != nil {
				t.Fatal(err)
			}
			plan = append(plan, ln)
		}
		r.Close()
		p := strings.Join(plan, "\n")
		if !strings.Contains(p, "PrimaryKey") || !strings.Contains(p, "host") {
			t.Errorf("%s: EXPLAIN birincil anahtarı host ile kullanmıyor:\n%s", mv, p)
		}
		t.Logf("%s EXPLAIN:\n%s", mv, p)
	}

	// Ham geri dönüş (GetExternalHostPaths, MV pencereyi kapsamadığında
	// /api/external/host/paths) her host için MV ile AYNI yol anahtarları:
	// geçit hostu "<Svc>@<ip>:<port>" ile eşlenir (eskiden hep boştu), RPC
	// yolu, kesme işareti.
	for host, paths := range wantPaths {
		got, err := st.GetExternalHostPaths(ctx, host, []string{svc}, base.Add(-10*time.Minute), time.Now().Add(time.Minute), 100)
		if err != nil {
			t.Fatalf("geri dönüş yol okuması (%s): %v", host, err)
		}
		gotSet := []string{}
		for _, r := range got {
			gotSet = append(gotSet, r.Path)
		}
		wantSet := []string{}
		for p := range paths {
			wantSet = append(wantSet, p)
		}
		sort.Strings(gotSet)
		sort.Strings(wantSet)
		if strings.Join(gotSet, "\n") != strings.Join(wantSet, "\n") {
			t.Errorf("geri dönüş yol anahtarları MV'den ayrıştı (%s):\n got: %q\nwant: %q", host, gotSet, wantSet)
		}
	}
}
