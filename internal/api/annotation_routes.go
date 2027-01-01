package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// annotation_routes.go — annotation şeridinin birleşik olay ucu (v0.9.394,
// Faz C-2 Ş1; mockup 52b05851 operatör onaylı). api.go büyütülmez kısıtı:
// route'lar burada, api.go tek satır registerAnnotationRoutes çağırır.
//
// GET /api/annotations?service=&from=&to=
// → {items: [{ts, kind, title, service, targetType, targetId, link}],
//    truncated, changesPending, changesFailed}
// kind: deploy | rollout | alert_fired | alert_resolved | anomaly | event
//
// Bugüne dek her chart kendi marker fetch'ini yapıyordu (EventMarkers tile
// başına /api/operator-events!); şerit sayfa başına TEK bounded çağrı ister.
// Beş kaynak paralel goroutine'de, her biri BEST-EFFORT (bundle sözleşmesi:
// tek kaynak hatası şeridi düşürmez, eksik kaynak items'a girmez).
// Değişiklik kaynakları (deploy + rollout) eksikse yanıt bunu söyler
// (2026-12-31): changesPending = deploy ya da rollout okuması arka planda sürüyor, birazdan
// yeniden sorulmalı; changesFailed = biri okunamadı.

// AnnotationItem — şeridin tek olay modeli (beş marker mekanizmasının
// hedef birleşimi; Ş3 emeklilikleri bunun üstüne).
type AnnotationItem struct {
	TS         int64  `json:"ts"` // unix ns
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	Service    string `json:"service,omitempty"`
	TargetType string `json:"targetType,omitempty"` // problem | anomaly | event | rollout
	TargetID   string `json:"targetId,omitempty"`
	Link       string `json:"link,omitempty"`
	// Version (v0.10.2721) — deploy / rollout satırının getirdiği sürüm; grafik
	// aynı sürümü tek işaretle çizer. Yeniden başlatmada (sürüm değişmedi) boş.
	Version string `json:"version,omitempty"`
}

const annotationCap = 500

// changesGrace — deploy / rollout okuması bu kadar beklenir: hazır özetten okunan
// liste ilk yanıtta gelir, ham taramaya düşen okuma sayfayı tutmaz.
const changesGrace = 1500 * time.Millisecond

// v0.10.247 — kayıt route_registry.go defteri üzerinden (api.go satırı kaldırıldı).
func init() {
	registerRoutesExtra("annotation", func(s *Server, mux *http.ServeMux) { registerAnnotationRoutes(mux, s) })
}

func registerAnnotationRoutes(mux *http.ServeMux, s *Server) {
	mux.HandleFunc("GET /api/annotations", s.getAnnotations)
}

func (s *Server) getAnnotations(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	service := strings.TrimSpace(q.Get("service"))
	from := parseTime(q.Get("from"))
	to := parseTime(q.Get("to"))
	if from.IsZero() || to.IsZero() {
		to = time.Now()
		from = to.Add(-1 * time.Hour)
	}

	// v0.10.984 — rollout kaynağı anahtarda (source=v2: rollout_events satırları).
	// partial=1: çağıran changesPending görünce yeniden sorar; hazır satırlar
	// beklemeden döner. Sormayan çağıranlar rollout okumasını sonuna dek bekler.
	partial := q.Get("partial") == "1"
	rolloutWait := deployFillBudget
	if partial {
		rolloutWait = changesGrace
	}
	key := fmt.Sprintf("annotations:v2:svc=%s:src=%s:w=%s:p=%t", service, s.serviceRolloutsSrc(), cacheBucket(from, to), partial)
	s.serveCached(w, r, key, 30*time.Second, func(ctx context.Context) (any, error) {
		type src struct {
			items           []AnnotationItem
			pending, failed bool
		}
		fails := newReadFailures("annotations")
		results := make([]src, 4)
		done := make(chan int, 4)

		// (a) deploys + rollouts — mevcut okumalar.
		go func() {
			retry := q.Get("refresh") == "1"
			var deps []chstore.Deploy
			var dst deploysState
			dep := make(chan struct{})
			go func() {
				defer close(dep)
				deps, dst = s.serviceDeploysWithState(ctx, service, from, to, retry, changesGrace)
			}()
			res, rst := s.serviceRolloutsWithState(ctx, service, from, to, retry, rolloutWait)
			<-dep
			results[0] = src{
				items:   changeAnnotations(service, deps, res),
				pending: dst == deploysPending || rst == deploysPending,
				failed:  dst == deploysFailed || rst == deploysFailed,
			}
			done <- 0
		}()

		// (b) alarm tetik/çözülme — yeni pencere okuması (çözülmüşler dahil).
		go func() {
			var its []AnnotationItem
			if probs, err := s.store.ListProblemWindowEvents(ctx, service, from, to); !fails.note("problems", err) {
				for _, p := range probs {
					title := p.RuleName
					if title == "" {
						title = p.ID
					}
					if p.StartedAt >= from.UnixNano() && p.StartedAt < to.UnixNano() {
						its = append(its, AnnotationItem{
							TS: p.StartedAt, Kind: "alert_fired", Service: p.Service,
							Title:      "🔥 " + p.Severity + " · " + title,
							TargetType: "problem", TargetID: p.ID,
						})
					}
					if p.ResolvedAt != nil && *p.ResolvedAt >= from.UnixNano() && *p.ResolvedAt < to.UnixNano() {
						its = append(its, AnnotationItem{
							TS: *p.ResolvedAt, Kind: "alert_resolved", Service: p.Service,
							Title:      "çözüldü · " + title,
							TargetType: "problem", TargetID: p.ID,
						})
					}
				}
			}
			results[1] = src{items: its}
			done <- 1
		}()

		// (c) anomaliler — yeni started_at pencere sorgusu.
		go func() {
			var its []AnnotationItem
			f := chstore.ListAnomalyEventsFilter{
				FromNs: from.UnixNano(), ToNs: to.UnixNano(),
				SinceNs: 1, // last_seen alt sınırını fiilen kapat (pencere started_at'te)
				Limit:   annotationCap,
			}
			if service != "" {
				f.Services = []string{service}
			}
			// v0.10.2081 — ML olayları da (chstore.ListAnomalyFeed).
			evs, err := s.store.ListAnomalyFeedStrict(ctx, f)
			if !fails.note("anomalies", err) || errors.Is(err, chstore.ErrAnomalyFeedPartial) {
				for _, e := range evs {
					its = append(its, anomalyAnnotation(e))
				}
			}
			results[2] = src{items: its}
			done <- 2
		}()

		// (d) operatör olayları — service kapsamlı + global ("" service'li)
		// birlikte; ListEvents Service filtresi exact olduğundan Go süzer.
		go func() {
			var its []AnnotationItem
			if evs, err := s.store.ListEvents(ctx, chstore.EventFilter{
				From: from, To: to, Limit: annotationCap,
			}); !fails.note("events", err) {
				for _, e := range evs {
					if service != "" && e.Service != "" && e.Service != service {
						continue
					}
					its = append(its, AnnotationItem{
						TS: e.Time, Kind: "event", Service: e.Service,
						Title: "◇ " + e.Label, TargetType: "event",
						TargetID: e.ID, Link: e.Link,
					})
				}
			}
			results[3] = src{items: its}
			done <- 3
		}()

		for i := 0; i < 4; i++ {
			<-done
		}
		items := []AnnotationItem{}
		for _, r := range results {
			items = append(items, r.items...)
		}
		sort.Slice(items, func(i, j int) bool { return items[i].TS < items[j].TS })
		truncated := false
		if len(items) > annotationCap {
			items = items[:annotationCap]
			truncated = true
		}
		return annotationsBody(items, truncated, results[0].pending, results[0].failed, fails.list()), nil
	})
}

// annotationsBody — SAF: yanıt gövdesi. Deploy okuması sürerken önbelleğe
// yazılmaz: yoksa sonraki istek 30 sn boyunca deploysuz yanıtı alırdı. Hatalı
// yanıt yazılır (ağır rollout sorgusu her istekte yinelenmesin); refresh=1 aşar.
//
// unread — okunamayan öteki kaynaklar: "problems" | "anomalies" | "events".
func annotationsBody(items []AnnotationItem, truncated, pending, failed bool, unread []string) any {
	body := map[string]any{"items": items, "truncated": truncated}
	if failed {
		body["changesFailed"] = true
	}
	if len(unread) > 0 {
		body["failed"] = unread
	}
	if pending {
		body["changesPending"] = true
		return uncacheable(body)
	}
	return body
}

// changeAnnotations — SAF: deploy + rollout satırları (res nil olabilir).
func changeAnnotations(service string, deps []chstore.Deploy, res *chstore.RolloutsResult) []AnnotationItem {
	var its []AnnotationItem
	for _, d := range deps {
		its = append(its, AnnotationItem{
			TS: d.TimeUnixNs, Kind: "deploy", Service: service,
			Title: "deploy " + d.Version, TargetType: "rollout", Version: d.Version,
		})
	}
	if res != nil {
		for _, ro := range res.Rollouts {
			its = append(its, rolloutAnnotation(ro, service))
		}
	}
	return its
}

// anomalyAnnotation — SAF (v0.10.2081): anomali olayı → şerit öğesi. ML
// olayı (kind "ml:<dedektör>") eski olay sayfasına çözülmez; hedefi ML olay
// sayfası (event bağlantısı, FE AnnotationLane mevcut dalı).
func anomalyAnnotation(e chstore.AnomalyEvent) AnnotationItem {
	it := AnnotationItem{TS: e.StartedAt, Kind: "anomaly", Service: e.Service,
		Title: "◈ " + e.Kind + ": " + e.Pattern, TargetType: "anomaly", TargetID: e.ID}
	if chstore.IsMLAnomalyKind(e.Kind) {
		it.TargetType, it.TargetID, it.Link = "event", "", "/anomalies/ml/"+url.PathEscape(e.ID)
	}
	return it
}

// rolloutAnnotation — SAF (v0.10.2721 ayrıldı): rollout → şerit öğesi.
func rolloutAnnotation(ro chstore.Rollout, service string) AnnotationItem {
	title := fmt.Sprintf("rollout ↻ %d pod", ro.PodsRemoved)
	if ro.Source == "ksm" { // v0.10.984 — KSM satırı emekli pod saymaz: iş yükü + durum
		title = "rollout ↻ " + ro.Workload + " · " + ro.Status
	}
	if ro.VersionAfter != "" {
		title += " · " + ro.VersionAfter
	}
	it := AnnotationItem{TS: ro.TimeUnixNs, Kind: "rollout", Service: service, Title: title, TargetType: "rollout"}
	if ro.Kind != "restart" {
		it.Version = ro.VersionAfter
	}
	return it
}
