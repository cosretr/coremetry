package vmetrics

import (
	"context"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// IISPoolStateMetric — IIS havuzunun durum sayacı (collector iisreceiver).
const IISPoolStateMetric = "iis.application_pool.state"

// IISPoolUp — havuz istek kabul ediyor: 2 = açık, istek gelmediği için süreç
// yok; 3 = çalışıyor (api iisStateName ile aynı ayrım).
func IISPoolUp(state int) bool { return state == 2 || state == 3 }

// IISPoolKey — bir sunucudaki bir havuz.
func IISPoolKey(host, pool string) [2]string { return [2]string{host, pool} }

func iisPoolFilter(now time.Time, window time.Duration, hosts, pools []string) chstore.MetricQueryFilter {
	f := hostServiceFilter(IISPoolStateMetric, now, window, []string{"host.name", "iis.application_pool"}, hosts, nil)
	if len(pools) > 0 && len(pools) <= hostServiceFilterMax {
		f.Filters = append(f.Filters, chstore.FilterExpr{Key: "iis.application_pool", Op: "IN", Values: pools})
	}
	return f
}

// IISPoolStates — havuzların son window içindeki son durumu; hosts / pools boş =
// hepsi. Bu sürede ölçüm yollamayan havuz haritada yoktur.
func (s *Service) IISPoolStates(ctx context.Context, now time.Time, window time.Duration, hosts, pools []string) (map[[2]string]int, error) {
	rows, err := s.QueryMetricLatest(ctx, LatestQuery{Filter: iisPoolFilter(now, window, hosts, pools)})
	if err != nil {
		return nil, err
	}
	out := make(map[[2]string]int, len(rows))
	for _, r := range rows {
		if len(r.GroupKey) == 2 && len(r.Points) > 0 && r.GroupKey[0] != "" && r.GroupKey[1] != "" {
			out[IISPoolKey(r.GroupKey[0], r.GroupKey[1])] = int(r.Points[len(r.Points)-1].Value)
		}
	}
	return out, nil
}
