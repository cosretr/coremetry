package chstore

// replica_health.go — operatör isteği 2026-12-18: "replikalardan
// birinde sorun varsa Overview sayfasında da görmek isterim".
//
// UCUZ küme geneli replika sağlığı. Kardeşi ReplicaConsistency
// (replica_consistency.go) system.parts tarar, ağırdır ve yalnız admin
// kartını besler; bu dosya YALNIZ bellek-içi sistem tablolarını okur:
//
//   1. system.clusters (bağlı düğüm) — BEKLENEN host listesi. Cevap
//      vermeyen bir replika burada olup cevapta olmadığı için
//      "unreachable" çıkar; sessizce kaybolmaz.
//   2. clusterAllReplicas(system.clusters) — cevap veren her host'un KENDİ
//      görünümündeki is_local satırı: hostName() ile küme tanımındaki ad
//      farklı olabilir (IP ile yazılmış küme, v0.10.792 dersi), kimlik
//      (shard, replica) çiftiyle eşlenir.
//   3. clusterAllReplicas(system.replicas) — host başına toplam.
//
// Üç okuma da skip_unavailable_shards = 1 (ölü bir replika okumayı
// düşürmesin) ve küçük max_execution_time taşır. system.* NODE-LOKAL
// tablolar: ana bağlantıda (s.conn), RoundRobin telemetri havuzunda DEĞİL
// (TestTelemetryReadConnCallSurface). Okunamayan durum "unknown" +
// gerekçedir — asla "sağlıklı" değil. Karar saf: replicaHealthFor.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Eşikler — adlandırılmış, testte sınırlarıyla pinli.
const (
	// ReplicaDelayBadS — ClickHouse'un varsayılan
	// max_replica_delay_for_distributed_queries değeri: bu gecikmenin
	// ötesinde replika Distributed okumalarda artık kullanılmaz.
	ReplicaDelayBadS uint64 = 300
	// ReplicaDelayWarnS — bir dakikalık gecikme uyarı; okuma hâlâ ona gider.
	ReplicaDelayWarnS uint64 = 60
	// replicaHealthMaxExecS — sorgu başına tavan; Overview beklemesin.
	replicaHealthMaxExecS = 8
)

// Genel durum.
const (
	ReplicaHealthOK         = "ok"
	ReplicaHealthAttention  = "attention"
	ReplicaHealthUnknown    = "unknown"
	ReplicaHealthSingleNode = "single_node"
)

// Host durumu.
const (
	ReplicaHostOK   = "ok"
	ReplicaHostWarn = "warn"
	ReplicaHostBad  = "bad"
)

// Host sorun türleri — FE düz cümleye çevirir.
const (
	ReplicaIssueUnreachable    = "unreachable"
	ReplicaIssueReadOnly       = "readonly"
	ReplicaIssueSessionExpired = "session_expired"
	ReplicaIssueDelay          = "delay"
	ReplicaIssueInactivePeers  = "inactive_peers"
	// ReplicaIssueNoReplicaStatus — host kimlik sorgusuna cevap verdi ama
	// system.replicas cevabında yok, oysa eşleri tablo bildirdi: iki sorgu
	// arasında düştü ya da Replicated tablosu hiç yok (şeması kurulmamış
	// yeni replika). İkisi de "sağlıklı" DEĞİL.
	ReplicaIssueNoReplicaStatus = "no_replica_status"
)

// ReplicaHealthHost — bir host'un özeti.
type ReplicaHealthHost struct {
	Host           string `json:"host"`
	Shard          int    `json:"shard"`   // 0 = küme tanımında eşlenemedi
	Replica        int    `json:"replica"` // 0 = bilinmiyor
	Reachable      bool   `json:"reachable"`
	Tables         int    `json:"tables"`
	ReadOnly       int    `json:"readonly"`
	SessionExpired int    `json:"sessionExpired"`
	MaxDelayS      uint64 `json:"maxDelayS"`
	Queue          uint64 `json:"queue"`
	InactivePeers  int    `json:"inactivePeers"` // active < total replika olan tablo sayısı
	// MissingReplicas — cevap verdi ama system.replicas'ta yok (eşleri var).
	MissingReplicas bool     `json:"missingReplicas,omitempty"`
	State           string   `json:"state"`
	Issues          []string `json:"issues"`
}

// ReplicaHealth — Overview "ClickHouse replicas" bölümünün yükü.
type ReplicaHealth struct {
	State     string              `json:"state"`
	Reason    string              `json:"reason,omitempty"` // unknown iken neden
	Total     int                 `json:"total"`
	Healthy   int                 `json:"healthy"`
	Attention int                 `json:"attention"`
	Shards    int                 `json:"shards"`
	Hosts     []ReplicaHealthHost `json:"hosts"`
	CheckedAt int64               `json:"checkedAt"` // unix ms
	// Limited — yanıt viewer/editor için daraltıldı: host adı, shard/replika
	// numarası ve ham hata metni yok, yalnız sayılar (internal/api/replica_health.go).
	Limited bool `json:"limited,omitempty"`
}

// replicaHealthRaw — cevap veren bir host'un ham sayıları.
type replicaHealthRaw struct {
	Host string
	// Kimlik — host'un kendi system.clusters görünümündeki is_local satırı.
	// IDKnown false ise ad/adres eşleşmesine düşülür.
	Shard, Replica int
	IDKnown        bool
	Tables         int
	ReadOnly       int
	SessionExpired int
	MaxDelayS      uint64
	Queue          uint64
	InactivePeers  int
	// InReplicas — host system.replicas cevabında göründü.
	InReplicas bool
}

// replicaHostVerdict — SAF: bir host'un sayılarından durum + sorunlar.
// Kuyruk boyu tek başına sorun değildir.
func replicaHostVerdict(h ReplicaHealthHost) (string, []string) {
	if !h.Reachable {
		return ReplicaHostBad, []string{ReplicaIssueUnreachable}
	}
	if h.MissingReplicas {
		return ReplicaHostBad, []string{ReplicaIssueNoReplicaStatus}
	}
	state := ReplicaHostOK
	issues := []string{}
	bad := func(k string) { state = ReplicaHostBad; issues = append(issues, k) }
	warn := func(k string) {
		if state == ReplicaHostOK {
			state = ReplicaHostWarn
		}
		issues = append(issues, k)
	}
	if h.ReadOnly > 0 {
		bad(ReplicaIssueReadOnly)
	}
	if h.SessionExpired > 0 {
		bad(ReplicaIssueSessionExpired)
	}
	switch {
	case h.MaxDelayS >= ReplicaDelayBadS:
		bad(ReplicaIssueDelay)
	case h.MaxDelayS >= ReplicaDelayWarnS:
		warn(ReplicaIssueDelay)
	}
	if h.InactivePeers > 0 {
		warn(ReplicaIssueInactivePeers)
	}
	return state, issues
}

// replicaHealthFor — SAF: beklenen liste (system.clusters) + cevaplar →
// rapor. Beklenip cevapta olmayan host "unreachable"; beklenmeyen ama
// cevap veren host da listelenir (shard 0) — hiçbir host sessizce düşmez.
func replicaHealthFor(expected []clusterHostRow, answered []replicaHealthRaw, now time.Time) *ReplicaHealth {
	out := &ReplicaHealth{State: ReplicaHealthOK, Hosts: []ReplicaHealthHost{}, CheckedAt: now.UnixMilli()}
	used := make([]bool, len(answered))
	match := func(e clusterHostRow) int {
		for i, a := range answered { // önce kimlik
			if !used[i] && a.IDKnown && a.Shard == e.Shard && a.Replica == e.Replica {
				return i
			}
		}
		for i, a := range answered { // sonra ad / adres
			if !used[i] && (a.Host == e.Host || (e.Addr != "" && a.Host == e.Addr)) {
				return i
			}
		}
		return -1
	}
	// Hiçbir host system.replicas'ta yoksa (kümede Replicated tablo yok)
	// eksiklik sinyal değildir — yanlış alarm verilmez.
	anyReplicas := false
	for _, a := range answered {
		anyReplicas = anyReplicas || a.InReplicas
	}
	fromRaw := func(a replicaHealthRaw) ReplicaHealthHost {
		return ReplicaHealthHost{
			MissingReplicas: anyReplicas && !a.InReplicas,
			Host:            a.Host, Reachable: true, Tables: a.Tables, ReadOnly: a.ReadOnly,
			SessionExpired: a.SessionExpired, MaxDelayS: a.MaxDelayS, Queue: a.Queue,
			InactivePeers: a.InactivePeers,
		}
	}
	shards := map[int]bool{}
	for _, e := range expected {
		shards[e.Shard] = true
		h := ReplicaHealthHost{Host: e.Host}
		if i := match(e); i >= 0 {
			used[i] = true
			h = fromRaw(answered[i])
		}
		h.Shard, h.Replica = e.Shard, e.Replica
		out.Hosts = append(out.Hosts, h)
	}
	for i, a := range answered {
		if !used[i] {
			out.Hosts = append(out.Hosts, fromRaw(a))
		}
	}
	for i := range out.Hosts {
		out.Hosts[i].State, out.Hosts[i].Issues = replicaHostVerdict(out.Hosts[i])
		if out.Hosts[i].State == ReplicaHostOK {
			out.Healthy++
		} else {
			out.Attention++
		}
	}
	sort.SliceStable(out.Hosts, func(i, j int) bool {
		a, b := out.Hosts[i], out.Hosts[j]
		if a.Shard != b.Shard {
			return a.Shard < b.Shard
		}
		if a.Replica != b.Replica {
			return a.Replica < b.Replica
		}
		return a.Host < b.Host
	})
	out.Total = len(out.Hosts)
	out.Shards = len(shards)
	if out.Attention > 0 {
		out.State = ReplicaHealthAttention
	}
	return out
}

// replicaHealthUnknown — okunamadı: durum unknown + gerekçe, host yok.
func replicaHealthUnknown(reason string, now time.Time) *ReplicaHealth {
	return &ReplicaHealth{State: ReplicaHealthUnknown, Reason: reason, Hosts: []ReplicaHealthHost{}, CheckedAt: now.UnixMilli()}
}

// replicaHealthIdentitySQL — SAF: her cevap veren host'un kendi görünümündeki
// (shard, replica). Küme adı WHERE'de bağlanır (üç ? = aynı ad).
func replicaHealthIdentitySQL(cluster string) string {
	return fmt.Sprintf(`
		SELECT hostName(),
		       toUInt32(maxIf(shard_num, cluster = ? AND is_local = 1)),
		       toUInt32(maxIf(replica_num, cluster = ? AND is_local = 1)),
		       toUInt8(countIf(cluster = ? AND is_local = 1) > 0)
		FROM clusterAllReplicas('%s', system.clusters)
		GROUP BY 1
		SETTINGS max_execution_time = %d, skip_unavailable_shards = 1`, cluster, replicaHealthMaxExecS)
}

// replicaHealthReplicasSQL — SAF: host başına system.replicas toplamı.
// Yalnız bellek-içi system.replicas; system.parts OKUNMAZ (testte pinli).
func replicaHealthReplicasSQL(cluster string) string {
	return fmt.Sprintf(`
		SELECT hostName(),
		       toUInt64(count()),
		       toUInt64(countIf(is_readonly)),
		       toUInt64(countIf(is_session_expired)),
		       toUInt64(max(absolute_delay)),
		       toUInt64(sum(queue_size)),
		       toUInt64(countIf(active_replicas < total_replicas))
		FROM clusterAllReplicas('%s', system.replicas)
		GROUP BY 1
		SETTINGS max_execution_time = %d, skip_unavailable_shards = 1`, cluster, replicaHealthMaxExecS)
}

// ReplicaHealth — Overview için ucuz küme geneli replika sağlığı. Hata
// dönmez: okunamayan durum State=unknown + Reason ile döner (bölüm
// "okunamadı, çünkü …" der, boş kalmaz, "sağlıklı" da demez).
func (s *Store) ReplicaHealth(ctx context.Context) *ReplicaHealth {
	now := time.Now()
	if !s.clusterMode() {
		return &ReplicaHealth{State: ReplicaHealthSingleNode, Hosts: []ReplicaHealthHost{}, CheckedAt: now.UnixMilli()}
	}
	cluster := strings.TrimSpace(s.cfg.ClusterName)
	ctx, cancel := context.WithTimeout(ctx, (replicaHealthMaxExecS+2)*time.Second)
	defer cancel()

	expected, err := s.clusterHostRowsFor(ctx, cluster)
	if err != nil {
		return replicaHealthUnknown("cluster definition (system.clusters) could not be read: "+err.Error(), now)
	}
	if len(expected) == 0 {
		return replicaHealthUnknown(fmt.Sprintf("cluster %q is not defined in system.clusters on the connected node", cluster), now)
	}

	byHost := map[string]*replicaHealthRaw{}
	get := func(h string) *replicaHealthRaw {
		if byHost[h] == nil {
			byHost[h] = &replicaHealthRaw{Host: h}
		}
		return byHost[h]
	}

	irows, err := s.conn.Query(ctx, replicaHealthIdentitySQL(cluster), cluster, cluster, cluster)
	if err != nil {
		return replicaHealthUnknown("replica identity (system.clusters on each host) could not be read: "+err.Error(), now)
	}
	for irows.Next() {
		var h string
		var shard, replica uint32
		var known uint8
		if err := irows.Scan(&h, &shard, &replica, &known); err != nil {
			irows.Close()
			return replicaHealthUnknown("replica identity row: "+err.Error(), now)
		}
		r := get(h)
		r.Shard, r.Replica, r.IDKnown = int(shard), int(replica), known == 1
	}
	irows.Close()
	if err := irows.Err(); err != nil {
		return replicaHealthUnknown("replica identity read was cut short: "+err.Error(), now)
	}

	rrows, err := s.conn.Query(ctx, replicaHealthReplicasSQL(cluster))
	if err != nil {
		return replicaHealthUnknown("system.replicas could not be read: "+err.Error(), now)
	}
	for rrows.Next() {
		var h string
		var tables, ro, se, delay, queue, inactive uint64
		if err := rrows.Scan(&h, &tables, &ro, &se, &delay, &queue, &inactive); err != nil {
			rrows.Close()
			return replicaHealthUnknown("system.replicas row: "+err.Error(), now)
		}
		r := get(h)
		r.Tables, r.ReadOnly, r.SessionExpired = int(tables), int(ro), int(se)
		r.MaxDelayS, r.Queue, r.InactivePeers = delay, queue, int(inactive)
		r.InReplicas = true
	}
	rrows.Close()
	if err := rrows.Err(); err != nil {
		return replicaHealthUnknown("system.replicas read was cut short: "+err.Error(), now)
	}

	answered := make([]replicaHealthRaw, 0, len(byHost))
	for _, r := range byHost {
		answered = append(answered, *r)
	}
	sort.Slice(answered, func(i, j int) bool { return answered[i].Host < answered[j].Host })
	return replicaHealthFor(expected, answered, now)
}
