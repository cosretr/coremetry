package api

// service_metric_split.go — 2026-12-29 (operatör: "cluster ayrımını da ekle"):
// /metric-throughput'un cluster kırılımı. Grafana'daki karşılığı
// `sum by (deployment_environment_name, http_route)`. Cluster etiketi tahmin
// edilmez: ayardaki cluster etiketi, yoksa ortam süzgecinin kullandığı canlı
// etiket (değeri "<ortam>-<cluster>" olabilir; olduğu gibi gösterilir).

import (
	"context"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

// throughputBreakdowns — tanınan ?breakdown= değerleri; "_cluster" ekli olanlar
// ve "cluster" seriyi ayrıca cluster etiketine böler.
var throughputBreakdowns = map[string]bool{
	"route": true, "rpc_method": true, "cluster": true, "route_cluster": true, "rpc_method_cluster": true,
}

func breakdownByCluster(b string) bool { return strings.HasSuffix(b, "cluster") }

// clusterSplitKey — cluster kırılımının grup anahtarı; metrikte böyle bir etiket
// yoksa "" (seri bölünmez, arayüz bunu yazar).
func (s *Server) clusterSplitKey(ctx context.Context, src metricSource, metric string, to time.Time) (string, error) {
	r, ok := src.(httpEnvLabelReader)
	if !ok {
		if src.Name() == metricSourceCH {
			return "resource.k8s.cluster.name", nil
		}
		return "", nil
	}
	if metric == "" {
		metric = httpEnvMetric
	}
	at := to.Truncate(time.Minute)
	if l := r.MetricLabelMap().Get(vmetrics.RoleCluster); l != "" {
		vals, _, err := s.metricEnvLabelValues(ctx, r, metric, l, at)
		if err != nil {
			return "", err
		}
		if len(vals) > 0 {
			return l, nil
		}
	}
	el, err := s.metricEnvLabelFor(ctx, r, metric, at)
	if err != nil || len(el.Values) == 0 {
		return "", err
	}
	return el.Label, nil
}

// withClusterSplitRate — SAF: key doluysa her okumanın grubuna SONA eklenir.
func withClusterSplitRate(rate metricRateFn, key string) metricRateFn {
	if key == "" {
		return rate
	}
	return func(ctx context.Context, f chstore.MetricQueryFilter, mode string) ([]chstore.SpanMetricSeries, error) {
		f.GroupBy = append(append([]string(nil), f.GroupBy...), key)
		return rate(ctx, f, mode)
	}
}
