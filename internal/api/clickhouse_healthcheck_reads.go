package api

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// clickhouse_healthcheck_reads.go — sağlık kontrolünün ölçümleri. Zaten bir
// okuyucusu olan konu ondan alınır (disk, replika, MV, DDL, spool, shard
// politikası, node iş dağılımı); burada yalnız eksik olan sorgular var. Hepsi
// system.* tablolarını küme kipinde BÜTÜN replikalardan okur (chMeasureSource),
// LIMIT + max_execution_time taşır ve hiçbir şey değiştirmez. Cevap vermeyen
// düğüm atlanır (skip_unavailable_shards, hcRun ctx'i) ve hcCover onu adıyla
// söyler.

// hcEnv — bir koşunun girdileri.
type hcEnv struct {
	cluster, db string
	health      *chstore.ReplicaHealth
	shardOf     map[string]int
}

// hcResult — hüküm + bu ölçümde görülen düğümler. seen nil ise yalnız düğüm
// listesi (ReplicaHealth) esas alınır: satır dönmemesi "sorun yok" demektir.
type hcResult struct {
	check CHCheck
	seen  map[string]bool
	// local: ölçüm düğümlere yayılmıyor, düğüm kapsamı aranmaz.
	local bool
}

func hcFail(what string, err error) hcResult {
	return hcResult{local: true, check: unmeasured(what+" okunamadı: "+shortErr(err), "Kontrolü yeniden çalıştırın; sürerse hata metnini DBA ile paylaşın.")}
}

func shortErr(err error) string {
	s := strings.Join(strings.Fields(err.Error()), " ")
	if rs := []rune(s); len(rs) > 200 {
		return string(rs[:200]) + "…"
	}
	return s
}

// hcSQL — ayrıntıda gösterilen metin (girinti sadeleşir).
func hcSQL(q string) string {
	lines := strings.Split(strings.Trim(q, "\n"), "\n")
	for i := range lines {
		lines[i] = strings.TrimPrefix(strings.TrimPrefix(lines[i], "\t\t"), "\t")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// scanRows — sorguyu koşar, her satır için fn'i çağırır.
func (s *Server) scanRows(ctx context.Context, q string, args []any, fn func(scan func(...any) error) error) error {
	rows, err := s.store.Conn().Query(ctx, q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := fn(rows.Scan); err != nil {
			return err
		}
	}
	return rows.Err()
}

// ── Disk ────────────────────────────────────────────────────────────

func (s *Server) hcDisk(ctx context.Context, e hcEnv) hcResult {
	disks, err := s.store.DiskStats(ctx)
	if err != nil {
		return hcFail("disk bilgisi", err)
	}
	in, q := s.readSpanOutlook(ctx, e)
	c := diskVerdict(disks, s.store.GetSelfHealth(ctx).DiskEtaDays, computeSpanOutlook(in, disks))
	if q != "" {
		c.SQL = append(c.SQL, q)
	}
	r := hcResult{check: c, seen: map[string]bool{}}
	for _, d := range disks {
		r.seen[d.Host] = true
	}
	return r
}

// hcFillPartsSQL — düğüm × sahip bayt. Kullanıcı tablolarının adı istenmez
// (yalnız veritabanı); ClickHouse'un kendi kayıt tabloları adıyla gelir.
func hcFillPartsSQL(cluster string) string {
	return `
		SELECT hostName() AS host,
		       multiIf(NOT active, 'inactive',
		               database = ? AND startsWith(table, '.inner'), 'hidden',
		               database = ?, 'ours',
		               database = 'system', 'system', 'other') AS owner,
		       multiIf(owner = 'system', table, owner = 'other', database, '') AS name,
		       sum(bytes_on_disk) AS bytes
		FROM ` + chMeasureSource(cluster, "system.parts") + `
		GROUP BY host, owner, name
		ORDER BY bytes DESC
		LIMIT 2000
		SETTINGS max_execution_time = 10`
}

func hcDetachedSQL(cluster string) string {
	return `
		SELECT hostName() AS host, sum(bytes_on_disk) AS bytes
		FROM ` + chMeasureSource(cluster, "system.detached_parts") + `
		GROUP BY host
		LIMIT 64
		SETTINGS max_execution_time = 8`
}

func hcSpoolBytesSQL(cluster string) string {
	return `
		SELECT hostName() AS host, sum(data_compressed_bytes + broken_data_compressed_bytes) AS bytes
		FROM ` + chMeasureSource(cluster, "system.distribution_queue") + `
		GROUP BY host
		LIMIT 64
		SETTINGS max_execution_time = 5`
}

// hcAllTablesSQL — sunucunun kendi saydığı aktif parça toplamı. system.parts
// yalnız kullanıcının görebildiği tabloları listeler; bu sayaç hepsini kapsar,
// aradaki fark "Coremetry'nin göremediği tablolar"dır.
func hcAllTablesSQL(cluster string) string {
	return `
		SELECT hostName() AS host, toUInt64(max(value)) AS bytes
		FROM ` + chMeasureSource(cluster, "system.asynchronous_metrics") + `
		WHERE metric = 'TotalBytesOfMergeTreeTables'
		GROUP BY host
		LIMIT 64
		SETTINGS max_execution_time = 5`
}

// hcUnseenRows — SAF: sayaç − görülen aktif parçalar. Sayaç dakikada bir
// tazelenir; toplamın %2'sinden küçük fark gürültüdür.
func hcUnseenRows(all map[string]uint64, rows []fillRow) []fillRow {
	active := map[string]uint64{}
	for _, r := range rows {
		switch r.Owner {
		case "ours", "hidden", "system", "other":
			active[r.Host] += r.Bytes
		}
	}
	var out []fillRow
	for h, n := range all {
		if a, ok := active[h]; ok && n > a && n-a > n/50 {
			out = append(out, fillRow{Host: h, Owner: "unseen", Bytes: n - a})
		}
	}
	return out
}

func (s *Server) hcDiskFill(ctx context.Context, e hcEnv) hcResult {
	disks, err := s.store.DiskStats(ctx)
	if err != nil {
		return hcFail("disk bilgisi", err)
	}
	var rows []fillRow
	seen := map[string]bool{}
	q := hcFillPartsSQL(e.cluster)
	if err := s.scanRows(ctx, q, []any{e.db, e.db}, func(scan func(...any) error) error {
		var r fillRow
		if err := scan(&r.Host, &r.Owner, &r.Name, &r.Bytes); err != nil {
			return err
		}
		seen[r.Host] = true
		rows = append(rows, r)
		return nil
	}); err != nil {
		return hcFail("tablo boyutları", err)
	}
	var notes []string
	sqls := []string{hcSQL(q)}
	for _, x := range []struct{ owner, what, sql string }{
		{"detached", "Ayrılmış (detached) parçaların boyu", hcDetachedSQL(e.cluster)},
		{"spool", "Gönderilmeyi bekleyen insert'lerin boyu", hcSpoolBytesSQL(e.cluster)},
	} {
		sqls = append(sqls, hcSQL(x.sql))
		if err := s.scanRows(ctx, x.sql, nil, func(scan func(...any) error) error {
			r := fillRow{Owner: x.owner}
			if err := scan(&r.Host, &r.Bytes); err != nil {
				return err
			}
			if r.Bytes > 0 && seen[r.Host] {
				rows = append(rows, r)
			}
			return nil
		}); err != nil {
			notes = append(notes, x.what+" okunamadı; varsa \"hiçbir tabloya ait görünmeyen alan\"ın içindedir: "+shortErr(err))
		}
	}
	all := map[string]uint64{}
	aq := hcAllTablesSQL(e.cluster)
	sqls = append(sqls, hcSQL(aq))
	if err := s.scanRows(ctx, aq, nil, func(scan func(...any) error) error {
		var h string
		var n uint64
		if err := scan(&h, &n); err != nil {
			return err
		}
		all[h] = n
		return nil
	}); err != nil {
		notes = append(notes, "Coremetry'nin göremediği tablo olup olmadığı okunamadı: "+shortErr(err))
	}
	rows = append(rows, hcUnseenRows(all, rows)...)
	// Tek düğümde DiskStats host adı vermez.
	if e.cluster == "" {
		for i := range disks {
			for h := range seen {
				disks[i].Host = h
			}
		}
	}
	c := diskFillVerdict(disks, rows, notes)
	c.SQL = sqls
	return hcResult{check: s.readFillTables(ctx, e, c, disks), seen: seen}
}

func (s *Server) hcSpacePlan(ctx context.Context, _ hcEnv) hcResult {
	st, err := s.store.ThinningStatus(ctx)
	if err != nil {
		return hcFail("trace inceltme ayarı", err)
	}
	return hcResult{check: spacePlanVerdict(st), local: true}
}

// ── Replikasyon ─────────────────────────────────────────────────────

func hcReplicasSQL(cluster string) string {
	return `
		SELECT hostName() AS host, table,
		       toUInt8(is_readonly) AS ro, toUInt8(is_session_expired) AS expired,
		       toUInt64(absolute_delay) AS delay_s, toUInt64(queue_size) AS queue
		FROM ` + chMeasureSource(cluster, "system.replicas") + `
		WHERE database = ? AND (is_readonly OR is_session_expired OR absolute_delay > 0 OR queue_size > 0)
		ORDER BY ro DESC, expired DESC, delay_s DESC, queue DESC
		LIMIT 500
		SETTINGS max_execution_time = 8`
}

// hcQueueSQL — her düğüm × tablonun EN ESKİ kuyruk işi ve bekleme sebebi.
func hcQueueSQL(cluster string) string {
	return `
		SELECT hostName() AS host, table, toString(type) AS entry_type,
		       toInt64(toUnixTimestamp(now())) - toInt64(toUnixTimestamp(create_time)) AS age_s,
		       toUInt64(num_tries) AS tries, toUInt64(num_postponed) AS postponed,
		       postpone_reason, last_exception, toUInt8(is_currently_executing) AS executing
		FROM ` + chMeasureSource(cluster, "system.replication_queue") + `
		WHERE database = ?
		ORDER BY create_time
		LIMIT 1 BY host, table
		LIMIT 500
		SETTINGS max_execution_time = 8`
}

func (s *Server) hcReplication(ctx context.Context, e hcEnv) hcResult {
	var rows []replRow
	q := hcReplicasSQL(e.cluster)
	if err := s.scanRows(ctx, q, []any{e.db}, func(scan func(...any) error) error {
		var r replRow
		var ro, exp uint8
		if err := scan(&r.Host, &r.Table, &ro, &exp, &r.DelayS, &r.Queue); err != nil {
			return err
		}
		r.ReadOnly, r.SessionExpired = ro == 1, exp == 1
		rows = append(rows, r)
		return nil
	}); err != nil {
		return hcFail("replika durumu", err)
	}
	at := map[string]int{}
	for i, r := range rows {
		at[r.Host+"\x00"+r.Table] = i
	}
	qq := hcQueueSQL(e.cluster)
	qerr := s.scanRows(ctx, qq, []any{e.db}, func(scan func(...any) error) error {
		var h, t, typ, why, exc string
		var age int64
		var tries, post uint64
		var ex uint8
		if err := scan(&h, &t, &typ, &age, &tries, &post, &why, &exc, &ex); err != nil {
			return err
		}
		if i, ok := at[h+"\x00"+t]; ok {
			r := &rows[i]
			r.HasEntry, r.EntryType, r.OldestS = true, typ, age
			r.Tries, r.Postponed, r.Postpone, r.LastEx, r.Executing = tries, post, why, exc, ex == 1
		}
		return nil
	})
	c := replicationVerdict(rows)
	if qerr != nil {
		c.Details = append(c.Details, "Kuyruktaki işlerin sebebi okunamadı: "+shortErr(qerr))
	}
	c.SQL = []string{hcSQL(q), hcSQL(qq)}
	return hcResult{check: c}
}

func (s *Server) hcReplicaDiff(ctx context.Context, _ hcEnv) hcResult {
	rep, err := s.store.ReplicaConsistency(ctx)
	if err != nil {
		return hcFail("kopyaların parça listesi", err)
	}
	return hcResult{check: replicaDiffVerdict(rep)}
}

// ── Parçalar ────────────────────────────────────────────────────────

func hcPartsSQL(cluster string) string {
	return `
		SELECT host, database, table, argMax(partition, pp) AS worst, max(pp) AS parts
		FROM (
		  SELECT hostName() AS host, database, table, partition, count() AS pp
		  FROM ` + chMeasureSource(cluster, "system.parts") + `
		  WHERE active
		  GROUP BY host, database, table, partition
		)
		GROUP BY host, database, table
		ORDER BY parts DESC, host
		LIMIT 200
		SETTINGS max_execution_time = 8`
}

// partLimit — parts_to_delay_insert / parts_to_throw_insert (0 = kapalı).
type partLimit struct{ delay, throw uint64 }

// partLimits — sunucu ayarı (tablo sınıfı başına) + tablonun kendi SETTINGS'i.
type partLimits struct {
	server map[string]partLimit // host|düz ya da host|replicated
	engine map[string]string    // host|db|tablo → engine_full
}

func (l partLimits) of(host, db, table string) partLimit {
	eng := l.engine[host+"\x00"+db+"\x00"+table]
	kind := "plain"
	if strings.HasPrefix(eng, "Replicated") {
		kind = "replicated"
	}
	lim, ok := l.server[host+"\x00"+kind]
	if !ok {
		lim = l.server[host+"\x00plain"]
	}
	if v, ok := engineSetting(eng, "parts_to_delay_insert"); ok {
		lim.delay = v
	}
	if v, ok := engineSetting(eng, "parts_to_throw_insert"); ok {
		lim.throw = v
	}
	return lim
}

var engineSettingRe = regexp.MustCompile(`\b(parts_to_delay_insert|parts_to_throw_insert)\s*=\s*(\d+)`)

func engineSetting(engineFull, name string) (uint64, bool) {
	for _, m := range engineSettingRe.FindAllStringSubmatch(engineFull, -1) {
		if m[1] == name {
			v, err := strconv.ParseUint(m[2], 10, 64)
			return v, err == nil
		}
	}
	return 0, false
}

func hcLimitsSQL(cluster, table string) string {
	return `
		SELECT hostName() AS host, name, toUInt64OrZero(value) AS v
		FROM ` + chMeasureSource(cluster, table) + `
		WHERE name IN ('parts_to_delay_insert', 'parts_to_throw_insert')
		LIMIT 200
		SETTINGS max_execution_time = 5`
}

func hcEnginesSQL(cluster string) string {
	return `
		SELECT hostName() AS host, database, name, engine_full
		FROM ` + chMeasureSource(cluster, "system.tables") + `
		WHERE engine LIKE 'Replicated%' OR engine_full LIKE '%parts_to_%_insert%'
		LIMIT 20000
		SETTINGS max_execution_time = 8`
}

// readPartLimits — sınırlar; okunamayan kaynak sınırı "bilinmiyor" (0) bırakır.
func (s *Server) readPartLimits(ctx context.Context, cluster string) (partLimits, []string) {
	l := partLimits{server: map[string]partLimit{}, engine: map[string]string{}}
	var notes []string
	for _, x := range []struct{ kind, table string }{
		{"plain", "system.merge_tree_settings"}, {"replicated", "system.replicated_merge_tree_settings"},
	} {
		if err := s.scanRows(ctx, hcLimitsSQL(cluster, x.table), nil, func(scan func(...any) error) error {
			var h, name string
			var v uint64
			if err := scan(&h, &name, &v); err != nil {
				return err
			}
			k := h + "\x00" + x.kind
			lim := l.server[k]
			if name == "parts_to_delay_insert" {
				lim.delay = v
			} else {
				lim.throw = v
			}
			l.server[k] = lim
			return nil
		}); err != nil {
			notes = append(notes, "Parça sınırı okunamadı ("+x.table+"): "+shortErr(err))
		}
	}
	if err := s.scanRows(ctx, hcEnginesSQL(cluster), nil, func(scan func(...any) error) error {
		var h, db, t, e string
		if err := scan(&h, &db, &t, &e); err != nil {
			return err
		}
		l.engine[h+"\x00"+db+"\x00"+t] = e
		return nil
	}); err != nil {
		notes = append(notes, "Tabloların kendi parça sınırı okunamadı, sunucu ayarı kullanıldı: "+shortErr(err))
	}
	return l, notes
}

func (s *Server) readParts(ctx context.Context, cluster string) ([]partRow, []string, error) {
	var rows []partRow
	if err := s.scanRows(ctx, hcPartsSQL(cluster), nil, func(scan func(...any) error) error {
		var r partRow
		if err := scan(&r.Host, &r.Database, &r.Table, &r.Partition, &r.Parts); err != nil {
			return err
		}
		rows = append(rows, r)
		return nil
	}); err != nil {
		return nil, nil, err
	}
	lim, notes := s.readPartLimits(ctx, cluster)
	for i := range rows {
		l := lim.of(rows[i].Host, rows[i].Database, rows[i].Table)
		rows[i].Delay, rows[i].Throw = l.delay, l.throw
	}
	return rows, notes, nil
}

func hcInsertHourSQL(cluster string) string {
	return `
		SELECT hostName() AS host,
		       toUInt64(sum(ProfileEvent_DelayedInserts)) AS delayed,
		       toUInt64(sum(ProfileEvent_RejectedInserts)) AS rejected
		FROM ` + chMeasureSource(cluster, "system.metric_log") + `
		WHERE event_date >= toDate(now() - INTERVAL 1 HOUR) AND event_time >= now() - INTERVAL 1 HOUR
		GROUP BY host
		LIMIT 64
		SETTINGS max_execution_time = 8`
}

func hcInsertNowSQL(cluster string) string {
	return `
		SELECT hostName() AS host, toUInt64(greatest(sum(value), 0)) AS v
		FROM ` + chMeasureSource(cluster, "system.metrics") + `
		WHERE metric = 'DelayedInserts'
		GROUP BY host
		LIMIT 64
		SETTINGS max_execution_time = 5`
}

func (s *Server) hcParts(ctx context.Context, e hcEnv) hcResult {
	rows, notes, err := s.readParts(ctx, e.cluster)
	if err != nil {
		return hcFail("parça listesi", err)
	}
	evs := map[string]*insertEvents{}
	var order []string
	if err := s.scanRows(ctx, chMeasureEventsQuery(e.cluster), nil, func(scan func(...any) error) error {
		var v insertEvents
		var ins, merged uint64
		if err := scan(&v.Host, &v.UptimeS, &v.Delayed, &v.Rejected, &ins, &merged); err != nil {
			return err
		}
		evs[v.Host] = &v
		order = append(order, v.Host)
		return nil
	}); err != nil {
		notes = append(notes, "Insert sayaçları okunamadı: "+shortErr(err))
	}
	if err := s.scanRows(ctx, hcInsertHourSQL(e.cluster), nil, func(scan func(...any) error) error {
		var h string
		var d, r uint64
		if err := scan(&h, &d, &r); err != nil {
			return err
		}
		if v := evs[h]; v != nil {
			v.HourKnown, v.HourDelayed, v.HourRejected = true, d, r
		}
		return nil
	}); err != nil {
		notes = append(notes, "Son bir saatin insert sayaçları okunamadı (metric_log): "+shortErr(err))
	}
	if err := s.scanRows(ctx, hcInsertNowSQL(e.cluster), nil, func(scan func(...any) error) error {
		var h string
		var n uint64
		if err := scan(&h, &n); err != nil {
			return err
		}
		if v := evs[h]; v != nil {
			v.NowDelayed = n
		}
		return nil
	}); err != nil {
		notes = append(notes, "Şu an yavaşlatılan insert sayısı okunamadı: "+shortErr(err))
	}
	list := make([]insertEvents, 0, len(order))
	seen := map[string]bool{}
	for _, h := range order {
		list = append(list, *evs[h])
		seen[h] = true
	}
	if len(order) == 0 {
		for _, r := range rows {
			seen[r.Host] = true
		}
	}
	c := partsVerdict(rows, list, notes)
	c.SQL = []string{hcSQL(hcPartsSQL(e.cluster)), hcSQL(hcLimitsSQL(e.cluster, "system.merge_tree_settings")), hcSQL(chMeasureEventsQuery(e.cluster)), hcSQL(hcInsertHourSQL(e.cluster))}
	return hcResult{check: c, seen: seen}
}

// ── Birleştirmeler ──────────────────────────────────────────────────

const hcMergeRows = 2000

func hcMergesSQL(cluster string) string {
	return fmt.Sprintf(`
		SELECT hostName() AS host, table, elapsed, progress,
		       toUInt64(total_size_bytes_compressed) AS bytes, toUInt8(is_mutation) AS mutation
		FROM %s
		ORDER BY elapsed DESC
		LIMIT %d
		SETTINGS max_execution_time = 5`, chMeasureSource(cluster, "system.merges"), hcMergeRows)
}

func hcPoolSQL(cluster string) string {
	return `
		SELECT hostName() AS host,
		       toInt64(sumIf(value, metric = 'BackgroundMergesAndMutationsPoolTask')) AS busy,
		       toInt64(sumIf(value, metric = 'BackgroundMergesAndMutationsPoolSize')) AS size
		FROM ` + chMeasureSource(cluster, "system.metrics") + `
		GROUP BY host
		ORDER BY host
		LIMIT 64
		SETTINGS max_execution_time = 5`
}

func (s *Server) hcMerges(ctx context.Context, e hcEnv) hcResult {
	var rows []mergeRow
	q := hcMergesSQL(e.cluster)
	if err := s.scanRows(ctx, q, nil, func(scan func(...any) error) error {
		var m mergeRow
		var mut uint8
		if err := scan(&m.Host, &m.Table, &m.ElapsedS, &m.Progress, &m.Bytes, &mut); err != nil {
			return err
		}
		m.Mutation = mut == 1
		rows = append(rows, m)
		return nil
	}); err != nil {
		return hcFail("süren birleştirmeler", err)
	}
	var notes []string
	if err := s.scanRows(ctx, hcPoolSQL(e.cluster), nil, func(scan func(...any) error) error {
		var h string
		var busy, size int64
		if err := scan(&h, &busy, &size); err != nil {
			return err
		}
		if size > 0 {
			notes = append(notes, fmt.Sprintf("%s: birleştirme için %d iş yerinin %d tanesi dolu", h, size, busy))
		}
		return nil
	}); err != nil {
		notes = append(notes, "Birleştirme iş yerleri okunamadı: "+shortErr(err))
	}
	c := mergesVerdict(rows, len(rows) >= hcMergeRows, notes)
	c.SQL = []string{hcSQL(q)}
	return hcResult{check: c}
}

// ── Yük ─────────────────────────────────────────────────────────────

// hcCPUSQL — son bir saatte ClickHouse sürecinin ortalama çekirdeği. Kolonlar
// server_stats.go applyServerProcessCPU ile aynı; bölen satırların kapsadığı
// süredir (toplama aralığı 1 sn olmayabilir, sunucu yeni açılmış olabilir).
func hcCPUSQL(cluster string) string {
	return `
		SELECT hostName() AS host,
		       sum(ProfileEvent_UserTimeMicroseconds + ProfileEvent_SystemTimeMicroseconds) / 1e6
		         / greatest(dateDiff('second', min(event_time), max(event_time)), 1) AS cores
		FROM ` + chMeasureSource(cluster, "system.metric_log") + `
		WHERE event_date >= toDate(now() - INTERVAL 1 HOUR) AND event_time >= now() - INTERVAL 1 HOUR
		GROUP BY host
		HAVING count() > 1
		LIMIT 64
		SETTINGS max_execution_time = 8`
}

func (s *Server) hcLoad(ctx context.Context, e hcEnv) hcResult {
	seen := map[string]bool{}
	var rows []loadRow
	add := func(h string, cores float64) {
		seen[h] = true
		rows = append(rows, loadRow{Host: h, Shard: e.shardOf[h], Cores: finite(cores)})
	}
	period, q := "son bir saat", hcCPUSQL(e.cluster)
	err := s.scanRows(ctx, q, nil, func(scan func(...any) error) error {
		var h string
		var v float64
		if err := scan(&h, &v); err != nil {
			return err
		}
		add(h, v)
		return nil
	})
	var extra []string
	fromLog := err == nil && len(rows) > 0
	if !fromLog {
		rows, seen = nil, map[string]bool{}
		period = "sunucular açıldığından beri ortalama"
		extra = append(extra, "Son bir saatin sayaçları okunamadı (metric_log), açılıştan beri biriken sayaç kullanıldı; yeni açılmış sunucuda yanıltıcı olabilir.")
	}
	work := nodeWorkQuery(e.cluster)
	if werr := s.scanRows(ctx, work, nil, func(scan func(...any) error) error {
		var n CHNodeWork
		if err := scan(&n.Host, &n.UptimeS, &n.CPUMicros, &n.MergeMillis, &n.InsertedRows, &n.PartFetches, &n.SelectedBytes, &n.MergesLaunched); err != nil {
			return err
		}
		if n.UptimeS == 0 {
			return nil
		}
		up := float64(n.UptimeS)
		extra = append(extra, fmt.Sprintf("%s, açıldığından beri (%s): saniyede %s satır yazma, %s okuma; birleştirmede ortalama %s iş parçacığı",
			n.Host, trDur(up), trCount(uint64(float64(n.InsertedRows)/up)), trBytes(uint64(float64(n.SelectedBytes)/up)), trDec(float64(n.MergeMillis)/1000/up, 1)))
		if !fromLog {
			add(n.Host, float64(n.CPUMicros)/1e6/up)
		}
		return nil
	}); werr != nil {
		extra = append(extra, "İş sayaçları okunamadı: "+shortErr(werr))
		if !fromLog {
			return hcFail("işlemci sayaçları", werr)
		}
	}
	c := loadVerdict(rows, period, extra)
	c.SQL = []string{hcSQL(q), hcSQL(work)}
	return hcResult{check: c, seen: seen}
}

// ── MV, DDL, spool ──────────────────────────────────────────────────

func (s *Server) hcMVs(ctx context.Context, _ hcEnv) hcResult {
	r, err := s.store.MVAdminReport(ctx)
	if err != nil {
		return hcFail("özet tablo listesi", err)
	}
	return hcResult{check: mvVerdict(r)}
}

func (s *Server) hcDDL(ctx context.Context, _ hcEnv) hcResult {
	h, err := s.store.GetDDLQueueHealth(ctx)
	if err != nil {
		return hcFail("şema değişikliği kuyruğu", err)
	}
	return hcResult{check: ddlVerdict(h), local: true}
}

func (s *Server) hcSpool(ctx context.Context, _ hcEnv) hcResult {
	return hcResult{check: spoolVerdict(s.store.CollectDistributionQueue(ctx))}
}

// ── Yavaş sorgular ──────────────────────────────────────────────────

// hcSlowSQL — is_initial_query süzgeci sayımdadır, WHERE'de değil: hiç giriş
// noktası olmayan düğüm de satır döner ve "kayıt kapalı" sanılmaz. Yarıda
// kesilen (zaman aşımı, bellek) sorgu da sayılır: yalnız bitenlere bakmak, her
// sorgunun zaman aşımına düştüğü sunucuyu sağlıklı gösterirdi.
func hcSlowSQL(cluster string) string {
	return `
		SELECT hostName() AS host,
		       countIf(is_initial_query AND query_kind = 'Select') AS selects,
		       countIf(is_initial_query AND query_kind = 'Select' AND query_duration_ms > 500) AS slow,
		       toFloat64(maxIf(query_duration_ms, is_initial_query AND query_kind = 'Select')) AS max_ms
		FROM ` + chMeasureSource(cluster, "system.query_log") + `
		WHERE type IN ('QueryFinish', 'ExceptionWhileProcessing')
		  AND event_date >= toDate(now() - INTERVAL 1 HOUR) AND event_time >= now() - INTERVAL 1 HOUR
		GROUP BY host
		LIMIT 64
		SETTINGS max_execution_time = 8`
}

func (s *Server) hcSlow(ctx context.Context, e hcEnv) hcResult {
	q := hcSlowSQL(e.cluster)
	var rows []slowRow
	seen := map[string]bool{}
	if err := s.scanRows(ctx, q, nil, func(scan func(...any) error) error {
		var r slowRow
		if err := scan(&r.Host, &r.Selects, &r.Slow, &r.MaxMs); err != nil {
			return err
		}
		seen[r.Host] = true
		rows = append(rows, r)
		return nil
	}); err != nil {
		return hcResult{local: true, check: CHCheck{State: hcUnmeasured, SQL: []string{hcSQL(q)}, Todo: slowLogTodo,
			Sentence: "Ölçülemedi: sorgu kaydı (query_log) kapalı ya da okunamıyor.", Details: []string{shortErr(err)}}}
	}
	c := slowVerdict(rows)
	c.SQL = []string{hcSQL(q)}
	if len(rows) == 0 {
		return hcResult{check: c, local: true}
	}
	return hcResult{check: c, seen: seen}
}

// ── Shard anahtarı ──────────────────────────────────────────────────

func hcDistributedSQL(cluster string) string {
	return `
		SELECT hostName() AS host, name, engine_full
		FROM ` + chMeasureSource(cluster, "system.tables") + `
		WHERE database = ? AND engine = 'Distributed'
		LIMIT 5000
		SETTINGS max_execution_time = 8`
}

func (s *Server) hcShardKey(ctx context.Context, e hcEnv) hcResult {
	q := hcDistributedSQL(e.cluster)
	real := map[string]map[string]string{}
	if err := s.scanRows(ctx, q, []any{e.db}, func(scan func(...any) error) error {
		var h, name, eng string
		if err := scan(&h, &name, &eng); err != nil {
			return err
		}
		if real[h] == nil {
			real[h] = map[string]string{}
		}
		real[h][name] = chstore.ParseDistributedShardKey(eng)
		return nil
	}); err != nil {
		return hcFail("Distributed tablo tanımları", err)
	}
	c := shardKeyVerdict(s.store.ShardPolicy(), chstore.DefaultShardPolicy(), real)
	c.SQL = []string{hcSQL(q)}
	return hcResult{check: c}
}

// hcCheckLimit — kontrol başına süre: en ağırı (parça listesi, küme geneli)
// sağlıklı kümede birkaç saniyedir.
const hcCheckLimit = 15 * time.Second
