package api

// ingest_counters_stats.go — /admin/stats'ın süreç-içi ingest sayaçları.
// api.go'dan taşındı (api.go büyümez: TestApiGoDoesNotGrow); tek ek
// server_logs sayaçları.

import (
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/otlp"
)

// fillIngestCounters augments the snapshot with the live in-process ingest
// data-loss counters. Kept out of GetSystemStats (CH-only) so chstore stays
// free of any otlp dependency. nil-guarded for api-only pods that don't run
// receivers (distributed mode).
func fillIngestCounters(st *chstore.SystemStats, ing *otlp.Ingester) {
	if ing == nil {
		return
	}
	if ing.Spans != nil {
		st.Drops.SpansQueueFull = ing.Spans.Dropped()
		st.Drops.SpansWriteFailed = ing.Spans.WriteFailed()
	}
	if ing.Logs != nil {
		st.Drops.LogsQueueFull = ing.Logs.Dropped()
		st.Drops.LogsWriteFailed = ing.Logs.WriteFailed()
	}
	if ing.Metrics != nil {
		st.Drops.MetricsQueueFull = ing.Metrics.Dropped()
		st.Drops.MetricsWriteFailed = ing.Metrics.WriteFailed()
	}
	// v0.8.282 — intentional ingest-pipeline drops per signal
	// (drop / sample rules). Read straight off the Ingester's
	// atomic counters, not the consumers.
	st.Drops.SpansPipeline = int64(ing.SpansDroppedByPipeline())
	st.Drops.LogsPipeline = int64(ing.LogsDroppedByPipeline())
	st.Drops.MetricsPipeline = int64(ing.MetricsDroppedByPipeline())
	// v0.8.328 — OTLP exemplar ingest totals (accepted vs dropped by
	// the require-trace-context gate), same Ingester-atomics pattern.
	st.Exemplars.Ingested = int64(ing.ExemplarsIngested())
	st.Exemplars.DroppedNoTrace = int64(ing.ExemplarsDroppedNoTrace())
	st.Exemplars.DroppedCapped = int64(ing.ExemplarsDroppedCapped())
	// v0.8.329 — span-link ingest totals (accepted vs dropped for an
	// empty/all-zero linked trace id), same pattern.
	st.SpanLinks.Ingested = int64(ing.SpanLinksIngested())
	st.SpanLinks.DroppedInvalid = int64(ing.SpanLinksDroppedInvalid())
	// server_logs — kuyruk/yazım kaybı ile zaman damgası sayaçları (sonuncular
	// kayıp değil: kayıt `logs` tablosuna gider). Yol hiç kullanılmadıysa
	// hepsi 0 ve JSON'da yok.
	sl := ing.ServerLogStats()
	st.Drops.ServerLogsQueueFull = sl.QueueFull
	st.Drops.ServerLogsWriteFailed = sl.WriteFailed
	st.Drops.ServerLogsTooOld = int64(sl.TooOld)
	st.Drops.ServerLogsFuture = int64(sl.Future)
}
