package api

// anomaly_feed_routes.go — v0.10.2080: GET /api/anomalies/events gövdesi
// (rota kaydı api.go'da kalır; işleyici ve gövde burada).
//
// Değişen: liste eski olaylarla birlikte ML olaylarını da taşır
// (chstore.ListAnomalyFeed, kind "ml:<dedektör>"); ML'e taşınmış eski
// satır (legacyId) bir kez görünür. Servis sayfası ve Pod şeridi bu ucu
// okur. Ek maliyet: istek başına bir ml_events okuması (FINAL, last_seen
// WHERE, LIMIT, max_execution_time 5), 30 sn önbellekli. ES çağrısı yok.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// anomalyFeedCachePrefix — /api/anomalies/events anahtarı (api.go); ML
// kararı / ayarı yazımı düşürür (ml.go).
const anomalyFeedCachePrefix = "anomaly:events:"

// getAnomalyEvents — süren ve geçmiş anomaliler (GET ?since=&limit=&service=).
// 30 sn önbellek: kaydedici 60 sn'de bir yazar.
func (s *Server) getAnomalyEvents(w http.ResponseWriter, r *http.Request) {
	f, key := anomalyFeedQuery(r.URL.Query())
	s.serveCached(w, r, key, 30*time.Second, func(ctx context.Context) (any, error) {
		f := f
		f.SinceNs = time.Now().UnixNano() - f.SinceNs
		return s.buildAnomalyEvents(ctx, f)
	})
}

// anomalyFeedQuery — SAF: istek → süzgeç + önbellek anahtarı. Süzgecin SinceNs'i
// burada SÜREDİR ("şimdi"ye okuma anında bağlanır). v0.10.2721 — `service` SQL'de
// süzer: bütün servislerin ilk 200 olayından sonradan süzmek, 7 günlük aralıkta
// "anomali yok" yazdırıyordu. Pencere yalnız last_seen alt sınırıdır; FromNs / ToNs
// verilmez, aralıktan önce başlayıp süren anomali düşerdi.
func anomalyFeedQuery(q url.Values) (chstore.ListAnomalyEventsFilter, string) {
	since := parseDuration(q.Get("since"), 24*time.Hour)
	limit := parseInt(q.Get("limit"), 200)
	service := strings.TrimSpace(q.Get("service"))
	f := chstore.ListAnomalyEventsFilter{SinceNs: int64(since), Limit: limit}
	key := fmt.Sprintf("%sv3:since=%s:limit=%d", anomalyFeedCachePrefix, since, limit)
	if service != "" {
		f.Services = []string{service}
		key += ":svc=" + service
	}
	return f, key
}

func (s *Server) buildAnomalyEvents(ctx context.Context, f chstore.ListAnomalyEventsFilter) (any, error) {
	limit := f.Limit
	rows, err := s.store.ListAnomalyFeedStrict(ctx, f)
	fails := newReadFailures("anomaly-feed")
	if errors.Is(err, chstore.ErrAnomalyFeedPartial) {
		fails.note("ml", err) // eski satırlar döner, liste eksik
	} else if err != nil {
		return nil, err
	}
	// Servise süzülü istekte bütün servislerin sayımı okunmaz: sayaçlar listenin kendisidir.
	countLimit := len(rows) + 1
	var sqlActive, sqlCleared uint64
	if f.Services == nil {
		countLimit = limit
		// Soft-fail: sayım yoksa frontend sayfa-türevine düşer.
		if a, c, cErr := s.store.CountAnomalyEventsByStatus(ctx, f.SinceNs, 0); !fails.note("counts", cErr) {
			sqlActive, sqlCleared = a, c
		}
	}
	activeN, clearedN := feedStatusTotals(rows, countLimit, sqlActive, sqlCleared)
	// v0.10.1032 — zenginleştirme zinciri (cluster → deploy → kök neden
	// → karar) tekil okumayla ORTAK: anomaly_event_get.go. ML satırında kök
	// neden / eski karar bulunmaz, ML kararı okumada eklenmiştir.
	rows = enrichAnomalyEvents(ctx, s.store, rows)
	return fails.wrapMap(map[string]any{
		"items":        rows,
		"activeTotal":  activeN,
		"clearedTotal": clearedN,
		"truncated":    len(rows) >= limit,
	}), nil
}

// feedStatusTotals — SAF: zarfın durum sayaçları LİSTEYLE aynı kümeyi
// saysın. Liste kesilmediyse sayaçlar satırlardan (eski + ML, tekilleşmiş);
// kesildiyse eski tablonun SQL sayımı + listedeki ML satırları (kesik
// listede ML'in tam sayısı bilinmez; zarf truncated=true söyler).
func feedStatusTotals(rows []chstore.AnomalyEvent, limit int, sqlActive, sqlCleared uint64) (active, cleared uint64) {
	truncated := len(rows) >= limit
	for _, e := range rows {
		if truncated && !chstore.IsMLAnomalyKind(e.Kind) {
			continue
		}
		if e.Status == "active" {
			active++
		} else {
			cleared++
		}
	}
	if truncated {
		active += sqlActive
		cleared += sqlCleared
	}
	return active, cleared
}
