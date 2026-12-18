package api

// ml_source_series_throttle.go — CPU throttle dilim 3 (2026-12-18): Problem
// detayının throttle grafiği, MEVCUT uçtan (yeni rota yok):
//
//   GET /api/ml/source-series?detector=pod_cpu_throttle&id=<olay>&from=<ns>&to=<ns>
//
// to boş ya da 0 = Problem sürüyor (sunucu "şimdi"). Pod'lar ve cluster
// olayın KANITINDAN (dedektör entity modeliyle çözdü; ad eşlemesi yok),
// ifade ve kaynak dedektörünkü (ml.ThrottleChartRead: Remote Cluster,
// WorkerQuery). Pencere / adım / pod tavanı SAF (ml.ThrottleChartWindow,
// ml.ThrottleChartTop). Salt okunur (viewer görür); önbellek 30 s, anahtar
// tüm girdiler. Kaynak yok / okunamadı / boş → 200 + reasonCode (istemci
// "veri yok" der).

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/ml"
)

// mlThrottleSeriesKey — SAF; her girdi anahtarda (olay kimliği FNV ile).
func mlThrottleSeriesKey(id string, from, to time.Time, step int) string {
	return fmt.Sprintf("ml-source-series:throttle:v1:%s:from=%d:to=%d:s=%d", fnvStr(chstore.MLDetPodCPUThrottle, id), from.Unix(), to.Unix(), step)
}

func (s *Server) getMLThrottleSourceSeries(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id := strings.TrimSpace(q.Get("id"))
	if id == "" {
		writeJSONError(w, http.StatusBadRequest, "id zorunlu")
		return
	}
	from, to, step, ok := ml.ThrottleChartWindow(parseTime(q.Get("from")).UnixNano(), parseTime(q.Get("to")).UnixNano(), time.Now())
	if !ok {
		writeJSONError(w, http.StatusBadRequest, "from zorunlu ve to'dan önce olmalı")
		return
	}
	s.serveCached(w, r, mlThrottleSeriesKey(id, from, to, step), mlSourceSeriesTTL, func(ctx context.Context) (any, error) {
		out := mlSourceSeriesResponse{StepSec: step, Series: []chstore.SpanMetricSeries{}, Threshold: chstore.CPUThrottleRatio * 100}
		evs, err := s.store.ListMLEvents(ctx, chstore.MLEventsFilter{ID: id, Since: time.Now().Add(-mlEventTTLWindow), Limit: 1})
		if err != nil {
			return nil, err
		}
		if len(evs) == 0 {
			return withReason(out, ""), nil
		}
		tg, ok := ml.ThrottleChartTargetOf(evs[0])
		if !ok {
			return withReason(out, ""), nil
		}
		out.Query = ml.SourceQuery{Cluster: tg.ClusterName, Unit: "percent", Label: "CPU throttle", By: "pod"}
		cctx, cancel := context.WithTimeout(ctx, mlSourceSeriesTimeout)
		defer cancel()
		var th ml.ThanosQuerier
		if s.thanos != nil {
			th = ml.NewThanosQuerier(s.thanos)
		}
		rows, expr, err := ml.ThrottleChartRead(cctx, th, tg, from, to, step)
		out.Query.Expr = expr
		switch {
		case errors.Is(err, ml.ErrThrottleChartNoSource), errors.Is(err, ml.ErrThrottleChartNoCluster):
			return withReason(out, srcGapNoCluster), nil
		case err != nil:
			return withFailure(out, err), nil
		}
		out.Series, out.More = ml.ThrottleChartTop(rows, tg.Total)
		return withReason(out, ""), nil
	})
}
