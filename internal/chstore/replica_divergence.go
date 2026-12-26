package chstore

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// replica_divergence.go — replika farkı kuralı (2026-12-26).
//
// Eski kural aynı partition'ın SATIR sayılarını kıyaslıyordu. Prod'da alarm üç
// dakika içinde bir shard'dan ötekine geçti: (1) hâlâ yazılan partition de
// kıyaslanıyordu, (2) Replacing / Aggregating tablolarda satır sayısı merge
// ile azalır; iki replika aynı veriyi farklı merge aşamasında farklı satırla
// gösterir, (3) "kuyruk boş" deniyordu ama bakılan eşik 1000'di.
//
// Yeni kural satırı değil PARÇAYI kıyaslar. Aynı ZooKeeper yolundaki iki
// replikanın parçaları aynı blok numaralarını kullanır (min_block..max_block),
// motor ne olursa olsun. Merge blok aralığını korur. Dolayısıyla:
//   - bir replikadaki parçanın aralığına ötekinde HİÇBİR parça değmiyorsa o
//     veri ötekinde yoktur: kayıp;
//   - eşin parçaları bu aralığın içinde kalıyor ama toplam satırları daha AZSA
//     yine kayıptır: merge satırı yalnız azaltır (Replacing / Aggregating) ya
//     da korur, birleşmemiş hal birleşmişten az satır tutamaz. Kaybolan
//     parçanın yerine boş parça konması da bu şekli üretir. Mutasyon sürümü
//     farklıysa (silen mutasyon bir tarafta bitmiş) satır kıyaslanmaz;
//   - geri kalanda yalnız merge aşaması farklıdır: kayıp değil.
// Yalnız kapanmış partition'a, yerleşmiş parçaya ve o partition için iki
// tarafta da kuyruk boşken hükmedilir. Tablonun TÜM kuyruğunun boş olması
// aranmaz: yoğun tabloda kuyruk hiç sıfır olmaz ve gerçek kayıp görünmezdi.
//
// İki okuma: rapor zaten okuduğu system.parts'tan partition başına bir parmak
// izi alır; ayrıntı yalnız parmak izi farklı olanlar için okunur.

const (
	// Kapanma payı: collector tamponu ve yeniden deneme bitmiş partition'a
	// geç veri getirebilir. Saatlikte bir saat, günlükte üç saat, aylıkta bir
	// gün. Pay dolduktan sonra gelen veri ayrıca parça yaşıyla elenir.
	divergeMarginHour  = time.Hour
	divergeMarginDay   = 3 * time.Hour
	divergeMarginMonth = 24 * time.Hour
	// Kapanmış partition'da parça en az bu kadar eskiyse karşıda aranır:
	// ReplicaDelayBadS ile aynı sınır (replika bundan geç kalmışsa zaten geride).
	divergeSettle = time.Duration(ReplicaDelayBadS) * time.Second
	// Partition'sız (ya da takvimi okunamayan) tablo hiç kapanmaz; orada
	// yalnız bir saattir duran parçaya bakılır.
	divergeSettleOpen = time.Hour
	// Ayrıntı okumasının tavanları. Aşılırsa hüküm verilmez, not düşülür:
	// yarım parça listesi sahte kayıp üretir.
	divergeMaxPartitions = 200
	divergeMaxPartRows   = 50000
	divergeMaxQueueRows  = 20000
)

// replicaPart — bir aktif parça.
type replicaPart struct {
	Name     string
	Min, Max int64 // blok aralığı
	Rows     uint64
	AgeS     int64
}

// ReplicaLoss — bir shard'da bir partition'ın bir replikada eksik kısmı.
type ReplicaLoss struct {
	Partition string
	Host      string // eksik olan
	Peer      string // veriyi tutan
	Parts     int
	Rows      uint64
	Pct       float64
}

// partitionJudge — SAF: partition kıyaslanabilir mi, parça ne kadar yerleşmiş
// olmalı. now: sunucunun duvar saati (partition metni o saatle yazılır).
func partitionJudge(partition string, now time.Time) (judge bool, settle time.Duration) {
	p := strings.Trim(partition, "'")
	if t, err := time.Parse("2006-01-02 15:04:05", p); err == nil {
		return !now.Before(t.Add(time.Hour + divergeMarginHour)), divergeSettle
	}
	for _, f := range []string{"2006-01-02", "20060102"} {
		if t, err := time.Parse(f, p); err == nil {
			return !now.Before(t.AddDate(0, 0, 1).Add(divergeMarginDay)), divergeSettle
		}
	}
	if t, err := time.Parse("200601", p); err == nil {
		return !now.Before(t.AddDate(0, 1, 0).Add(divergeMarginMonth)), divergeSettle
	}
	return true, divergeSettleOpen
}

// missingFrom — SAF: holder'da olup peer'da karşılığı olmayan yerleşmiş
// parçalar. Bir replikanın aktif parçaları birbiriyle kesişmez.
func missingFrom(holder, peer []replicaPart, settle time.Duration) (parts int, rows uint64) {
	ps := append([]replicaPart(nil), peer...)
	sort.Slice(ps, func(i, j int) bool { return ps[i].Min < ps[j].Min })
	for _, h := range holder {
		if h.AgeS < int64(settle/time.Second) {
			continue
		}
		i := sort.Search(len(ps), func(i int) bool { return ps[i].Max >= h.Min })
		if i == len(ps) || ps[i].Min > h.Max {
			parts++
			rows += h.Rows
			continue
		}
		var have uint64
		inside := true
		for ; i < len(ps) && ps[i].Min <= h.Max; i++ {
			inside = inside && ps[i].Min >= h.Min && ps[i].Max <= h.Max && partMutation(ps[i].Name) == partMutation(h.Name)
			have += ps[i].Rows
		}
		if inside && have < h.Rows {
			parts++
			rows += h.Rows - have
		}
	}
	return parts, rows
}

// partMutation — SAF: parça adındaki mutasyon sürümü
// (<partition_id>_<min>_<max>_<level>[_<mutasyon>]); yoksa boş.
func partMutation(name string) string {
	if f := strings.Split(name, "_"); len(f) == 5 {
		return f[4]
	}
	return ""
}

// partitionLoss — SAF: bir partition için en büyük kayıp (yoksa nil).
// byHost'ta parçası olmayan replika boş listeyle durmalıdır.
func partitionLoss(partition string, byHost map[string][]replicaPart, settle time.Duration) *ReplicaLoss {
	hosts := make([]string, 0, len(byHost))
	var total uint64
	for h, ps := range byHost {
		hosts = append(hosts, h)
		var n uint64
		for _, p := range ps {
			n += p.Rows
		}
		total = max(total, n)
	}
	sort.Strings(hosts)
	var worst *ReplicaLoss
	for _, peer := range hosts {
		for _, host := range hosts {
			if host == peer {
				continue
			}
			parts, rows := missingFrom(byHost[peer], byHost[host], settle)
			if rows == 0 || (worst != nil && rows <= worst.Rows) {
				continue
			}
			worst = &ReplicaLoss{Partition: partition, Host: host, Peer: peer, Parts: parts, Rows: rows, Pct: float64(rows) / float64(total) * 100}
		}
	}
	return worst
}

// significant — eski ölçünün eşikleri aynen: %2 ve 5000 satır tabanı.
func (l *ReplicaLoss) significant() bool {
	return l != nil && l.Pct > replicaDivergePct && float64(l.Rows)/l.Pct*100 >= replicaDivergeMinRows
}

type divergeKey struct {
	table string
	shard int
}

// divergeCandidate — parmak izi farklı, kıyaslanabilir bir partition.
type divergeCandidate struct {
	key       divergeKey
	partition string
	settle    time.Duration
	names     map[string]string // host → o host'taki tablo adı (iç tabloda farklı)
	had       map[string]bool   // host → ilk okumada bu partition'da parçası vardı
	gap       uint64
}

// divergeCandidates — SAF: ilk okumanın parmak izlerinden aday listesi.
// Farklı ZK yolundaki, geride kalan ya da readonly shard'larda karar zaten
// başka bir sebebe gider; orada parça okunmaz.
func divergeCandidates(byTable map[string][]ReplicaState, now time.Time) []divergeCandidate {
	var out []divergeCandidate
	for t, all := range byTable {
		byShard := map[int][]ReplicaState{}
		for _, r := range all {
			if r.Shard >= 0 {
				byShard[r.Shard] = append(byShard[r.Shard], r)
			}
		}
		for sh, rs := range byShard {
			if v, _, _ := replicaVerdict(rs, nil); len(rs) < 2 || v != ReplicaOK {
				continue
			}
			parts := map[string]bool{}
			names := map[string]string{}
			for _, r := range rs {
				names[r.Host] = r.localTable
				for p := range r.Rows {
					parts[p] = true
				}
			}
			for p := range parts {
				lo, hi, same := rs[0].Rows[p], rs[0].Rows[p], true
				had := map[string]bool{}
				for _, r := range rs {
					same = same && r.partSet[p] == rs[0].partSet[p]
					lo, hi = min(lo, r.Rows[p]), max(hi, r.Rows[p])
					if _, ok := r.Rows[p]; ok {
						had[r.Host] = true
					}
				}
				if same {
					continue
				}
				if judge, settle := partitionJudge(p, now); judge {
					out = append(out, divergeCandidate{key: divergeKey{t, sh}, partition: p, settle: settle, names: names, had: had, gap: hi - lo})
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.gap != b.gap {
			return a.gap > b.gap
		}
		if a.key != b.key {
			return a.key.table < b.key.table || (a.key.table == b.key.table && a.key.shard < b.key.shard)
		}
		return a.partition < b.partition
	})
	return out
}

// divergeDetail — ikinci okumanın sonucu.
type divergeDetail struct {
	parts    map[string][]replicaPart // host|tablo|partition
	partID   map[string]string        // host|tablo|partition → partition_id
	queue    map[string][]string      // host|tablo → new_part_name
	answered map[string]bool
}

func divergeID(host, table, partition string) string {
	return host + "\x00" + table + "\x00" + partition
}

// lossReport — shard başına en büyük kayıp, hüküm verilemeyen partition
// sayısı, notlar ve ölçüm hatası.
type lossReport struct {
	byShard  map[divergeKey]*ReplicaLoss
	unjudged int
	small    int // eşik altında kalan gerçek farklar
	notes    []string
	err      string
}

// judgeCandidates — SAF: adaylar + ayrıntı → shard başına en büyük kayıp ve
// hüküm verilemeyenlerin notları.
func judgeCandidates(cands []divergeCandidate, d divergeDetail) lossReport {
	out := lossReport{byShard: map[divergeKey]*ReplicaLoss{}}
	var pending, small, unread []string
	for _, c := range cands {
		label := fmt.Sprintf("%s · shard %d · %s", c.key.table, c.key.shard, c.partition)
		byHost, readable, busy := map[string][]replicaPart{}, true, false
		var pid string
		for h, tbl := range c.names {
			if id := d.partID[divergeID(h, tbl, c.partition)]; id != "" {
				pid = id
			}
		}
		for h, tbl := range c.names {
			ps := d.parts[divergeID(h, tbl, c.partition)]
			// Cevap vermeyen ya da iki okuma arasında partition'ı kaybeden host:
			// boş liste "veri yok" demek değildir.
			if !d.answered[h] || (c.had[h] && len(ps) == 0) {
				readable = false
			}
			byHost[h] = ps
			for _, n := range d.queue[h+"\x00"+tbl] {
				busy = busy || (pid != "" && strings.HasPrefix(n, pid+"_"))
			}
		}
		if !readable {
			unread = append(unread, label)
			continue
		}
		loss := partitionLoss(c.partition, byHost, c.settle)
		if loss == nil {
			continue
		}
		if busy {
			pending = append(pending, label)
			continue
		}
		if !loss.significant() {
			small = append(small, fmt.Sprintf("%s (%s: %d satır)", label, loss.Host, loss.Rows))
			continue
		}
		if cur := out.byShard[c.key]; cur == nil || loss.Pct > cur.Pct {
			out.byShard[c.key] = loss
		}
	}
	out.unjudged, out.small = len(pending)+len(unread), len(small)
	if len(unread) > 0 {
		out.notes = append(out.notes, "Parçaları iki tarafta birden okunamayan yerler (hüküm verilmedi): "+firstLabels(unread))
	}
	if len(pending) > 0 {
		out.notes = append(out.notes, "Parçaları farklı ama kuyruğunda bu partition için iş bekleyen yerler (hüküm verilmedi, kuyruk bitince yeniden ölç): "+firstLabels(pending))
	}
	if len(small) > 0 {
		out.notes = append(out.notes, fmt.Sprintf("Eşik altında kalan replika farkları (%%%.0f ya da %d satırlık partition altı): %s", replicaDivergePct, replicaDivergeMinRows, firstLabels(small)))
	}
	return out
}

func firstLabels(xs []string) string {
	if len(xs) > 5 {
		return strings.Join(xs[:5], "; ") + fmt.Sprintf(" ve %d yer daha", len(xs)-5)
	}
	return strings.Join(xs, "; ")
}

// replicaLosses — adayların ayrıntısını okur ve hükmü verir. Okuma hatası
// raporu düşürmez: not düşülür, hiçbir yer "ıraksama" sayılmaz.
func (s *Store) replicaLosses(ctx context.Context, cluster, database string, byTable map[string][]ReplicaState) lossReport {
	failed := func(err error) lossReport {
		return lossReport{err: err.Error(), notes: []string{"Replika farkı ölçülemedi: " + err.Error()}}
	}
	now, err := s.serverWallClock(ctx)
	if err != nil {
		return failed(fmt.Errorf("sunucu saati: %w", err))
	}
	cands := divergeCandidates(byTable, now)
	if len(cands) == 0 {
		return lossReport{}
	}
	all := len(cands)
	cands = cands[:min(all, divergeMaxPartitions)]
	d, err := s.readDivergeDetail(ctx, cluster, database, cands)
	if err != nil {
		return failed(err)
	}
	out := judgeCandidates(cands, d)
	if skipped := all - len(cands); skipped > 0 {
		out.unjudged += skipped
		out.notes = append(out.notes, fmt.Sprintf("%d partition'da parça listesi farklı; satır farkı en büyük %d tanesine bakıldı.", all, len(cands)))
	}
	return out
}

// serverWallClock — sunucunun yerel saati ile UTC'nin geride olanı: partition
// metni kolonun saat dilimiyle yazılır, ikisi de olabilir. Geride olan seçilince
// partition hiçbir yorumda erken kapanmış sayılmaz.
func (s *Store) serverWallClock(ctx context.Context) (time.Time, error) {
	var local, utc string
	if err := s.conn.QueryRow(ctx, "SELECT toString(now()), toString(now('UTC')) SETTINGS max_execution_time = 5").Scan(&local, &utc); err != nil {
		return time.Time{}, err
	}
	l, err := time.Parse("2006-01-02 15:04:05", local)
	if err != nil {
		return time.Time{}, err
	}
	u, err := time.Parse("2006-01-02 15:04:05", utc)
	if err != nil {
		return time.Time{}, err
	}
	if l.Before(u) {
		return l, nil
	}
	return u, nil
}

// divergePartsSQL / divergeQueueSQL — ayrıntı okumaları (tavan + 1 satır:
// tavana değen okuma yarım sayılır).
func divergePartsSQL(cluster string) string {
	return fmt.Sprintf(`
		SELECT hostName(), table, partition, partition_id, name,
		       toInt64(min_block_number), toInt64(max_block_number), toUInt64(rows),
		       toInt64(dateDiff('second', modification_time, now()))
		FROM clusterAllReplicas('%s', system.parts)
		WHERE database = ? AND active AND table IN (?) AND partition IN (?)
		LIMIT %d
		SETTINGS max_execution_time = 10, skip_unavailable_shards = 1`, cluster, divergeMaxPartRows+1)
}

func divergeQueueSQL(cluster string) string {
	return fmt.Sprintf(`
		SELECT hostName(), table, new_part_name
		FROM clusterAllReplicas('%s', system.replication_queue)
		WHERE database = ? AND table IN (?)
		LIMIT %d
		SETTINGS max_execution_time = 10, skip_unavailable_shards = 1`, cluster, divergeMaxQueueRows+1)
}

func (s *Store) readDivergeDetail(ctx context.Context, cluster, database string, cands []divergeCandidate) (divergeDetail, error) {
	d := divergeDetail{parts: map[string][]replicaPart{}, partID: map[string]string{}, queue: map[string][]string{}}
	tset, pset := map[string]bool{}, map[string]bool{}
	var tables, partitions []string
	for _, c := range cands {
		for _, t := range c.names {
			if !tset[t] {
				tset[t] = true
				tables = append(tables, t)
			}
		}
		if !pset[c.partition] {
			pset[c.partition] = true
			partitions = append(partitions, c.partition)
		}
	}
	// Kuyruk parçalardan ÖNCE okunur: tersinde, iki okuma arasında yetişen iş
	// kuyrukta görünmez ama parça hâlâ eksik sayılır ve sahte kayıp çıkardı.
	qrows, err := s.conn.Query(ctx, divergeQueueSQL(cluster), database, tables)
	if err != nil {
		return d, fmt.Errorf("system.replication_queue: %w", err)
	}
	defer qrows.Close()
	n := 0
	for qrows.Next() {
		var host, table, part string
		if err := qrows.Scan(&host, &table, &part); err != nil {
			return d, fmt.Errorf("system.replication_queue: %w", err)
		}
		n++
		d.queue[host+"\x00"+table] = append(d.queue[host+"\x00"+table], part)
	}
	if err := qrows.Err(); err != nil {
		return d, fmt.Errorf("system.replication_queue: %w", err)
	}
	if n > divergeMaxQueueRows {
		return d, fmt.Errorf("replikasyon kuyruğunda %d'den çok iş var", divergeMaxQueueRows)
	}
	rows, err := s.conn.Query(ctx, divergePartsSQL(cluster), database, tables, partitions)
	if err != nil {
		return d, fmt.Errorf("system.parts: %w", err)
	}
	defer rows.Close()
	n = 0
	for rows.Next() {
		var host, table, partition, pid string
		var p replicaPart
		if err := rows.Scan(&host, &table, &partition, &pid, &p.Name, &p.Min, &p.Max, &p.Rows, &p.AgeS); err != nil {
			return d, fmt.Errorf("system.parts: %w", err)
		}
		n++
		id := divergeID(host, table, partition)
		d.parts[id], d.partID[id] = append(d.parts[id], p), pid
	}
	if err := rows.Err(); err != nil {
		return d, fmt.Errorf("system.parts: %w", err)
	}
	if n > divergeMaxPartRows {
		return d, fmt.Errorf("farklı partition'larda %d'den çok parça var, liste yarım kalırdı", divergeMaxPartRows)
	}
	// Cevap verenler EN SON okunur: bu okumalar sırasında düşen host sessizce
	// atlanır ve parçaları "yok" görünürdü.
	d.answered, err = s.answeringHosts(ctx, cluster)
	return d, err
}
