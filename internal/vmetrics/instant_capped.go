package vmetrics

// instant_capped.go — tam gelen ya da hata veren anlık sorgu (Problem motoru
// v2, docs/anomaly/problem-motoru-v2.md §8b). QueryPromQLInstant cevabı 1.000
// seride keser ve bunu hata saymaz: servis × le okuması sessizce ilk servislerle
// sınırlı kalırdı. Burada tavanı çağıran verir.

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/promapi"
)

// QueryPromQLInstantCapped — sorgu `at` anında, OLDUĞU GİBİ; seri başına en çok
// bir nokta (sonlu olmayan değer noktasız satırdır). maxSeries'ten çok seri →
// promapi.ErrTooLarge (8 MiB gövde sınırıyla aynı sentinel: ikisinin de çaresi
// sorguyu bölmek); kısmi cevap → ErrPartial. İkisinde de satır dönmez.
func (s *Service) QueryPromQLInstantCapped(ctx context.Context, query string, at time.Time, maxSeries int) ([]chstore.SpanMetricSeries, error) {
	cfg, err := s.ready()
	if err != nil {
		return nil, err
	}
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, fmt.Errorf("query is required")
	}
	if maxSeries <= 0 {
		maxSeries = promapi.MaxSeriesParsed
	}
	if at.IsZero() {
		at = time.Now()
	}
	req := s.requestCtx(ctx, "/api/v1/query", url.Values{"query": {q}, "time": {promTime(at)}}, cfg)
	req.MaxSeries = maxSeries
	res, err := promapi.QuerySeriesMeta(ctx, req)
	if err != nil {
		return nil, err
	}
	recordResult(ctx, ResultRecord{Kind: ResultInstant, Query: q, Total: res.Total, Truncated: res.Truncated, Partial: res.IsPartial})
	// promapi tavanı 1.000'in altına inmez; çağıranınki daha küçükse de geçerlidir.
	if res.Truncated || res.Total > maxSeries {
		return nil, promapi.TooManySeries(req.Label, maxSeries)
	}
	if res.IsPartial {
		return nil, fmt.Errorf("%s: %w", req.Label, ErrPartial)
	}
	out := make([]chstore.SpanMetricSeries, 0, len(res.Series))
	for _, sr := range res.Series {
		row := chstore.SpanMetricSeries{GroupKey: labelSetGroupKey(sr.Metric)}
		if _, v, ok := promapi.Sample(sr.Value); ok {
			row.Points = []chstore.SpanMetricPoint{{Time: at.UnixNano(), Value: v}}
		}
		out = append(out, row)
	}
	return out, nil
}
