//go:build chsmoke

// app_oom_chsmoke_test.go — bellek hatası okuması GERÇEK ClickHouse'ta: aday
// gruplar, LIMIT BY, pod / sunucu kolonları, "yok say", pencere ve açık
// Problem'in grubu düşse de okunması.
package chstore

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestCHSmokeAppOOM(t *testing.T) {
	st := smokeStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	tag := fmt.Sprintf("%d", now.UnixNano())
	java, net, muted, quiet := "orders-"+tag, "billing-"+tag, "muted-"+tag, "quiet-"+tag
	const oom, heap = "java.lang.OutOfMemoryError", "Java heap space"
	insert := func(trace, svc, pod, typ, msg string, ago time.Duration) {
		t.Helper()
		rk, rv := []string{"host.name"}, []string{"win-01"}
		if pod != "" {
			rk, rv = []string{"k8s.pod.name", "k8s.namespace.name"}, []string{pod, "shop"}
		}
		ev := fmt.Sprintf(`[{"name":"exception","attributes":{"exception.type":%q,"exception.message":%q,"exception.stacktrace":"at A.b"}}]`, typ, msg)
		if err := st.conn.Exec(ctx, `INSERT INTO spans (trace_id, span_id, service_name, host_name, kind, status_code, name, time, duration, events, res_keys, res_values)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, trace, "s1", svc, "win-01", "server", "error", "GET /", now.Add(-ago), int64(1000), ev, rk, rv); err != nil {
			t.Fatal(err)
		}
	}
	insert("a", java, "orders-0", oom, heap, time.Minute)
	insert("a", java, "orders-0", oom, heap, 2*time.Minute) // aynı istek
	insert("b", java, "orders-1", "jakarta.servlet.ServletException", "Handler dispatch failed: java.lang.OutOfMemoryError: Java heap space", 3*time.Minute)
	insert("c", java, "orders-2", oom, heap, 50*time.Minute) // pencere dışı
	insert("d", java, "orders-3", "java.lang.IllegalStateException", "x", time.Minute)
	insert("e", net, "", "System.OutOfMemoryException", "Out of memory.", time.Minute)
	insert("f", muted, "muted-0", oom, heap, time.Minute)
	insert("g", quiet, "quiet-0", oom, heap, 29*time.Minute)
	if _, _, err := st.RefreshExceptionGroups(ctx, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := st.conn.Exec(ctx, `INSERT INTO exception_groups (fingerprint, ex_type, ex_message, service, first_seen, last_seen, occurrences, state, version)
		SELECT fingerprint, ex_type, ex_message, service, first_seen, last_seen, occurrences, 'ignored', version + 1 FROM exception_groups FINAL WHERE service = ?`, muted); err != nil {
		t.Fatal(err)
	}
	got, err := st.FindAppOOM(ctx, now, []string{quiet})
	if err != nil {
		t.Fatalf("GERÇEK ClickHouse'ta hata: %v", err)
	}
	f, _ := SummarizeAppOOM(java, got[java], 0)
	if f.Requests != 2 || len(f.Pods) != 2 || f.Pods[0] != "orders-0" || f.Host || f.Kind != "heap" || !f.Repeated() {
		t.Errorf("java: %+v", f)
	}
	n, _ := SummarizeAppOOM(net, got[net], 0)
	if n.Requests != 1 || len(n.Pods) != 1 || n.Pods[0] != "win-01" || !n.Host || n.Kind != "dotnet" {
		t.Errorf(".net: %+v", n)
	}
	if len(got[muted]) != 0 || len(got[quiet]) != 1 {
		t.Errorf("yok sayılan %d, açık Problem'in servisi %d", len(got[muted]), len(got[quiet]))
	}
	// k8s kolonu olmayan kurulum.
	old, err := st.excHits(ctx, appOOMSpec, []string{java, net}, now.Add(-AppOOMWindow), now, nil, false)
	if err != nil || len(old[java]) != 2 || old[java][0].Pod != "win-01" {
		t.Errorf("kolonsuz kurulum: %v %+v", err, old[java])
	}
}
