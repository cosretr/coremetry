package api

// Host inventory handlers (v0.8.449, Wave 3 / A4). Thin wrappers per
// the api.go-growth-minimal rule. Read-only; viewer via the global
// auth middleware; no audit. Window clamping lives in chstore
// (clampHostWindow) so every caller shares the ≤6h guard.

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func (s *Server) registerHostRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/hosts", s.getHosts)
	mux.HandleFunc("GET /api/hosts/detail", s.getHostDetail)
}

func (s *Server) getHosts(w http.ResponseWriter, r *http.Request) {
	s.notePageVisit(r, "hosts")
	from, to := parseFromTo(r, time.Hour)
	// v0.10.365 — metricSource seam: ClickHouse keeps its one-query SQL
	// path; VictoriaMetrics-primary installs assemble the same rows
	// through QueryMetric (hosts_metric.go). Backend name in the key —
	// the cross-poisoning class of v0.5.187.
	src, err := s.metricSourceFor(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	setHostSysNote(w, src)
	s.serveCached(w, r, hostsListKey(src, from, to), hostsListTTL, s.hostsListRead(src, from, to, r.URL.Query().Get("refresh") == "1"))
}

const hostsListTTL = 60 * time.Second

// hostsListKey / readHosts — listenin önbellek yuvası ve okuması; tür ucu
// (host_kinds.go) AYNI yuvayı okur, ikinci liste sorgusu açmaz.
// "v2": gövde dizi değil HostList (hosts_list.go); eski sürümün yuvası okunmaz.
func hostsListKey(src metricSource, from, to time.Time) string {
	return "hosts:v2:" + src.Name() + ":" + cacheBucket(from, to)
}

func (s *Server) readHosts(ctx context.Context, src metricSource, from, to time.Time) (*HostList, error) {
	var (
		rows []chstore.HostRow
		gaps []string
		err  error
	)
	if src.Name() == metricSourceCH {
		var cut bool
		if rows, cut, err = s.store.GetHosts(ctx, from, to); cut {
			gaps = []string{hostsGapSeries}
		}
	} else {
		rows, gaps, err = buildHostsMetric(ctx, src, from, to)
	}
	if err != nil {
		return nil, err
	}
	if s.store != nil {
		markBatchHosts(rows, s.store.AnomalySensitivity().IsBatchService)
	}
	return newHostList(rows, gaps, hostsMetricRowCap, func() *hostKeep { return s.hostsToKeep(ctx, src, from, to) }), nil
}

func (s *Server) getHostDetail(w http.ResponseWriter, r *http.Request) {
	host := r.URL.Query().Get("host")
	if host == "" {
		http.Error(w, `{"error":"host required"}`, http.StatusBadRequest)
		return
	}
	from, to := parseFromTo(r, time.Hour)
	src, err := s.metricSourceFor(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	key := fmt.Sprintf("hosts-detail:%s:%s:%s", src.Name(), host, cacheBucket(from, to))
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		if src.Name() == metricSourceCH {
			return s.store.GetHostDetail(ctx, host, from, to)
		}
		return buildHostDetailMetric(ctx, src, host, from, to)
	})
}
