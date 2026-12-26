package api

// service_metric_scope.go — v0.10.2720 (servis Genel sekmesi H6/H19): ortam VE
// cluster seçimi /metric-red ile /metric-throughput'a AYNI yoldan uygulanır.
//
// Önceden /metric-throughput VM'de ortamı hiç süzmüyordu (EnvFilterExpr VM'de
// bilerek reddeder: iki semconv yazımı iki ayrı etikettir) ve iki uç da
// cluster'ı tanımıyordu; karo ortama, yanındaki grafik tüm ortamlara bakıyordu.
// Çözücü /red-family'ninki (resolveMetricEnvScopeMapped: aynı etiket, aynı canlı
// değerler, aynı cluster → ortam eşlemesi): HTTP Metrics sekmesiyle aynı sayı.
//
// Neden bağın (tputBinding) içinde DEĞİL: bağ yalnız kimliktir (hangi metrik,
// hangi etiket). Kapsamda trafik olmaması kimlik yokluğu değildir; öyle
// sayılsaydı sessiz bir ortam 10 dakikalık "metrik yok" bağı yazardı
// (withPageScopeRate).

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

// metricPageScope — bir isteğin ortam + cluster kapsamı. Filters boş olmayan
// kapsam uygulanmıştır; Wider = istenen kapsam uygulanamadı, seriler daha geniş.
// Env yalnız VM'de dolu (UI hangi terimin çözülmediğini oradan okur).
type metricPageScope struct {
	Filters []chstore.FilterExpr
	Env     *httpEnvScope
	Wider   bool
}

// resolveMetricPageScope — VM: canlı etiket değerlerine çözer (metric = ortam
// etiketinin aranacağı aile; "" = HTTP histogramı). CH: ortam EnvFilterExpr ile
// çağıranda (withEnvFilter) süzülür, burada yalnız cluster eklenir. İkisi de
// boşsa sıfır kapsam: sorgu ve gövde bayt bayt eski.
func (s *Server) resolveMetricPageScope(ctx context.Context, src metricSource, service, env, cluster, metric string, to time.Time) metricPageScope {
	if env == "" && cluster == "" {
		return metricPageScope{}
	}
	if sc := s.serviceMetricREDPageScope(ctx, src, service, env, cluster, to, metric); sc != nil {
		fs := httpEnvScopeFilters(*sc)
		return metricPageScope{Filters: fs, Env: sc, Wider: len(fs) == 0}
	}
	var out metricPageScope
	if env != "" {
		_, ok := src.EnvFilterExpr(env)
		out.Wider = !ok
	}
	if cluster != "" {
		if f, ok := chClusterFilter(src, cluster); ok {
			out.Filters = []chstore.FilterExpr{f}
		} else {
			out.Wider = true
		}
	}
	return out
}

// chClusterFilter — SAF: ClickHouse kaynağında cluster ifadesi (metric_points'in
// iyi bilinen "cluster" anahtarı, metricClusterExpr); başka kaynakta yok.
func chClusterFilter(src metricSource, cluster string) (chstore.FilterExpr, bool) {
	if src.Name() != metricSourceCH {
		return chstore.FilterExpr{}, false
	}
	return chstore.FilterExpr{Key: "cluster", Op: "=", Values: []string{cluster}}, true
}

// serviceMetricREDPageScope — serviceMetricREDEnvScopeFor + cluster terimi.
// Cluster yoksa o yolun kendisi (bayt bayt); VM değilse nil.
func (s *Server) serviceMetricREDPageScope(ctx context.Context, src metricSource, service, env, cluster string, to time.Time, metric string) *httpEnvScope {
	cluster = strings.TrimSpace(cluster)
	if cluster == "" {
		return s.serviceMetricREDEnvScopeFor(ctx, src, env, to, metric)
	}
	r, ok := src.(httpEnvLabelReader)
	if !ok {
		return nil
	}
	if metric == "" {
		metric = httpEnvMetric
	}
	at := to.Truncate(time.Minute) // red-family ile aynı uç → aynı eşleme
	sc, err := s.resolveMetricEnvScopeMapped(ctx, r, metric, httpEnvScopeTerms(strings.TrimSpace(env), cluster),
		s.serviceClusterEnvs(ctx, service, cluster, at), at)
	if err != nil {
		sc = httpEnvScopeFailed(err)
	}
	return &sc
}

// metricScopeKeySuffix — SAF: kapsamın anahtar eki. Ortam zaten anahtarın
// içinde; cluster ve ortam/cluster etiket ayarı (lm) burada. Kapsamsız istekte
// "" → anahtar aynı.
func metricScopeKeySuffix(env, cluster, lm string) string {
	if env == "" && cluster == "" {
		return ""
	}
	return ":scope=" + fnvStr(cluster, lm)
}

// parseMetricCluster — ?cluster= (red-family ile aynı üst sınır).
func parseMetricCluster(raw string) (string, bool) {
	c := strings.TrimSpace(raw)
	return c, len(c) <= httpEnvScopeTermMax
}

// errScopedRead — kimlik okuması seri döndürdü, kapsam süzgeçli ikinci okuma düştü.
var errScopedRead = errors.New("ortam / cluster süzgeçli okuma başarısız")

// withPageScopeRate — kapsam süzgecini okumaya ekler. Kapsamda seri yoksa kimlik
// kapsamsız okumayla sınanır: kimlik tutuyorsa *empty = true ve yer tutucu seri
// döner (çağıran bağı doğru yazar, gövdeye boş liste koyar); tutmuyorsa boş.
// scopedFirst: bağ hazırsa önce kapsamlı okuma (olağan yol tek sorgu); keşifte
// önce kimlik (aday başına tek sorgu, tutana bir ek). Keşifte kimlik tuttu ama
// kapsamlı okuma düştüyse hata errScopedRead'dir: kimlik bilinir, bağı yazılır.
func withPageScopeRate(rate metricRateFn, sc metricPageScope, scopedFirst bool, empty *bool) metricRateFn {
	if len(sc.Filters) == 0 {
		return rate
	}
	return func(ctx context.Context, f chstore.MetricQueryFilter, mode string) ([]chstore.SpanMetricSeries, error) {
		g := f
		g.Filters = append(append([]chstore.FilterExpr(nil), f.Filters...), sc.Filters...)
		first, second := f, g
		if scopedFirst {
			first, second = g, f
		}
		ser, err := rate(ctx, first, mode)
		if err != nil || (len(ser) > 0) == scopedFirst {
			return ser, err
		}
		other, err := rate(ctx, second, mode)
		if err != nil {
			if !scopedFirst {
				err = fmt.Errorf("%w: %w", errScopedRead, err)
			}
			return nil, err
		}
		if !scopedFirst && len(other) > 0 {
			return other, nil
		}
		if scopedFirst && len(other) == 0 {
			return nil, nil // kimlik de tutmuyor: bağ bayat
		}
		*empty = true
		return []chstore.SpanMetricSeries{{GroupKey: []string{}, Points: []chstore.SpanMetricPoint{}}}, nil
	}
}

// putPageScope — SAF: kapsamı zarfa yazar (yalnız kapsam istenince).
func putPageScope(out map[string]any, sc metricPageScope, empty bool) {
	if sc.Env != nil {
		out["envScope"] = sc.Env
	}
	if empty {
		out["series"] = []chstore.SpanMetricSeries{}
		out["scopeEmpty"] = true
	}
}

// scopeNoun — SAF: notta hangi seçimden söz edildiği.
func scopeNoun(sc *httpEnvScope) string {
	if sc != nil {
		for _, t := range sc.Terms {
			if t.Role == vmetrics.RoleCluster {
				if len(sc.Terms) > 1 {
					return "env / cluster"
				}
				return "cluster"
			}
		}
	}
	return "env"
}
