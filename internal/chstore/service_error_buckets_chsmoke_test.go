//go:build chsmoke

package chstore

// service_error_buckets_chsmoke_test.go — 2026-12-19: CoSRE hata oranı
// grafiğinin kova okuması GERÇEK CH'de (taze şema; tohum INSERT anında
// service_summary_5m + service_env_summary_5m'e akar). Kova sayımları ham
// tohumla birebir; ortamlı okuma yalnız o ortamı sayar; pencere dışı satır
// dönmez. Çalıştırma: chsmoke_test.go başlığı.

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestCHSmokeServiceErrorBuckets5m(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	stamp := time.Now().UnixNano()
	svc := fmt.Sprintf("errchart-svc-%d", stamp)
	envA, envB := fmt.Sprintf("smoke-env-a-%d", stamp), fmt.Sprintf("smoke-env-b-%d", stamp)
	b0 := time.Now().UTC().Truncate(5 * time.Minute).Add(-30 * time.Minute)

	// n span; errs tanesi hatalı; kova başından offset saniye sonra.
	seed := func(env string, at time.Time, n, errs int) {
		t.Helper()
		q := fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code, deploy_env, sample_weight)
			SELECT concat('%[1]s', toString(number), '%[2]d'), concat('%[1]s', toString(number), '%[2]d'), 'op', '%[1]s', 'server',
			       toDateTime64(%[2]d + (number %% 60), 9, 'UTC'), 1000000, if(number < %[3]d, 'error', 'ok'), '%[4]s', 1
			FROM numbers(%[5]d)`, svc, at.Unix(), errs, env, n)
		if err := st.conn.Exec(ctx, q); err != nil {
			t.Fatalf("tohum: %v", err)
		}
	}
	seed(envA, b0.Add(10*time.Second), 100, 5)
	seed(envB, b0.Add(20*time.Second), 50, 10)
	seed(envA, b0.Add(5*time.Minute+10*time.Second), 40, 20)
	seed(envA, b0.Add(-time.Hour), 30, 30) // pencere dışı

	from, to := b0.Add(time.Minute), b0.Add(10*time.Minute) // alt sınır kovaya hizalanır
	all, err := st.ServiceErrorBuckets5m(ctx, svc, "", from, to)
	if err != nil {
		t.Fatalf("tüm ortamlar: %v", err)
	}
	if len(all) != 2 || all[0].T != b0.Unix() || all[0].Spans != 150 || all[0].Errors != 15 || all[1].Spans != 40 || all[1].Errors != 20 {
		t.Fatalf("tüm ortamlar kovaları: %+v", all)
	}
	onlyB, err := st.ServiceErrorBuckets5m(ctx, svc, envB, from, to)
	if err != nil {
		t.Fatalf("ortamlı: %v", err)
	}
	if len(onlyB) != 1 || onlyB[0].Spans != 50 || onlyB[0].Errors != 10 {
		t.Fatalf("ortam %s kovaları: %+v", envB, onlyB)
	}
}
