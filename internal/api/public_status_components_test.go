package api

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestPublicComponents(t *testing.T) {
	boom := errors.New("okunamadı")
	svc := chstore.StatusComponent{ID: "s", Name: "Siparişler", ServiceName: "orders-api"}
	mon := chstore.StatusComponent{ID: "m", Name: "Giriş", MonitorID: "m1"}
	prob := func(sev, status string) chstore.Problem {
		return chstore.Problem{Service: "orders-api", Severity: sev, Status: status, RuleName: "p99"}
	}
	up := map[string]chstore.MonitorResult{"m1": {MonitorID: "m1", Status: "up"}}
	down := map[string]chstore.MonitorResult{"m1": {MonitorID: "m1", Status: "down", Message: "HTTP 500"}}
	both := []chstore.StatusComponent{svc, mon}
	for _, tc := range []struct {
		name    string
		comps   []chstore.StatusComponent
		in      publicReads
		want    []string
		overall string
	}{
		{"her şey yolunda", both, publicReads{monitors: up}, []string{"operational", "operational"}, "operational"},
		{"üstlenilmiş kritik arızadır", both, publicReads{monitors: up, problems: []chstore.Problem{prob("critical", "acknowledged")}}, []string{"outage", "operational"}, "outage"},
		{"en ağır Problem kazanır", both, publicReads{monitors: up, problems: []chstore.Problem{prob("critical", "open"), prob("warning", "open")}}, []string{"outage", "operational"}, "outage"},
		{"uyarı", both, publicReads{monitors: up, problems: []chstore.Problem{prob("warning", "open")}}, []string{"degraded", "operational"}, "degraded"},
		{"Problem okunamadı: çalışıyor denmez", both, publicReads{monitors: up, probErr: boom}, []string{"unknown", "operational"}, "unknown"},
		{"monitör okunamadı: çalışıyor denmez", both, publicReads{monErr: boom}, []string{"operational", "unknown"}, "unknown"},
		{"bilinen arıza bilinmeyenin önünde", both, publicReads{monitors: down, probErr: boom}, []string{"unknown", "outage"}, "outage"},
		{"okunamayan kaynağı kullanan bileşen yok", []chstore.StatusComponent{mon}, publicReads{monitors: up, probErr: boom}, []string{"operational"}, "operational"},
		{"yeni monitör genel durumu değiştirmez", both, publicReads{monitors: map[string]chstore.MonitorResult{}}, []string{"operational", "unknown"}, "operational"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, overall := publicComponents(tc.comps, tc.in, func(string) ([]float64, error) { return []float64{1}, nil })
			if overall != tc.overall || len(rows) != len(tc.want) {
				t.Fatalf("genel %q, %d satır; beklenen %q, %d", overall, len(rows), tc.overall, len(tc.want))
			}
			for i, w := range tc.want {
				if rows[i].Status != w {
					t.Errorf("%s: %q, beklenen %q", rows[i].Name, rows[i].Status, w)
				}
			}
		})
	}
}

// Oturumsuz uç: kural adı, eşik ve ham denetim hatası dışarı çıkmaz.
func TestPublicComponentReasons(t *testing.T) {
	svc := []chstore.StatusComponent{{ID: "s", Name: "Siparişler", ServiceName: "orders-api"}}
	mon := []chstore.StatusComponent{{ID: "m", Name: "Giriş", MonitorID: "m1"}}
	prob := func(rule, metric, cmp string) publicReads {
		return publicReads{problems: []chstore.Problem{{Service: "orders-api", Severity: "warning", RuleID: rule, RuleName: "GIZLI >5%", Metric: metric, Comparator: cmp}}}
	}
	check := func(status, msg string, code uint16) publicReads {
		return publicReads{monitors: map[string]chstore.MonitorResult{"m1": {Status: status, Message: msg, HTTPCode: code}}}
	}
	for _, tc := range []struct {
		name  string
		comps []chstore.StatusComponent
		in    publicReads
		want  string
	}{
		{"hata oranı", svc, prob("r", "error_rate", ">"), "errors"},
		{"yanıt süresi", svc, prob("r", "http_p99_ms", ">"), "slow"},
		{"motor: hata", svc, prob(chstore.EngineProblemPrefix+chstore.EngineClassError, "x", ""), "errors"},
		{"anomali nedeni söylemez", svc, prob("anomaly-auto:x", "anomaly_ratio", ""), "issue"},
		{"veritabanı süresi yanıt süresi değildir", svc, prob("r", "db_p99_ms", ">"), "issue"},
		{"alt sınır", svc, prob("r", "p99_ms", "<"), "issue"},
		{"bağlantı hatası", mon, check("down", `Get "http://GIZLI:8080": refused`, 0), "down"},
		{"HTTP 500 yanıttır", mon, check("down", "GIZLI HTTP 500", 500), "issue"},
		{"sertifika", mon, check("down", "certificate expires in 3 day(s) GIZLI", 0), "issue"},
		{"monitör adresi hatalı", mon, check("down", "bad target: GIZLI", 0), "issue"},
		{"yavaş", mon, check("degraded", "GIZLI", 200), "slowResponse"},
		{"ölçüm yok", mon, publicReads{}, "noData"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, _ := publicComponents(tc.comps, tc.in, func(string) ([]float64, error) { return nil, nil })
			if rows[0].Reason != tc.want || rows[0].Message == "" {
				t.Errorf("neden %q, ileti %q; beklenen %q", rows[0].Reason, rows[0].Message, tc.want)
			}
			if b, _ := json.Marshal(rows); strings.Contains(string(b), "GIZLI") {
				t.Errorf("iç metin dışarı çıktı: %s", b)
			}
		})
	}
}
