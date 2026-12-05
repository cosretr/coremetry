package chstore

// deploy_image_tag.go — v0.10.2564 (operatör kuralı): bir servisin / deploy'un
// sürümü HER ZAMAN konteyner imaj tag'idir.
//
// Tek çözücü: resolveDeploys. Her deploy okuyan huni (banner, /deploys
// penceresi, servis marker'ları, Problem / anomali zenginleştirmesi, kıyas
// ve bağımlılık araçları) span çıkarımını, rollout_events imaj
// değişimlerini ve events(kind='deploy') kayıtlarını BURADAN geçirir:
//
//  1. Sürüm = span'in imaj tag'i (service_version_5m.image_tag / ham
//     effectiveVersionExpr); span'de yoksa servisin iş yüklerinin
//     (entity serves kenarı — ad eşleşmesi YOK) rollout_events imajı.
//  2. Deploy = span tag değişimi ∪ iş yükü rollout'unda imaj değişimi ∪
//     deploy olayı. Aynı deploy iki kaynaktan görülürse (aynı servis, aynı
//     yeni tag, deployDedupWindow içinde) TEK satır.
//  3. Tag'i HİÇBİR kaynaktan bilinmeyen servis: service.version değişimi
//     yalnız tetikleyicidir — sürümsüz deploy (Version ""). service.version
//     dizgisi hiçbir yüzeye çıkmaz.
//  4. Deploy olayının etiketi sürüm değildir: olay bir span / rollout
//     görüşmesiyle eşleşirse onun tag'ini alır, yoksa sürümsüzdür.

import (
	"context"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/rollout"
)

// deployDedupWindow — iki kaynaktan gelen görüşmenin AYNI deploy sayıldığı
// en büyük zaman farkı (KSM rollout başlangıcı ile ilk span arası dakikalar;
// yavaş trafikli serviste daha uzun).
const deployDedupWindow = 30 * time.Minute

// imageHistoryLookback — pencereden önce bakılan rollout geçmişi: tag
// bilgisinin VARLIĞI (madde 3) için; rollout_workload_state ayrıca okunur.
const imageHistoryLookback = 7 * 24 * time.Hour

// deployRow — span çıkarımının satırı (MV ya da ham spans): tespit anahtarı
// (deployKeyExpr, GÖSTERİLMEZ) + o anahtarın imaj tag'i ("" = bilinmiyor).
type deployRow struct {
	Service string
	Key     string
	Tag     string
	Ns      int64
	Spans   uint64
}

// deployEvent — events(kind='deploy') satırı. Label pipeline'ın bildirdiği
// sürümdür (v0.10.1582 operatör kararı: "event Label'ı olduğu gibi
// versiyondur"); imaj tag'i BİLİNEN görüşmede tag gösterilir, tag yoksa etiket.
type deployEvent struct {
	Service string
	Label   string
	Ns      int64
}

// imageChange — bir iş yükü rollout'unun servise düşen imaj geçişi.
type imageChange struct {
	At      int64 // started_at, unix ns
	Tag     string
	PrevTag string
}

// deploy — önceki tag biliniyor ve yeni tag'den farklı.
func (c imageChange) deploy() bool {
	return c.Tag != "" && c.PrevTag != "" && c.Tag != c.PrevTag
}

// serviceImages — servisin Kubernetes'ten bilinen imaj gerçeği.
type serviceImages struct {
	Known   bool          // en az bir iş yükünün imajı biliniyor
	Changes []imageChange // At'e göre artan
}

// ── service_version_5m.image_tag okuması ─────────────────────────────

// svTagSel — MV okumalarında tag kolonunun yer tutucusu; svTagSQL çözer.
const svTagSel = "__SV_IMAGE_TAG__"

// svTagSQL — yer tutucuyu kolonun durumuna göre çözer: göç inmediyse ”
// (kolonsuz MV'de sorgu düşmesin, okuma sürümsüz döner).
func (s *Store) svTagSQL(sql string) string {
	return svTagSQLFor(sql, s.svImageTagReady.Load())
}

// svTagSQLFor — SAF.
func svTagSQLFor(sql string, ready bool) string {
	if ready {
		return strings.ReplaceAll(sql, svTagSel, "max(image_tag)")
	}
	return strings.ReplaceAll(sql, svTagSel, "''")
}

// ── saf çekirdek ────────────────────────────────────────────────────

// rolloutImageChange — SAF: rollout_events satırının birincil imaj çifti
// (sidecar'ı eleyen rollout.PrimaryImagePair) → tag geçişi.
func rolloutImageChange(images, prevImages []string, workload string, at int64) imageChange {
	cur, prev := rollout.PrimaryImagePair(images, prevImages, workload)
	_, tag := rollout.SplitImageRef(cur)
	_, ptag := rollout.SplitImageRef(prev)
	if IsPlaceholderTag(tag) {
		tag = ""
	}
	if IsPlaceholderTag(ptag) {
		ptag = ""
	}
	return imageChange{At: at, Tag: tag, PrevTag: ptag}
}

// IsPlaceholderTag — placeholderVersionList'in Go tarafı (boş, SNAPSHOT,
// latest…); placeholderVersions ile aynı küme.
func IsPlaceholderTag(v string) bool {
	v = strings.TrimSpace(v)
	return placeholderVersions[v] || strings.Contains(strings.ToUpper(v), "SNAPSHOT")
}

func absNs(d int64) int64 {
	if d < 0 {
		return -d
	}
	return d
}

// buildDeploys — SAF: üç kaynağın birleşimi (dosya başı kuralları). Sonuç
// zamana göre ARTAN. from/to rollout görüşmelerinin penceresi (unix ns).
func buildDeploys(rows []deployRow, events []deployEvent, imgs map[string]*serviceImages, from, to int64) []RecentDeployEntry {
	win := int64(deployDedupWindow)
	tagKnown := map[string]bool{}
	for svc, im := range imgs {
		if im != nil && im.Known {
			tagKnown[svc] = true
		}
	}
	for _, r := range rows {
		if r.Tag != "" {
			tagKnown[r.Service] = true
		}
	}
	var out []RecentDeployEntry
	// add — aynı servis + aynı sürüm (sürümsüz dahil) pencere içinde varsa
	// yenisi düşer; varolanın zamanı ikisinin erkenidir YALNIZ ikisi de
	// rollout ise (çok cluster'lı kademeli çıkış). Span görüşmesinin zamanı
	// korunur (grafik marker'ı ilk span'e oturur, eski davranış).
	add := func(e RecentDeployEntry) {
		for i := range out {
			o := &out[i]
			if o.Service == e.Service && o.Version == e.Version && absNs(o.FirstSeenNs-e.FirstSeenNs) <= win {
				if o.Source == "rollout" && e.Source == "rollout" && e.FirstSeenNs < o.FirstSeenNs {
					o.FirstSeenNs = e.FirstSeenNs
				}
				if o.Source == "rollout" && e.Source == "" {
					// span görüşmesi rollout'un yerini alır (span sayısı + ilk span zamanı)
					*o = e
				}
				return
			}
		}
		out = append(out, e)
	}
	sorted := append([]deployRow(nil), rows...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Ns < sorted[j].Ns })
	for _, r := range sorted {
		if r.Tag == "" && tagKnown[r.Service] {
			// tag biliniyor: service.version değişimi deploy değildir
			// (eski MV satırları da buraya düşer; rollout görüşmesi kapsar).
			continue
		}
		add(RecentDeployEntry{Service: r.Service, Version: r.Tag, FirstSeenNs: r.Ns, SpanCount: r.Spans})
	}
	svcs := make([]string, 0, len(imgs))
	for svc := range imgs {
		svcs = append(svcs, svc)
	}
	sort.Strings(svcs)
	for _, svc := range svcs {
		im := imgs[svc]
		if im == nil {
			continue
		}
		for _, c := range im.Changes {
			if !c.deploy() || c.At < from || c.At > to {
				continue
			}
			add(RecentDeployEntry{Service: svc, Version: c.Tag, FirstSeenNs: c.At, Source: "rollout"})
		}
	}
	evs := append([]deployEvent(nil), events...)
	sort.SliceStable(evs, func(i, j int) bool { return evs[i].Ns < evs[j].Ns })
	for _, ev := range evs {
		best := -1
		for i := range out {
			o := out[i]
			if o.Service != ev.Service || absNs(o.FirstSeenNs-ev.Ns) > win {
				continue
			}
			if best < 0 || absNs(o.FirstSeenNs-ev.Ns) < absNs(out[best].FirstSeenNs-ev.Ns) {
				best = i
			}
		}
		if best >= 0 {
			if out[best].Source != "event" {
				// Olay kazanır (v0.9.1204: zaman pipeline kaydından), tag ve
				// span sayısı görüşmeden. Görüşmenin tag'i yoksa sürüm
				// pipeline etiketidir (v0.10.1582; service.version DEĞİL).
				out[best].FirstSeenNs = ev.Ns
				out[best].Source = "event"
				if out[best].Version == "" {
					out[best].Version = ev.Label
				}
			}
			continue
		}
		out = append(out, RecentDeployEntry{Service: ev.Service, Version: ev.Label, FirstSeenNs: ev.Ns, Source: "event"})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].FirstSeenNs < out[j].FirstSeenNs })
	return out
}

// ── rollout_events okuması (entity modeli üzerinden) ─────────────────

// wlTriple — rollout_events anahtarı (kind'sız; v2 okuma emsali).
type wlTriple struct{ ClusterID, Namespace, Workload string }

const (
	imageFactsMaxWorkloads = 200
	imageFactsRowLimit     = 5000
)

// serviceImageFacts — servislerin iş yüklerinin (entity serves kenarları)
// rollout imaj geçmişi. fleet=true ise pencerede rollout'u olan TÜM iş
// yükleri de okunur ve serves kenarıyla servislerine bağlanır (banner /
// pencere hunileri). Soft-fail: hata log'a, eldeki kısmi sonuç döner.
// Tüm okumalar sınırlı (LIMIT + max_execution_time + zaman WHERE).
func (s *Store) serviceImageFacts(ctx context.Context, services []string, fleet bool, from, to time.Time) map[string]*serviceImages {
	out := map[string]*serviceImages{}
	if s == nil || s.conn == nil {
		return out
	}
	svcOf := map[wlTriple]map[string]bool{}
	link := func(k wlTriple, svc string) {
		if k.Workload == "" || svc == "" {
			return
		}
		if svcOf[k] == nil {
			svcOf[k] = map[string]bool{}
		}
		svcOf[k][svc] = true
	}
	at := time.Time{}
	if time.Since(to) > time.Hour {
		at = to
	}
	if len(services) > 0 {
		ids := make([]string, 0, len(services))
		for _, svc := range services {
			ids = append(ids, entity.ServiceID(svc))
		}
		edges, err := s.EntityRelationsFor(ctx, entity.RelServes, ids, true, at, imageFactsRowLimit)
		if err != nil {
			log.Printf("[deploys] serves kenarları okunamadı: %v — rollout imajı yok", err)
		}
		for _, e := range edges {
			if ref, ok := entity.ParseID(entity.CanonicalID(e.ParentID)); ok && ref.Type == entity.TypeWorkload {
				link(wlTriple{ref.ClusterID, ref.Namespace, ref.Name}, strings.TrimPrefix(e.ChildID, "svc:"))
			}
		}
	}
	var fleetRows []rolloutImageRow
	if fleet {
		rows, err := s.rolloutImageRows(ctx, nil, from, to)
		if err != nil {
			log.Printf("[deploys] rollout_events (filo) okunamadı: %v", err)
		}
		idOf := map[string]wlTriple{}
		var ids []string
		for _, r := range rows {
			kind := r.Kind
			if kind == "" {
				kind = entity.DerivedKind
			}
			id := entity.CanonicalID(entity.WorkloadID(r.ClusterID, r.Namespace, kind, r.Workload))
			if _, ok := idOf[id]; !ok {
				idOf[id] = wlTriple{r.ClusterID, r.Namespace, r.Workload}
				ids = append(ids, id)
			}
		}
		if len(ids) > 0 {
			edges, err := s.EntityRelationsFor(ctx, entity.RelServes, ids, false, at, imageFactsRowLimit)
			if err != nil {
				log.Printf("[deploys] serves kenarları (filo) okunamadı: %v", err)
			}
			for _, e := range edges {
				if k, ok := idOf[e.ParentID]; ok {
					link(k, strings.TrimPrefix(e.ChildID, "svc:"))
				}
			}
		}
		fleetRows = rows
	}
	if len(svcOf) == 0 {
		return out
	}
	keys := make([]wlTriple, 0, len(svcOf))
	for k := range svcOf {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.ClusterID != b.ClusterID {
			return a.ClusterID < b.ClusterID
		}
		if a.Namespace != b.Namespace {
			return a.Namespace < b.Namespace
		}
		return a.Workload < b.Workload
	})
	if len(keys) > imageFactsMaxWorkloads {
		keys = keys[:imageFactsMaxWorkloads]
	}
	hist, err := s.rolloutImageRows(ctx, keys, from.Add(-imageHistoryLookback), to)
	if err != nil {
		log.Printf("[deploys] rollout_events (iş yükleri) okunamadı: %v", err)
	}
	known, err := s.workloadsWithImages(ctx, keys)
	if err != nil {
		log.Printf("[deploys] rollout_workload_state okunamadı: %v", err)
	}
	seen := map[string]bool{}
	add := func(r rolloutImageRow) {
		k := wlTriple{r.ClusterID, r.Namespace, r.Workload}
		dk := r.ClusterID + "\x00" + r.Namespace + "\x00" + r.Workload + "\x00" + r.Gen
		if seen[dk] {
			return
		}
		seen[dk] = true
		c := rolloutImageChange(r.Images, r.PrevImages, r.Workload, r.At)
		for svc := range svcOf[k] {
			im := out[svc]
			if im == nil {
				im = &serviceImages{}
				out[svc] = im
			}
			if c.Tag != "" || c.PrevTag != "" {
				im.Known = true
			}
			im.Changes = append(im.Changes, c)
		}
	}
	for _, r := range hist {
		add(r)
	}
	for _, r := range fleetRows {
		add(r)
	}
	for k := range known {
		for svc := range svcOf[k] {
			if out[svc] == nil {
				out[svc] = &serviceImages{}
			}
			out[svc].Known = true
		}
	}
	for _, im := range out {
		sort.SliceStable(im.Changes, func(i, j int) bool { return im.Changes[i].At < im.Changes[j].At })
	}
	return out
}

// rolloutImageRow — rollout_events'ten imaj geçişi için gereken alanlar.
type rolloutImageRow struct {
	ClusterID, Namespace, Kind, Workload, Gen string
	At                                        int64
	Images, PrevImages                        []string
}

// rolloutImageRowsSQL — SAF. n>0 → (cluster_id, namespace, workload) IN
// (n demet); n=0 → filo. Zaman sınırları açık UTC dönüşümüyle (prod CH
// UTC olmayabilir).
func rolloutImageRowsSQL(n int) string {
	where := ""
	if n > 0 {
		t := make([]string, n)
		for i := range t {
			t[i] = "(?, ?, ?)"
		}
		where = " AND (cluster_id, namespace, workload) IN (" + strings.Join(t, ", ") + ")"
	}
	return `SELECT cluster_id, namespace, workload_kind, workload, toString(generation),
		toUnixTimestamp64Nano(started_at), images, prev_images
		FROM rollout_events FINAL
		WHERE started_at >= toDateTime64(?, 3, 'UTC') AND started_at <= toDateTime64(?, 3, 'UTC')` + where + `
		ORDER BY started_at
		LIMIT ` + itoa(int64(imageFactsRowLimit)) + `
		SETTINGS max_execution_time = 10`
}

func (s *Store) rolloutImageRows(ctx context.Context, keys []wlTriple, from, to time.Time) ([]rolloutImageRow, error) {
	args := []any{chDateTime64Arg(from), chDateTime64Arg(to)}
	for _, k := range keys {
		args = append(args, k.ClusterID, k.Namespace, k.Workload)
	}
	if keys != nil && len(keys) == 0 {
		return nil, nil
	}
	rows, err := s.conn.Query(ctx, rolloutImageRowsSQL(len(keys)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []rolloutImageRow
	for rows.Next() {
		var r rolloutImageRow
		if err := rows.Scan(&r.ClusterID, &r.Namespace, &r.Kind, &r.Workload, &r.Gen, &r.At, &r.Images, &r.PrevImages); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// workloadsWithImagesSQL — SAF: imajı bilinen iş yükleri (n demet).
func workloadsWithImagesSQL(n int) string {
	t := make([]string, n)
	for i := range t {
		t[i] = "(?, ?, ?)"
	}
	return `SELECT DISTINCT cluster_id, namespace, workload
		FROM rollout_workload_state FINAL
		WHERE (cluster_id, namespace, workload) IN (` + strings.Join(t, ", ") + `)
		  AND notEmpty(images)
		LIMIT ` + itoa(int64(imageFactsRowLimit)) + `
		SETTINGS max_execution_time = 10`
}

func (s *Store) workloadsWithImages(ctx context.Context, keys []wlTriple) (map[wlTriple]bool, error) {
	out := map[wlTriple]bool{}
	if len(keys) == 0 {
		return out, nil
	}
	args := make([]any, 0, len(keys)*3)
	for _, k := range keys {
		args = append(args, k.ClusterID, k.Namespace, k.Workload)
	}
	rows, err := s.conn.Query(ctx, workloadsWithImagesSQL(len(keys)), args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var k wlTriple
		if err := rows.Scan(&k.ClusterID, &k.Namespace, &k.Workload); err != nil {
			return out, err
		}
		out[k] = true
	}
	return out, rows.Err()
}

// ── tek çözücü ──────────────────────────────────────────────────────

// resolveDeploys — TEK yer: span görüşmeleri + rollout imajları + deploy
// olayları → gösterilecek deploy listesi (Version = imaj tag'i ya da "").
// services boş + fleet=false → servisler satırlardan ve olaylardan
// toplanır. Sonuç zamana göre ARTAN.
func (s *Store) resolveDeploys(ctx context.Context, rows []deployRow, events []deployEvent, services []string, fleet bool, from, to time.Time) []RecentDeployEntry {
	if len(services) == 0 {
		set := map[string]bool{}
		for _, r := range rows {
			if r.Tag == "" {
				set[r.Service] = true
			}
		}
		for _, e := range events {
			set[e.Service] = true
		}
		for svc := range set {
			services = append(services, svc)
		}
		sort.Strings(services)
	}
	if len(services) > entityRelationsMaxIDs {
		services = services[:entityRelationsMaxIDs]
	}
	imgs := s.serviceImageFacts(ctx, services, fleet, from, to)
	return buildDeploys(rows, events, imgs, from.UnixNano(), to.UnixNano())
}

// deploysDesc — FirstSeenNs AZALAN, limit'e kırpılmış kopya.
func deploysDesc(in []RecentDeployEntry, limit int) []RecentDeployEntry {
	out := append([]RecentDeployEntry(nil), in...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].FirstSeenNs > out[j].FirstSeenNs })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	if out == nil {
		out = []RecentDeployEntry{}
	}
	return out
}
