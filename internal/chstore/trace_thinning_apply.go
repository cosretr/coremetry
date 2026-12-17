package chstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/cache"
)

// trace_thinning_apply.go — kademeli trace saklamanın GERÇEK silmesi
// (mode=on; operatör onayı 2026-12-17: "ilk gün %100, sonraki günler %10, 30
// gün"). Ölçüm (shadow) trace_thinning_measure.go'da, kural trace_thinning.go'da.
//
// Bir tik EN ÇOK bir gün partition'ının TEK adımını işler:
//
//	keep    tutulacak trace'lerin özeti trace_thin_keep'e yazılır: hatalı,
//	        referanslı ve kök operasyonunun p99'unu aşan trace'ler. (Yüzde
//	        payı yazılmaz; silme koşulundaki hash'ten gelir.)
//	delete  tablo tablo `ALTER … DELETE IN PARTITION ID`: önce trace
//	        indeksleri, EN SON spans. Yarıda kalırsa trace listede görünmez
//	        ama durur; listede görünüp açılmayan trace kalmaz.
//
// Emniyet — herhangi biri tutmazsa silme GÖNDERİLMEZ:
//   - partition'ın en yeni span'i en az fullDays × 24 saat eski olmalı
//     (sunucu saat dilimi ne olursa olsun bugün ve dün bütün kalır);
//   - trace_summary_5m günün span'lerinin ≥ %99'unu kapsamalı (hata bilgisi
//     oradan okunur; eksikse hatalı trace'ler sessizce silinirdi);
//   - özette hata varsa tutulacaklar listesinde de hata olmalı;
//   - liste HER sunucuda birebir aynı olmalı (mutasyon her replikada yerel
//     okur; eksik kopya o replikada fazladan silerdi);
//   - okunamayan shard hata sayılır (skip_unavailable_shards = 0);
//   - tabloda başka mutasyon, merge birikimi ya da dolu disk varsa beklenir
//     (skipMatThrottle).
//
// Mod kapatılınca yeni mutasyon gönderilmez; ClickHouse'a gitmiş olan biter.
// Silinen veri geri gelmez: yüzde sonradan artırılırsa inceltilmiş günler
// değişmez, azaltılırsa saklı listeyle yeniden inceltilir.

const (
	thinRunKey        = "retention.thinning.run"
	thinKeepTable     = "trace_thin_keep"
	thinApplyLockKey  = "coremetry:lock:trace-thinning-apply"
	thinApplyEvery    = time.Minute
	thinChunkOverlap  = 10 * time.Minute // parça sınırını aşan uzun trace'in süresi
	thinEdge          = time.Hour        // gece yarısını aşan trace iki günde de aynı kararı alsın
	thinMinCoverage   = 0.99
	thinFullP99Spans  = 20_000_000
	thinMaxAttempts   = 5
	thinRetryFailed   = 24 * time.Hour
	thinStallAfter    = 12 * time.Hour
	thinSyncGrace     = time.Hour
	thinStageKeep     = "keep"
	thinStageDelete   = "delete"
	thinStageDone     = "done"
	thinStageFailed   = "failed"
	thinKindP99       = "p99"
	thinKindError     = "error"
	thinKindRef       = "ref"
	thinKindSlow      = "slow"
	thinMutationStale = 10 * time.Minute
)

// thinChunkLadder — liste okumasının parça boyları. İstemci bağlantısı 30
// saniyede koptuğu için sorgu 25 sn tavanlıdır; sığmayan parça küçülür
// (trace_backfill merdiveninin aynısı).
var thinChunkLadder = []time.Duration{30 * time.Minute, 10 * time.Minute, 5 * time.Minute}

// ErrThinningConfirm — mode=on açık onay ister.
var ErrThinningConfirm = errors.New("eski trace'ler kalıcı silinecek: confirmDelete=true gerekli")

// thinKeepDDL — tutulacak trace listesi. kind=p99 satırları trace değil,
// kök operasyon eşiğidir (h = cityHash64(servis, operasyon), v = p99 ns).
// Düz MergeTree: satır sayısı + toplam, replikalar arası eşitlik kontrolüdür
// (Replacing birleşmeleri replikadan replikaya oynardı). Küme kipinde state
// tablosu yoluna düşer, yani her sunucuda TAM kopya durur — mutasyonun yerel
// alt sorgusu bunun üzerine kurulu. Satır ≈ 5–9 B.
const thinKeepDDL = `CREATE TABLE IF NOT EXISTS trace_thin_keep (
			day  Date,
			kind LowCardinality(String),
			h    UInt64 CODEC(Delta, ZSTD(3)),
			v    UInt64 DEFAULT 0 CODEC(T64, ZSTD(3))
		) ENGINE = MergeTree()
		PARTITION BY day
		ORDER BY (day, kind, h)
		TTL day + INTERVAL 120 DAY
		SETTINGS index_granularity = 8192, ttl_only_drop_parts = 1`

// ThinRunDay — bir gün partition'ının inceltme durumu.
type ThinRunDay struct {
	Partition string `json:"partition"` // 20261210 (sunucu saat dilimi)
	Percent   int    `json:"percent"`
	Stage     string `json:"stage"` // keep | delete | done | failed
	RunID     string `json:"runId,omitempty"`
	KeepReady bool   `json:"keepReady,omitempty"`
	// RefsAt — referanslı trace'lerin listeye yazıldığı an (unix ms).
	RefsAt int64 `json:"refsAt,omitempty"`
	// Targets — silinecek fiziksel tablolar; gün başlarken dondurulur.
	Targets     []string `json:"targets,omitempty"`
	Target      int      `json:"target,omitempty"`
	StartedAt   int64    `json:"startedAt,omitempty"`
	IssuedAt    int64    `json:"issuedAt,omitempty"`
	NextAt      int64    `json:"nextAt,omitempty"`
	DoneAt      int64    `json:"doneAt,omitempty"`
	Attempts    int      `json:"attempts,omitempty"`
	Err         string   `json:"err,omitempty"`
	SpansBefore uint64   `json:"spansBefore,omitempty"`
	BytesBefore uint64   `json:"bytesBefore,omitempty"`
	SpansAfter  uint64   `json:"spansAfter,omitempty"`
	BytesAfter  uint64   `json:"bytesAfter,omitempty"`
}

func (d ThinRunDay) active() bool { return d.Stage == thinStageKeep || d.Stage == thinStageDelete }

// ThinRunState — `retention.thinning.run` (yalnız lider işçi yazar).
type ThinRunState struct {
	Days      []ThinRunDay `json:"days"`
	Note      string       `json:"note,omitempty"` // bekleme nedeni
	UpdatedAt int64        `json:"updatedAt,omitempty"`
}

// ── saf kısım ────────────────────────────────────────────────────────────

// thinDropCond — silinecek satırın koşulu. Kimliksiz satır hiç silinmez.
// runID sabiti koşulu değiştirmez; mutasyonu system.mutations'ta bulmak için.
func thinDropCond(db, partition string, percent int, runID string) string {
	return fmt.Sprintf("trace_id != '' AND cityHash64(trace_id) %% 100 >= %d AND cityHash64(trace_id) NOT IN (SELECT h FROM `%s`.%s WHERE day = %s AND kind IN ('%s', '%s', '%s')) AND '%s' != ''",
		percent, strings.ReplaceAll(db, "`", ""), thinKeepTable, thinDayLit(partition), thinKindError, thinKindRef, thinKindSlow, runID)
}

// thinDeleteSQL — tek tablonun tek partition'ı. Onaylı ayar + dondurulmuş
// hedef listesi dışında çağıranı yok.
func thinDeleteSQL(target, onCluster, db, partition string, percent int, runID string) string {
	return fmt.Sprintf("ALTER TABLE `%s`%s DELETE IN PARTITION ID '%s' WHERE %s SETTINGS allow_nondeterministic_mutations = 1, mutations_sync = 0",
		strings.ReplaceAll(target, "`", ""), onCluster, partition, thinDropCond(db, partition, percent, runID))
}

// thinDayLit — "20261210" → toDate('2026-12-10').
func thinDayLit(partition string) string {
	if len(partition) != 8 {
		return "toDate('1970-01-01')"
	}
	return "toDate('" + partition[:4] + "-" + partition[4:6] + "-" + partition[6:] + "')"
}

// thinChunks — [from, to) aralığını parçalara böler.
func thinChunks(from, to time.Time, size time.Duration) [][2]time.Time {
	var out [][2]time.Time
	for a := from.UTC().Truncate(5 * time.Minute); a.Before(to); a = a.Add(size) {
		out = append(out, [2]time.Time{a, a.Add(size + thinChunkOverlap)})
	}
	return out
}

// thinNextPartition — sıradaki gün: yeni → eski, banda giren, bu yüzdeyle
// henüz inceltilmemiş ilk partition ("" = yok). partitions yeni → eski.
func thinNextPartition(partitions []string, st ThinRunState, cfg ThinningSettings, retentionDays int, now time.Time) string {
	band := map[string]bool{}
	// retention'ın son günü atlanır: birazdan bütünüyle düşecek.
	for _, d := range thinningBand(now, cfg.FullDays, retentionDays-1) {
		band[d.Format("20060102")] = true
	}
	have := map[string]ThinRunDay{}
	for _, d := range st.Days {
		have[d.Partition] = d
	}
	for _, p := range partitions {
		if !band[p] {
			continue
		}
		d, ok := have[p]
		switch {
		case !ok:
			return p
		case d.Stage == thinStageDone && d.Percent <= cfg.KeepPercent:
		case d.NextAt > now.UnixMilli():
		default:
			return p
		}
	}
	return ""
}

// thinRunPrune — partition'ı artık var olmayan (retention düşürdü) bitmiş günleri buda.
func thinRunPrune(days []ThinRunDay, partitions []string) []ThinRunDay {
	live := map[string]bool{}
	for _, p := range partitions {
		live[p] = true
	}
	out := days[:0:0]
	for _, d := range days {
		if live[d.Partition] || d.active() {
			out = append(out, d)
		}
	}
	return out
}

// thinFail — adım başarısız: geri çekil; hak bitince gün yarına kalır.
func thinFail(d *ThinRunDay, msg string, now time.Time) {
	d.Attempts++
	d.Err = msg
	d.IssuedAt = 0
	if d.Attempts >= thinMaxAttempts {
		d.Stage = thinStageFailed
		d.NextAt = now.Add(thinRetryFailed).UnixMilli()
		return
	}
	d.NextAt = now.Add(skipMatBackoff(d.Attempts)).UnixMilli()
}

// thinCoverage — özet tablo günü yeterince görüyor mu ("" = evet).
func thinCoverage(spans, summarized uint64) string {
	if spans == 0 || float64(summarized) >= thinMinCoverage*float64(spans) {
		return ""
	}
	return fmt.Sprintf("trace özeti günün span'lerinin %%%.1f'ini kapsıyor (en az %%%.0f gerekli)",
		float64(summarized)/float64(spans)*100, thinMinCoverage*100)
}

// thinKeepInsertSQL — bir zaman parçasının hatalı / yavaş trace'leri.
func thinKeepInsertSQL(partition string, c [2]time.Time) string {
	day := thinDayLit(partition)
	return fmt.Sprintf(`INSERT INTO %[1]s (day, kind, h, v)
	SELECT %[2]s, if(t.errs > 0, '%[3]s', '%[4]s'), cityHash64(t.trace_id), toUInt64(0)
	FROM (
	  SELECT trace_id,
	    countIfMerge(error_count_state) AS errs,
	    argMaxIfMerge(root_service_state) AS rs,
	    argMaxIfMerge(root_name_state) AS rn,
	    toInt64(maxMerge(trace_end_state)) - toInt64(toUnixTimestamp64Nano(minMerge(trace_start_state))) AS dur
	  FROM trace_summary_5m
	  WHERE time_bucket >= toDateTime(%[5]d) AND time_bucket < toDateTime(%[6]d) AND trace_id != ''
	  GROUP BY trace_id
	) AS t
	LEFT ANY JOIN
	(
	  SELECT h AS op, v AS p99 FROM %[1]s WHERE day = %[2]s AND kind = '%[7]s'
	) AS p ON p.op = cityHash64(t.rs, t.rn)
	WHERE t.errs > 0 OR (p.p99 > 0 AND t.dur > toInt64(p.p99))`,
		thinKeepTable, day, thinKindError, thinKindSlow, c[0].Unix(), c[1].Unix(), thinKindP99)
}

// thinP99Scope — p99 eşikleri hangi satırlardan: küçük günde tamamı (örneklem
// az trafikli operasyonu 100 trace'in altına düşürür, yavaşları silinirdi),
// büyük günde gölge ölçümle aynı örneklem (her saatten bir 5 dk kova × hash).
// every > 1 örneklemi seyreltir (25 sn'ye sığmazsa).
func thinP99Scope(from, to time.Time, spans uint64, every int) (where string, den uint64) {
	if spans <= thinFullP99Spans {
		return fmt.Sprintf("time_bucket >= toDateTime(%d) AND time_bucket <= toDateTime(%d)", from.Truncate(5*time.Minute).Unix(), to.Unix()), 1
	}
	var buckets []time.Time
	for i, b := range thinningSampleBuckets(from.Truncate(time.Hour)) {
		if i%every == 0 {
			buckets = append(buckets, b)
		}
	}
	return "time_bucket IN (" + thinningBucketList(buckets) + ")", thinningSampleDen(spans, float64(len(buckets))/288)
}

// thinP99InsertSQL — kök operasyon başına p99.
func thinP99InsertSQL(partition, where string, den uint64) string {
	return fmt.Sprintf(`INSERT INTO %s (day, kind, h, v)
	SELECT %s, '%s', cityHash64(rs, rn), toUInt64(quantile(0.99)(dur))
	FROM (
	  SELECT argMaxIfMerge(root_service_state) AS rs,
	    argMaxIfMerge(root_name_state) AS rn,
	    toInt64(maxMerge(trace_end_state)) - toInt64(toUnixTimestamp64Nano(minMerge(trace_start_state))) AS dur
	  FROM trace_summary_5m
	  WHERE %s AND sipHash64(trace_id) %% %d = 0
	  GROUP BY trace_id
	  LIMIT %d
	)
	WHERE dur > 0
	GROUP BY rs, rn
	HAVING count() >= %d`, thinKeepTable, thinDayLit(partition), thinKindP99,
		where, den, thinningSampleLimit, thinningSlowMinSamples)
}

// thinRefInsertSQLs — bir probleme, paylaşıma ya da CoSRE konuşmasına bağlı
// trace'ler. Sınırsız: kırpılan referans silinen kanıt olurdu.
func thinRefInsertSQLs(partition string, since time.Time) []string {
	srcs := [][3]string{
		{"root_cause_hypotheses", "exemplar_trace_id", "computed_at"},
		{"trace_snapshots", "trace_id", "created_at"},
		{"cosre_interactions", "trace_id", "created_at"},
	}
	out := make([]string, 0, len(srcs))
	for _, s := range srcs {
		out = append(out, fmt.Sprintf(`INSERT INTO %s (day, kind, h, v)
	SELECT DISTINCT %s, '%s', cityHash64(%s), toUInt64(0) FROM %s WHERE %s != '' AND %s >= toDateTime(%d)`,
			thinKeepTable, thinDayLit(partition), thinKindRef, s[1], s[0], s[1], s[2], since.Unix()))
	}
	return out
}

// thinQS — silme yolunun okuması EKSİK olamaz: erişilemeyen shard hatadır.
const thinQS = " SETTINGS max_execution_time = 25, skip_unavailable_shards = 0, insert_deduplicate = 0, max_bytes_before_external_group_by = 4000000000"

// ── kalıcı durum ─────────────────────────────────────────────────────────

func (s *Store) loadThinRun(ctx context.Context) (ThinRunState, error) {
	var st ThinRunState
	raw, err := s.GetSetting(WithoutSettingsSnapshot(ctx), thinRunKey)
	if err != nil || len(raw) == 0 {
		return st, err
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return st, fmt.Errorf("%s çözülemedi: %w", thinRunKey, err)
	}
	return st, nil
}

func (s *Store) saveThinRun(ctx context.Context, st ThinRunState) error {
	st.UpdatedAt = time.Now().UnixMilli()
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return s.PutSetting(ctx, thinRunKey, raw)
}

// thinBusy — SAF: gün (YYYY-MM-DD) şu an işleniyor mu.
func thinBusy(st ThinRunState, day string) bool {
	for _, d := range st.Days {
		if d.active() && d.Partition == strings.ReplaceAll(day, "-", "") {
			return true
		}
	}
	return false
}

// thinFullSince — SAF: bu andan itibaren trace'ler bütün; öncesinde en az bir
// gün inceltildi. Sıfır zaman = hiçbir gün inceltilmedi. Partition günü sunucu
// saatiyledir; UTC gün sonu ileri kıtada birkaç saat geç kalır, yani güvenli taraf.
func thinFullSince(st ThinRunState) (since time.Time, percent int) {
	for _, d := range st.Days {
		if d.Stage != thinStageDone && d.Stage != thinStageDelete && d.SpansAfter == 0 {
			continue
		}
		t, err := time.Parse("20060102", d.Partition)
		if err != nil {
			continue
		}
		if end := t.AddDate(0, 0, 1); end.After(since) {
			since, percent = end, d.Percent
		}
	}
	return since, percent
}

// TraceFullSince — thinFullSince'in saklı durumdan okunuşu. Ham span / trace
// özeti sayan ekranlar "bu aralık inceltilmiş" diyebilsin diye.
func (s *Store) TraceFullSince(ctx context.Context) (time.Time, int, error) {
	st, err := s.loadThinRun(ctx)
	if err != nil {
		return time.Time{}, 0, err
	}
	t, p := thinFullSince(st)
	return t, p, nil
}

// ── işçi ─────────────────────────────────────────────────────────────────

// StartTraceThinning — worker kipinde, lider kilidiyle.
func (s *Store) StartTraceThinning(ctx context.Context, lock cache.Lock) {
	leader := cache.NewLeaderHolder(lock, thinApplyLockKey, cache.LeaderTTL(thinApplyEvery))
	leader.Start(ctx)
	t := time.NewTicker(thinApplyEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if !leader.IsLeader() {
				continue
			}
			tctx, cancel := context.WithTimeout(WithQueryTag(ctx, "trace-thinning"), 2*time.Hour)
			if err := s.thinApplyTick(tctx, time.Now(), leader.IsLeader); err != nil {
				log.Printf("[trace-thinning] %v", err)
			}
			cancel()
		}
	}
}

// thinApplyTick — tek adım. leader her parça arasında yeniden sorulur.
func (s *Store) thinApplyTick(ctx context.Context, now time.Time, leader func() bool) error {
	cfg, err := s.LoadThinningSettings(ctx)
	if err != nil {
		return err
	}
	st, err := s.loadThinRun(ctx)
	if err != nil {
		return err
	}
	on := cfg.Mode == ThinningModeOn
	cur := -1
	for i := range st.Days {
		if st.Days[i].active() {
			cur = i
			break
		}
	}
	if cur < 0 && !on {
		return nil
	}
	local, cluster := s.skipMatTarget(ctx, "spans")
	if cur < 0 {
		parts, err := s.skipMatPartitions(ctx, local, cluster)
		if err != nil {
			return fmt.Errorf("partition listesi: %w", err)
		}
		before := len(st.Days)
		st.Days = thinRunPrune(st.Days, parts)
		p := thinNextPartition(parts, st, cfg, s.spansRetentionDays(ctx), now)
		if p == "" {
			if st.Note != "" || len(st.Days) != before {
				st.Note = ""
				return s.saveThinRun(ctx, st)
			}
			return nil
		}
		cur = s.thinBegin(&st, p, cfg, now)
	}
	d := &st.Days[cur]
	prev := fmt.Sprintf("%+v|%s", *d, st.Note)
	st.Note = ""
	// Mod kapalıyken yalnız gönderilmiş mutasyon izlenir.
	if d.IssuedAt == 0 && (!on || d.NextAt > now.UnixMilli()) {
		return nil
	}
	if d.Stage == thinStageKeep {
		st.Note = s.thinKeepStep(ctx, d, local, cluster, cfg, now, leader)
	} else {
		st.Note = s.thinDeleteStep(ctx, d, local, cluster, now)
	}
	if fmt.Sprintf("%+v|%s", *d, st.Note) == prev {
		return nil
	}
	return s.saveThinRun(ctx, st)
}

// thinBegin — günü (yeniden) başlatır. Daha düşük yüzdeye inen günün listesi
// saklıdır ve yeniden kullanılır: inceltilmiş günden p99 hesaplamak yanlı olurdu.
func (s *Store) thinBegin(st *ThinRunState, p string, cfg ThinningSettings, now time.Time) int {
	nd := ThinRunDay{Partition: p, Percent: cfg.KeepPercent, Stage: thinStageKeep, StartedAt: now.UnixMilli(),
		RunID: fmt.Sprintf("thin-%s-%d-%d", p, cfg.KeepPercent, now.Unix())}
	for i := range st.Days {
		if st.Days[i].Partition == p {
			old := st.Days[i]
			nd.KeepReady, nd.SpansBefore, nd.BytesBefore = old.KeepReady, old.SpansBefore, old.BytesBefore
			st.Days[i] = nd
			return i
		}
	}
	st.Days = append(st.Days, nd)
	return len(st.Days) - 1
}

// thinParts — partition'ın satır + byte'ı (shard başına tek replika).
func (s *Store) thinParts(ctx context.Context, partition string) (rows, bytes uint64, err error) {
	src, table := s.thinningPartsSrc(ctx)
	err = s.conn.QueryRow(ctx, `SELECT toUInt64(sum(rows)), toUInt64(sum(bytes_on_disk)) FROM `+src+`
		WHERE database = currentDatabase() AND table = ? AND active AND partition_id = ?
		SETTINGS max_execution_time = 10, skip_unavailable_shards = 0`, table, partition).Scan(&rows, &bytes)
	return
}

// thinKeepStep — tutulacaklar listesini kurar ve her sunucuda doğrular.
// Dönen metin bekleme nedenidir; hata d'ye yazılır.
func (s *Store) thinKeepStep(ctx context.Context, d *ThinRunDay, local, cluster string, cfg ThinningSettings, now time.Time, leader func() bool) string {
	var minNs, maxNs int64
	var spans uint64
	if err := s.conn.QueryRow(ctx, `SELECT toUnixTimestamp64Nano(min(time)), toUnixTimestamp64Nano(max(time)), count()
		FROM spans WHERE _partition_id = ? LIMIT 1 SETTINGS max_execution_time = 25, skip_unavailable_shards = 0`,
		d.Partition).Scan(&minNs, &maxNs, &spans); err != nil {
		thinFail(d, "gün aralığı okunamadı: "+err.Error(), now)
		return ""
	}
	if spans == 0 {
		d.Stage, d.DoneAt, d.Err = thinStageDone, now.UnixMilli(), ""
		return ""
	}
	from, to := time.Unix(0, minNs).UTC(), time.Unix(0, maxNs).UTC()
	if now.Sub(to) < time.Duration(cfg.FullDays)*24*time.Hour {
		d.NextAt = to.Add(time.Duration(cfg.FullDays) * 24 * time.Hour).Add(time.Minute).UnixMilli()
		return "gün henüz dolmadı: " + d.Partition
	}
	if d.SpansBefore == 0 {
		rows, bytes, err := s.thinParts(ctx, d.Partition)
		if err != nil {
			thinFail(d, "system.parts: "+err.Error(), now)
			return ""
		}
		d.SpansBefore, d.BytesBefore = rows, bytes
	}
	if !d.KeepReady {
		if msg := s.thinBuildKeep(ctx, d, from, to, spans, leader); msg != "" {
			thinFail(d, msg, now)
			return ""
		}
		d.KeepReady = true
	}
	// Referanslar en sonda ve bir saatte bir: gün beklerken açılan problem de
	// sayılır. Her tikte yazmak kopyaların eşitlenmesini hiç bitirmezdi.
	if now.Sub(time.UnixMilli(d.RefsAt)) > time.Hour {
		for _, q := range thinRefInsertSQLs(d.Partition, from.Add(-thinEdge)) {
			if err := s.conn.Exec(ctx, q+thinQS); err != nil {
				thinFail(d, "referanslı trace'ler okunamadı: "+err.Error(), now)
				return ""
			}
		}
		d.RefsAt = now.UnixMilli()
	}
	if msg := s.thinKeepEverywhere(ctx, d.Partition, cluster); msg != "" {
		if now.Sub(time.UnixMilli(d.StartedAt)) > thinSyncGrace {
			thinFail(d, msg, now)
			return ""
		}
		return msg
	}
	targets, err := s.thinTargets(ctx, local)
	if err != nil {
		thinFail(d, err.Error(), now)
		return ""
	}
	d.Stage, d.Targets, d.Target, d.Attempts, d.Err, d.NextAt = thinStageDelete, targets, 0, 0, "", 0
	return ""
}

// thinBuildKeep — günün listesini sıfırdan yazar ("" = tamam).
func (s *Store) thinBuildKeep(ctx context.Context, d *ThinRunDay, from, to time.Time, spans uint64, leader func() bool) string {
	var summed, errSpans uint64
	for a := from.Truncate(5 * time.Minute); !a.After(to); a = a.Add(6 * time.Hour) {
		var n, e uint64
		if err := s.conn.QueryRow(ctx, `SELECT countMerge(span_count_state), countIfMerge(error_count_state) FROM trace_summary_5m
			WHERE time_bucket >= toDateTime(?) AND time_bucket < toDateTime(?) AND time_bucket <= toDateTime(?) LIMIT 1
			SETTINGS max_execution_time = 25, skip_unavailable_shards = 0`,
			a.Unix(), a.Add(6*time.Hour).Unix(), to.Unix()).Scan(&n, &e); err != nil {
			return "trace özeti okunamadı: " + err.Error()
		}
		summed, errSpans = summed+n, errSpans+e
	}
	if msg := thinCoverage(spans, summed); msg != "" {
		return msg
	}
	// Yarım kalmış önceki denemenin satırları gider (yalnız kendi listemiz).
	if err := s.conn.Exec(ctx, "ALTER TABLE "+thinKeepTable+" DROP PARTITION ID '"+d.Partition+"'"+purgeGuard); err != nil {
		return "liste sıfırlanamadı: " + err.Error()
	}
	var err error
	for _, every := range []int{1, 3, 6} {
		where, den := thinP99Scope(from, to, spans, every)
		if err = s.conn.Exec(ctx, thinP99InsertSQL(d.Partition, where, den)+thinQS); !isBackfillTimeout(err) {
			break
		}
	}
	if err != nil {
		return "p99 eşikleri: " + err.Error()
	}
	if msg := s.thinFillKeep(ctx, d.Partition, from.Add(-thinEdge), to.Add(thinEdge), 0, leader); msg != "" {
		return msg
	}
	if errSpans > 0 {
		var n uint64
		if err := s.conn.QueryRow(ctx, "SELECT count() FROM "+thinKeepTable+" WHERE day = "+thinDayLit(d.Partition)+
			" AND kind = ? LIMIT 1 SETTINGS max_execution_time = 25", thinKindError).Scan(&n); err != nil {
			return "liste okunamadı: " + err.Error()
		}
		if n == 0 {
			return "günde hata var ama listede hatalı trace yok"
		}
	}
	return ""
}

// thinFillKeep — aralığı parça parça yazar; zaman aşımına düşen parça bir alt
// boyla yeniden denenir. Yarım yazılmış satır zararsızdır (liste küme gibi okunur).
func (s *Store) thinFillKeep(ctx context.Context, partition string, from, to time.Time, rung int, leader func() bool) string {
	size := thinChunkLadder[rung]
	for _, c := range thinChunks(from, to, size) {
		if !leader() {
			return "lider değişti, baştan alınacak"
		}
		err := s.conn.Exec(ctx, thinKeepInsertSQL(partition, c)+thinQS)
		if isBackfillTimeout(err) && rung+1 < len(thinChunkLadder) {
			if msg := s.thinFillKeep(ctx, partition, c[0], c[0].Add(size), rung+1, leader); msg != "" {
				return msg
			}
			continue
		}
		if err != nil {
			return fmt.Sprintf("tutulacak trace'ler (%s): %v", c[0].Format("15:04"), err)
		}
	}
	return ""
}

// thinKeepEverywhere — liste her sunucuda aynı mı ("" = evet).
func (s *Store) thinKeepEverywhere(ctx context.Context, partition, cluster string) string {
	if cluster == "" {
		return ""
	}
	var hosts uint64
	if err := s.conn.QueryRow(ctx, `SELECT count() FROM system.clusters WHERE cluster = ? LIMIT 1`, cluster).Scan(&hosts); err != nil || hosts == 0 {
		return fmt.Sprintf("küme sunucuları okunamadı (%v)", err)
	}
	if !chObjRe.MatchString(s.cfg.Database) {
		return "veritabanı adı doğrulanamadı"
	}
	var seen, variants uint64
	if err := s.conn.QueryRow(ctx, fmt.Sprintf(`SELECT count(), uniqExact(n, x) FROM (
		SELECT hostName() AS host, tcpPort() AS port, count() AS n, sum(h) AS x
		FROM clusterAllReplicas('%s', `+"`%s`.`"+thinKeepTable+"`"+`)
		WHERE day = %s GROUP BY host, port
	) LIMIT 1 SETTINGS max_execution_time = 25, skip_unavailable_shards = 0`, cluster, s.cfg.Database, thinDayLit(partition))).Scan(&seen, &variants); err != nil {
		return "liste sunucularda doğrulanamadı: " + err.Error()
	}
	return thinReplicaVerdict(hosts, seen, variants)
}

// thinReplicaVerdict — SAF. Satırı olmayan sunucu GROUP BY'da hiç görünmez;
// hiçbir sunucuda satır yoksa liste gerçekten boştur (hata / yavaş / ref yok).
func thinReplicaVerdict(hosts, seen, variants uint64) string {
	if seen == 0 || (seen == hosts && variants == 1) {
		return ""
	}
	return fmt.Sprintf("tutulacaklar listesi henüz %d sunucunun hepsinde aynı değil (%d sunucuda var, %d farklı kopya)", hosts, seen, variants)
}

// thinTargets — silme sırası: trace indeksleri, bağlı tablolar, EN SON spans.
func (s *Store) thinTargets(ctx context.Context, spansLocal string) ([]string, error) {
	var out []string
	for _, mv := range []string{"trace_service_index_5m", "trace_summary_5m", "trace_id_ts"} {
		inners := s.mvInnerTablesCluster(ctx, s.mvStorageName(mv))
		if len(inners) == 0 && mv == "trace_summary_5m" {
			return nil, errors.New("trace_summary_5m deposu çözülemedi")
		}
		out = append(out, inners...)
	}
	for _, t := range []string{"span_links", "span_links_reverse", "exemplars"} {
		name, _ := s.skipMatTarget(ctx, t)
		out = append(out, name)
	}
	return append(out, spansLocal), nil
}

// thinDeleteStep — gönderilmiş mutasyonu izler ya da sıradaki tabloyu gönderir.
func (s *Store) thinDeleteStep(ctx context.Context, d *ThinRunDay, local, cluster string, now time.Time) string {
	if d.Target >= len(d.Targets) {
		rows, bytes, err := s.thinParts(ctx, d.Partition)
		if err != nil {
			return "sonuç ölçülemedi: " + err.Error()
		}
		d.SpansAfter, d.BytesAfter = rows, bytes
		d.Stage, d.DoneAt, d.Err, d.Attempts, d.NextAt = thinStageDone, now.UnixMilli(), "", 0, 0
		log.Printf("[trace-thinning] %s bitti: %d → %d span, %s → %s", d.Partition, d.SpansBefore, rows, humanBytes(d.BytesBefore), humanBytes(bytes))
		return ""
	}
	target := d.Targets[d.Target]
	j := SkipMatJob{Local: target, Cluster: cluster}
	if d.IssuedAt > 0 {
		pend, done, fail, err := s.thinMutationProbe(ctx, target, cluster, d.RunID)
		issued := time.UnixMilli(d.IssuedAt)
		switch {
		case err != nil:
			return "mutasyon durumu okunamadı: " + err.Error()
		case fail != "":
			// Öldürülmez: ClickHouse kendisi yeniden dener; biz yalnız söyleriz.
			d.Err = "ClickHouse mutasyonu hata veriyor: " + fail
			return ""
		case pend > 0:
			if now.Sub(issued) > thinStallAfter {
				d.Err = "mutasyon 12 saattir bitmedi (system.mutations)"
			}
			return ""
		case done == 0 && now.Sub(issued) < thinMutationStale:
			return "" // ON CLUSTER kuyruğu henüz dağıtmadı
		case done == 0:
			thinFail(d, "mutasyon system.mutations'ta görünmedi (DDL kuyruğu?)", now)
			return ""
		case s.thinHostsBehind(ctx, cluster, done) && now.Sub(issued) < thinMutationStale:
			return ""
		}
		d.Target++
		d.IssuedAt, d.Attempts, d.Err = 0, 0, ""
		return ""
	}
	if ok, err := s.skipMatPartitionExists(ctx, j, d.Partition); err != nil {
		return "partition durumu okunamadı: " + err.Error()
	} else if !ok {
		d.Target++
		return ""
	}
	// Önceki denemenin mutasyonu yaşıyorsa ikincisi gönderilmez, o izlenir.
	if pend, done, _, err := s.thinMutationProbe(ctx, target, cluster, d.RunID); err != nil {
		return "mutasyon durumu okunamadı: " + err.Error()
	} else if pend+done > 0 {
		d.IssuedAt = now.UnixMilli()
		return ""
	}
	if reason := s.skipMatThrottle(ctx, j); reason != "" {
		return reason
	}
	if !chObjRe.MatchString(s.cfg.Database) || !skipMatPartRe.MatchString(d.Partition) || len(d.Partition) != 8 || d.Percent < 1 || d.Percent > 100 {
		thinFail(d, "beklenmeyen veritabanı / partition / yüzde", now)
		return ""
	}
	qctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	if err := s.conn.Exec(qctx, thinDeleteSQL(target, s.onCluster(), s.cfg.Database, d.Partition, d.Percent, d.RunID)); err != nil {
		thinFail(d, target+": "+err.Error(), now)
		return ""
	}
	d.IssuedAt, d.Err = now.UnixMilli(), ""
	log.Printf("[trace-thinning] %s: %s gönderildi (%%%d kalır)", d.Partition, target, d.Percent)
	return ""
}

func (s *Store) thinMutationProbe(ctx context.Context, target, cluster, runID string) (pend, done uint64, fail string, err error) {
	err = s.conn.QueryRow(ctx, `SELECT countIf(NOT is_done), countIf(is_done),
			anyIf(latest_fail_reason, latest_fail_reason != '' AND NOT is_done)
		FROM `+skipMatSrc(cluster, "mutations")+`
		WHERE database = currentDatabase() AND table = ? AND position(command, ?) > 0
		SETTINGS max_execution_time = 10, skip_unavailable_shards = 0`, target, runID).Scan(&pend, &done, &fail)
	return
}

// thinHostsBehind — mutasyonu henüz hiç görmemiş sunucu var mı.
func (s *Store) thinHostsBehind(ctx context.Context, cluster string, done uint64) bool {
	if cluster == "" {
		return false
	}
	var hosts uint64
	if err := s.conn.QueryRow(ctx, `SELECT count() FROM system.clusters WHERE cluster = ? LIMIT 1`, cluster).Scan(&hosts); err != nil {
		return true
	}
	return done < hosts
}

// ── API görünümü ─────────────────────────────────────────────────────────

// ThinRunView — kartın "gerçek inceltme" bölümü.
type ThinRunView struct {
	Days       []ThinRunDay `json:"days"` // yeni → eski
	Active     string       `json:"active,omitempty"`
	DoneDays   int          `json:"doneDays"`
	BytesSaved uint64       `json:"bytesSaved"`
	Note       string       `json:"note,omitempty"`
	LastError  string       `json:"lastError,omitempty"`
}

// thinRunView — SAF: yeni → eski sıralı görünüm + toplam.
func thinRunView(st ThinRunState) ThinRunView {
	v := ThinRunView{Days: []ThinRunDay{}, Note: st.Note}
	days := append([]ThinRunDay(nil), st.Days...)
	for i := 1; i < len(days); i++ {
		for j := i; j > 0 && days[j].Partition > days[j-1].Partition; j-- {
			days[j], days[j-1] = days[j-1], days[j]
		}
	}
	for _, d := range days {
		d.Targets, d.RunID = nil, ""
		v.Days = append(v.Days, d)
		if d.active() && v.Active == "" {
			v.Active = d.Partition
		}
		if d.Err != "" && v.LastError == "" {
			v.LastError = d.Partition + ": " + d.Err
		}
		if d.Stage == thinStageDone {
			v.DoneDays++
			if d.BytesBefore > d.BytesAfter {
				v.BytesSaved += d.BytesBefore - d.BytesAfter
			}
		}
	}
	return v
}
