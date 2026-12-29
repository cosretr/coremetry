package api

// rollout_detail.go — v0.10.203 (ROLLOUTS Faz 4b; audit §4.2, §9).
//
//	GET /api/rollout/detail?cluster=&namespace=&workload=&revision=&startedAt=<ms>
//
// Satır çekmecesi: rollout satırı + revizyonun servisleri (MV'nin
// service_name boyutu) + servis başına health verdict ve önce/sonra RED +
// deploy'dan beri açık problem / aktif anomali / yeni exception —
// deployment_report.go'nun KORUNAN çekirdeği (redComparisonPlan [v0.10.1028;
// eski adı redComparisonWindow] / redStatsFor / scoreHealth /
// filterOpenProblemsSince) tek rollout'a
// daraltılmış hâliyle (audit §4.2 "korunacak parça"). Rapor sayfasının
// "açık problemi olan servis" GİRİŞ KAPISI burada YOK: çekmece rollout'un
// TÜM servislerini gösterir (temiz servis "temiz" diye görünür — boş
// sayfa değil). Rol kapısı yok (rapor da açıktı; viewer okur).
// serveCached 30 s; pencereler now'a çapalı → anahtar 30 s zaman kovası
// taşır (yoksa aynı anahtar sonsuza dek ilk cevabı servis ederdi).
//
// v0.10.984 (Rollouts v2 P2.3): source="v2" iken 6 parçalı anahtar
// (&kind=&incarnationAt=<ms>&generation=) rollout_events satırını açar;
// servisler iş yükü düzeyinde çözülür (v2 revizyonu STS/DS'de MV
// revizyonuyla eşleşmez — rollout_services.go). 5 parçalı eski bağlantı
// her iki kaynakta da workload_rollouts'tan açılır (karar 14).

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/rollout"
)

// RolloutDetail — çekmece yükü. Since/Generated NANOSANİYE (rollout.startedAt
// ms'tir — RolloutRow.MarshalJSON); FE karşılaştırma penceresi için okur.
type RolloutDetail struct {
	Rollout   chstore.RolloutRow     `json:"rollout"`
	Services  []ServiceReportSection `json:"services"`
	Since     int64                  `json:"since"`       // ns (started_at)
	Generated int64                  `json:"generatedAt"` // ns
	// Note — servis çözümü/karşılaştırma sınırlamaları (registry kaydı yok,
	// pencere kelepçesi, liste kesildi) — çekmece boşken NEDENİ söyler.
	Note    string          `json:"note,omitempty"`
	NoteMsg *chstore.StdMsg `json:"noteMsg,omitempty"` // server_text.go
}

func (s *Server) getRolloutDetail(w http.ResponseWriter, r *http.Request) {
	if !s.rolloutEnabled(w) {
		return
	}
	q := r.URL.Query()
	src := s.rolloutSource()
	if v2id, present, perr := parseRolloutV2ID(q); present && src == rollout.SourceV2 {
		if perr != nil {
			writeJSONError(w, http.StatusBadRequest, perr.Error())
			return
		}
		s.getRolloutDetailV2(w, r, v2id)
		return
	}
	id := chstore.RolloutID{
		ClusterID: strings.TrimSpace(q.Get("cluster")),
		Namespace: strings.TrimSpace(q.Get("namespace")),
		Workload:  strings.TrimSpace(q.Get("workload")),
		Revision:  strings.TrimSpace(q.Get("revision")),
	}
	ms, _ := strconv.ParseInt(q.Get("startedAt"), 10, 64)
	if id.ClusterID == "" || id.Workload == "" || id.Revision == "" || ms <= 0 {
		writeJSONError(w, http.StatusBadRequest, "cluster, workload, revision ve startedAt (ms) zorunlu")
		return
	}
	id.StartedAt = time.UnixMilli(ms).UTC()
	// Ad-formu ?cluster= da çalışsın ve anahtar tek biçime otursun (getRollout emsali).
	c, haveCluster := s.resolveCluster(id.ClusterID)
	if haveCluster {
		id.ClusterID = c.EffectiveID()
	}
	key := rolloutDetailKey(src, id, time.Now())
	s.serveCached(w, r, key, 30*time.Second, func(ctx context.Context) (any, error) {
		row, err := rolloutReaderOf(s).RolloutByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if row == nil {
			return nil, errNotFound
		}
		if !haveCluster {
			// Satır registry kimliği taşır, MV span DEĞERİ taşır: kayıt yoksa
			// (silinmiş/kapalı cluster) çeviri imkânsız — MV'yi suçlamadan söyle.
			return rolloutDetailNoCluster(*row), nil
		}
		// -1 sa: önceki revizyonla örtüşen kovalar da servis boyutunu taşır.
		svcs, capped, err := s.store.RolloutServices(ctx, c.SpanClusterKeys(), id.Namespace, id.Workload, id.Revision, id.StartedAt.Add(-time.Hour))
		if err != nil {
			return nil, err
		}
		det, err := s.buildRolloutDetail(ctx, *row, svcs)
		if err != nil {
			return nil, err
		}
		if capped {
			det.Note = appendDetailNote(det.Note, "servis listesi kesildi (ilk 20)")
		}
		det.NoteMsg = serverTextMsg(det.Note)
		return det, nil
	})
}

// rolloutDetailNoCluster — satır registry kimliği taşır, MV span DEĞERİ:
// kayıt yoksa (silinmiş/kapalı cluster) çeviri imkânsız.
func rolloutDetailNoCluster(row chstore.RolloutRow) *RolloutDetail {
	const note = "cluster kaydı registry'de yok ya da kapalı — servisler çözülemez (Settings → Remote Clusters)"
	return &RolloutDetail{Rollout: row, Services: []ServiceReportSection{},
		Since: row.StartedAt.UnixNano(), Generated: time.Now().UnixNano(),
		Note: note, NoteMsg: serverTextMsg(note)}
}

// getRolloutDetailV2 — v0.10.984 — rollout_events satırının çekmecesi.
func (s *Server) getRolloutDetailV2(w http.ResponseWriter, r *http.Request, id chstore.RolloutV2ID) {
	c, haveCluster := s.resolveCluster(id.ClusterID)
	if haveCluster {
		id.ClusterID = c.EffectiveID()
	}
	s.serveCached(w, r, rolloutV2DetailKey(id, time.Now()), 30*time.Second, func(ctx context.Context) (any, error) {
		row, err := rolloutReaderOf(s).RolloutV2ByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if row == nil {
			return nil, errNotFound
		}
		s.attachRolloutOriginOne(ctx, row) // v0.10.1445 — çekmecenin "origin" satırı
		if !haveCluster {
			return rolloutDetailNoCluster(*row), nil
		}
		svcs, capped, err := s.rolloutV2Services(ctx, c.EffectiveID(), *row)
		if err != nil {
			return nil, err
		}
		det, err := s.buildRolloutDetail(ctx, *row, svcs)
		if err != nil {
			return nil, err
		}
		if capped {
			det.Note = appendDetailNote(det.Note, "servis listesi kesildi (ilk 20)")
		}
		det.NoteMsg = serverTextMsg(det.Note)
		return det, nil
	})
}

func appendDetailNote(cur, add string) string {
	if cur == "" {
		return add
	}
	return cur + "; " + add
}

// rolloutCmpMax — karşılaştırma penceresi kelepçesi: 30 günlük eski satıra
// tıklamak 60 günlük tDigest taraması olmasın; deploy etkisi ilk saatlerde
// görünür.
const rolloutCmpMax = 6 * time.Hour

// rolloutCompareEnd — after okumasının üst ucu (ns) ve kelepçelendi mi. SAF
// (v0.10.1028: satır içinden çıkarıldı ki düz-yük testi çağıranın gerçek
// kelepçesini koşabilsin — prior_window_sites_test.go).
func rolloutCompareEnd(sinceNs, nowNs int64) (int64, bool) {
	if time.Duration(nowNs-sinceNs) > rolloutCmpMax {
		return sinceNs + int64(rolloutCmpMax), true
	}
	return nowNs, false
}

// buildRolloutDetail — deployment_report çekirdeğinin tek-rollout daraltması.
func (s *Server) buildRolloutDetail(ctx context.Context, row chstore.RolloutRow, svcs []string) (*RolloutDetail, error) {
	sinceNs := row.StartedAt.UnixNano()
	nowNs := time.Now().UnixNano()
	inSet := map[string]bool{}
	for _, v := range svcs {
		inSet[v] = true
	}
	det := &RolloutDetail{Rollout: row, Services: []ServiceReportSection{}, Since: sinceNs, Generated: nowNs}
	if len(svcs) == 0 {
		return det, nil
	}
	snapshot, err := s.store.OpenProblemsSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	// Önce DARALT sonra zenginleştir: enrich CH işi problem sayısıyla orantılı
	// (filonun tamamını zenginleştirip atmak israftı — inceleme).
	// v0.10.1054 — deploy raporuyla AYNI seçim (problemsSinceDeploy): satır
	// gizlenmez; kaynak olayı rollout'tan önce de düzenli görülen terfi
	// Problem'i "yinelenen" işaretli (PredatesDeploy).
	probs := problemsSinceDeploy(snapshot.All(), sinceNs, func(svc string) bool { return inSet[svc] }, func(ps []chstore.Problem) []chstore.Problem {
		return s.enrichProblemsForRead(ctx, ps)
	})
	probsBySvc := map[string][]chstore.Problem{}
	for _, p := range probs {
		probsBySvc[p.Service] = append(probsBySvc[p.Service], p)
	}
	// Services SQL'de daraltır (filter-after-LIMIT sınıfı — v0.9.353 dersi).
	allAnomalies, err := s.store.ListAnomalyFeed(ctx, chstore.ListAnomalyEventsFilter{SinceNs: sinceNs, Services: svcs, ActiveOnly: true, Limit: 2000}) // v0.10.2082 — ML olayları da
	if err != nil {
		return nil, err
	}
	// v0.10.1049 — deploy raporuyla AYNI seçim (anomaliesSinceDeploy): satır
	// gizlenmez; rollout'tan önce de düzenli görülen olay "yinelenen" işaretli.
	anomBySvc := anomaliesSinceDeploy(allAnomalies, sinceNs, func(svc string) bool { return inSet[svc] })
	allErrors, err := s.store.ListExceptionGroups(ctx, chstore.ExceptionGroupFilter{State: "open", Services: svcs, Limit: 500})
	if err != nil {
		return nil, err
	}
	errsBySvc := map[string][]chstore.ExceptionGroup{}
	for _, e := range allErrors {
		if e.FirstSeen >= sinceNs && inSet[e.Service] {
			errsBySvc[e.Service] = append(errsBySvc[e.Service], e)
		}
	}
	endNs, clamped := rolloutCompareEnd(sinceNs, nowNs)
	if clamped {
		det.Note = appendDetailNote(det.Note, "karşılaştırma penceresi: deploy sonrası ilk 6 sa")
	}
	// v0.10.1028 — pencereler VE throughput paydaları deploy raporuyla ortak
	// plandan (redComparisonPlan). Before artık after'ın ilk kovasının önündeki
	// N tam kova; payda her tarafın gerçekten kapsadığı süre. Eski `beforeTo −
	// beforeFrom` / `afterTo − afterFrom` paydaları bu pencerelerle her
	// rollout'tan sonra sahte bir throughput sıçraması basardı.
	plan := redComparisonPlan(sinceNs, endNs, nowNs)
	beforeRows, err := s.store.GetServicesAggFilteredIn(ctx, plan.BeforeFrom, plan.BeforeTo, "", svcs, "", "", 0, 0)
	if err != nil {
		return nil, err
	}
	afterRows, err := s.store.GetServicesAggFilteredIn(ctx, plan.AfterFrom, plan.AfterTo, "", svcs, "", "", 0, 0)
	if err != nil {
		return nil, err
	}
	beforeBySvc := map[string]chstore.ServiceSummary{}
	for _, sv := range beforeRows {
		beforeBySvc[sv.Name] = sv
	}
	afterBySvc := map[string]chstore.ServiceSummary{}
	for _, sv := range afterRows {
		afterBySvc[sv.Name] = sv
	}
	openCounts, err := s.openProblemCountsCached(ctx)
	if err != nil {
		return nil, err
	}
	for _, svc := range svcs {
		afterSv, hasAfter := afterBySvc[svc]
		health, _ := scoreHealth(&afterSv, openCounts[svc])
		if !hasAfter || afterSv.SpanCount == 0 {
			// Deploy'dan sonra hiç span YOK: en alarme edici sonuç "green"
			// görünmesin — '' → FE 'n/a' + '—' değerler.
			health = ""
		}
		det.Services = append(det.Services, ServiceReportSection{
			Service:   svc,
			Health:    health,
			Before:    redStatsFor(beforeBySvc[svc], plan.BeforeSec),
			After:     redStatsFor(afterSv, plan.AfterSec),
			Problems:  nonNilSlice(probsBySvc[svc]),
			Anomalies: nonNilSlice(anomBySvc[svc]),
			NewErrors: nonNilSlice(errsBySvc[svc]),
		})
	}
	return det, nil
}
