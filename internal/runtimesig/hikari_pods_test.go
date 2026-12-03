package runtimesig

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// v0.10.2529 — operator-reported: Hikari kataloğu servis süzgeçsiz okunur;
// başka bir serviste hikaricp_ adı olması JBoss servisinin profiline
// db_pool_* eklemiş, Trace › Metrics DB havuzu JMX datasource ailesini hiç
// denememişti. Aile yalnız servisin KENDİ pod'larında seri varsa çözülür
// (okuma kipi ve kip off).
func TestHikariResolvedOnlyOnServicePods(t *testing.T) {
	now := time.Unix(0, fixNow)
	names := []string{"hikaricp_connections_active", "hikaricp_connections_max", "hikaricp_connections_pending"}
	off := th()
	off.Mode = chstore.RuntimeSignalsOff
	for _, tc := range []struct {
		name   string
		th     Thresholds
		mine   bool // servisin pod'unda Hikari serisi var
		wantDB bool
	}{
		{"read mode, other service only", th(), false, false},
		{"off mode, other service only", off, false, false},
		{"read mode, own pod", th(), true, true},
		{"off mode, own pod", off, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &fakeReader{names: names, series: map[string][]chstore.SpanMetricSeries{}}
			if tc.mine {
				gk := []string{"svc-j-1", "", "", "Pool-1"}
				for _, n := range names {
					r.series[n] = []chstore.SpanMetricSeries{toSMS(gk, series(step(3, 10)))}
				}
			}
			rep, err := AnalyzeWith(context.Background(), r, "svc-j", "java", "", tc.th, now, AnalyzeOpts{Pods: []string{"svc-j-1"}})
			if err != nil {
				t.Fatal(err)
			}
			if got := rep.Profile.Has(SigDBPoolActive); got != tc.wantDB {
				t.Fatalf("db_pool_active resolved = %v, want %v (profile %+v)", got, tc.wantDB, rep.Profile.Signals)
			}
			if tc.th.Mode == chstore.RuntimeSignalsOff {
				probe := 0
				for _, q := range r.queries {
					switch {
					case q.Name == "hikaricp_connections_active":
						probe++
					case strings.HasPrefix(q.Name, "hikaricp"):
						t.Errorf("off mode reads only the existence probe, got %s", q.Name)
					}
				}
				if probe != 1 {
					t.Errorf("off mode existence probe queries = %d", probe)
				}
			}
		})
	}
}

func TestHikariOnPodsPure(t *testing.T) {
	res := []Resolved{{Signal: SigDBPoolActive, Metric: "hikaricp_connections_active"}}
	if hikariOnPods(res, nil) != nil {
		t.Fatal("no pod data → not resolved")
	}
	empty := []PodData{{Service: "s", Pod: "p", Series: map[SignalKey][]Point{SigDBPoolActive: nil}}}
	if hikariOnPods(res, empty) != nil {
		t.Fatal("empty series → not resolved")
	}
	ok := []PodData{{Service: "s", Pod: "p", Series: map[SignalKey][]Point{SigDBPoolMax: {{T: 1, V: 10}}}}}
	if len(hikariOnPods(res, ok)) != 1 {
		t.Fatal("any hikari series on own pod → resolved")
	}
}
