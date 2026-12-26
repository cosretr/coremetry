package api

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// clickhouse_health_wide.go — ClickHouse sayfasının üst kutuları ve liste
// tablolarının BÜTÜN düğümlerden okunan yarısı (2026-12-26).
//
// Eskiden kutular listelerin LIMIT'ini sayı diye gösteriyordu ("20 merge",
// "15 hotspot", "20 gecikme satırı"), listeler tek düğümden geliyordu ve
// okunamayan sorgu 0 görünüyordu. Artık sayı ayrı sayılır, her satır düğümünü
// taşır, okunamayan "ölçülemedi"dir.
//
// Sayfa 10 sn'de bir yoklar; küme geneli parça / sorgu kaydı okuması o sıklıkta
// koşmasın diye sonuç 30 sn saklanır (cachedJSON: tek uçuş + pod'lar arası).

// CHTotal — bir kutunun sayısı. Measured=false iken Value anlamsızdır.
type CHTotal struct {
	Value    uint64 `json:"value"`
	Measured bool   `json:"measured"`
	Error    string `json:"error,omitempty"`
}

// CHTotals — kutular. PartsDelay / PartsThrow: en kalabalık bölümün tabloya
// uygulanan gerçek sınırı (0 = okunamadı).
type CHTotals struct {
	SlowQueries    CHTotal `json:"slowQueries"`
	Merges         CHTotal `json:"merges"`
	MaxParts       CHTotal `json:"maxParts"`
	MaxPartsAt     string  `json:"maxPartsAt,omitempty"`
	PartsDelay     uint64  `json:"partsDelay,omitempty"`
	PartsThrow     uint64  `json:"partsThrow,omitempty"`
	ReplicationLag CHTotal `json:"replicationLag"`
	Mutations      CHTotal `json:"mutations"`
	// Nodes / NodesAnswered — sayılara giren düğüm; eksikse kutular bunu söyler.
	Nodes         int `json:"nodes,omitempty"`
	NodesAnswered int `json:"nodesAnswered,omitempty"`
	// NodesError — sunucu listesi okunamadı: eksik olup olmadığı bilinmiyor.
	NodesError string `json:"nodesError,omitempty"`
}

type chHealthWide struct {
	Totals       CHTotals           `json:"totals"`
	SlowQueries  []CHSlowQuery      `json:"slowQueries"`
	PartHotspots []CHPartHotspot    `json:"partHotspots"`
	Replication  []CHReplicationLag `json:"replication"`
	Mutations    []CHMutation       `json:"mutations"`
}

func measuredTotal(n uint64, err error) CHTotal {
	if err != nil {
		return CHTotal{Error: shortErr(err)}
	}
	return CHTotal{Value: n, Measured: true}
}

const chSlowWhere = `
		WHERE event_date >= toDate(now() - INTERVAL 1 HOUR)
		  AND event_time >= now() - INTERVAL 1 HOUR
		  AND type IN ('QueryFinish', 'ExceptionWhileProcessing')
		  AND query_duration_ms > 500 AND is_initial_query`

// chSlowCountSQL — total: bu saatte kayıtlı bütün sorgular. 0 ise kayıt kapalı
// demektir ("yavaş sorgu yok" değil).
func chSlowCountSQL(cluster string) string {
	return `
		SELECT countIf(query_duration_ms > 500 AND is_initial_query AND type IN ('QueryFinish', 'ExceptionWhileProcessing')) AS n, count() AS total
		FROM ` + chMeasureSource(cluster, "system.query_log") + `
		WHERE event_date >= toDate(now() - INTERVAL 1 HOUR) AND event_time >= now() - INTERVAL 1 HOUR
		LIMIT 1
		SETTINGS max_execution_time = 5`
}

func chSlowListSQL(cluster string) string {
	return `
		SELECT hostName() AS host, substring(query, 1, 600) AS q,
		       toFloat64(query_duration_ms)      AS elapsed_ms,
		       memory_usage / 1048576.0          AS memory_mb,
		       read_rows, result_rows,
		       toUnixTimestamp64Nano(toDateTime64(event_time, 9)) AS event_time_ns,
		       user
		FROM ` + chMeasureSource(cluster, "system.query_log") + chSlowWhere + `
		ORDER BY elapsed_ms DESC
		LIMIT 20
		SETTINGS max_execution_time = 5`
}

// chPartHotspotsSQL — sıralama tek bölümdeki en çok parçaya göre: insert'i
// yavaşlatan sınır bölüm başınadır, tablonun bütün günlerinin toplamı değil.
func chPartHotspotsSQL(cluster string) string {
	return `
		SELECT host, database, table, sum(pp) AS parts, max(pp) AS max_pp,
		       argMax(partition, pp) AS worst, sum(prows) AS rows_total, sum(pbytes) AS bytes_total
		FROM (
		  SELECT hostName() AS host, database, table, partition,
		         count() AS pp, sum(rows) AS prows, sum(bytes_on_disk) AS pbytes
		  FROM ` + chMeasureSource(cluster, "system.parts") + `
		  WHERE active
		  GROUP BY host, database, table, partition
		)
		GROUP BY host, database, table
		ORDER BY max_pp DESC, parts DESC
		LIMIT 15
		SETTINGS max_execution_time = 5`
}

func chMutationsSQL(cluster, sel, tail string) string {
	return `
		SELECT ` + sel + `
		FROM ` + chMeasureSource(cluster, "system.mutations") + `
		WHERE is_done = 0
		` + tail + `
		SETTINGS max_execution_time = 5`
}

func chReplicationLagSQL(cluster, sel, tail string) string {
	return `
		SELECT ` + sel + `
		FROM ` + chMeasureSource(cluster, "system.replicas") + `
		WHERE queue_size > 0 OR absolute_delay > 0
		` + tail + `
		SETTINGS max_execution_time = 5`
}

func chMergeCountSQL(cluster string) string {
	return `
		SELECT count() FROM ` + chMeasureSource(cluster, "system.merges") + `
		LIMIT 1
		SETTINGS max_execution_time = 3`
}

func (s *Server) scanCount(ctx context.Context, q string) (n uint64, err error) {
	err = s.scanRows(ctx, q, nil, func(scan func(...any) error) error { return scan(&n) })
	return n, err
}

// chMergeCount — süren birleştirme sayısı (LIMIT'li listenin boyu değil).
func (s *Server) chMergeCount(ctx context.Context) CHTotal {
	n, err := s.scanCount(ctx, chMergeCountSQL(strings.TrimSpace(s.store.ClusterName())))
	return measuredTotal(n, err)
}

// chHealthWideCached — 30 sn'lik ortak kopya.
func (s *Server) chHealthWideCached(ctx context.Context) chHealthWide {
	var out chHealthWide
	body, _, err := s.cachedJSON(ctx, "ch-health:wide:v1", 30*time.Second, false, func(ctx context.Context) (any, error) {
		return s.readCHHealthWide(ctx), nil
	})
	if err == nil {
		err = json.Unmarshal(body, &out)
	}
	if err != nil {
		bad := measuredTotal(0, err)
		out.Totals = CHTotals{SlowQueries: bad, MaxParts: bad, ReplicationLag: bad, Mutations: bad}
	}
	return out
}

func (s *Server) readCHHealthWide(parent context.Context) chHealthWide {
	// İstek ctx'inden ayrık: kapanan sekme yarım ölçümü önbelleğe yazmasın.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 7*time.Second)
	defer cancel()
	ctx = chstore.WithQuerySettings(ctx, clickhouse.Settings{"skip_unavailable_shards": 1})
	cn := strings.TrimSpace(s.store.ClusterName())
	var out chHealthWide
	var wg sync.WaitGroup
	run := func(fn func()) {
		wg.Add(1)
		go func() { defer wg.Done(); fn() }()
	}
	run(func() {
		var n, total uint64
		err := s.scanRows(ctx, chSlowCountSQL(cn), nil, func(scan func(...any) error) error { return scan(&n, &total) })
		if err == nil && total > 0 && n > 0 {
			err = s.scanRows(ctx, chSlowListSQL(cn), nil, func(scan func(...any) error) error {
				var q CHSlowQuery
				if err := scan(&q.Host, &q.Query, &q.ElapsedMs, &q.MemoryMB, &q.ReadRows, &q.ResultRows, &q.EventTimeNs, &q.User); err != nil {
					return err
				}
				out.SlowQueries = append(out.SlowQueries, q)
				return nil
			})
		}
		out.Totals.SlowQueries = measuredTotal(n, err)
		if err == nil && total == 0 {
			out.Totals.SlowQueries = CHTotal{Error: "sorgu kaydı (query_log) boş; kapalı görünüyor"}
		}
	})
	run(func() {
		err := s.scanRows(ctx, chPartHotspotsSQL(cn), nil, func(scan func(...any) error) error {
			var p CHPartHotspot
			if err := scan(&p.Host, &p.Database, &p.Table, &p.Parts, &p.MaxParts, &p.Partition, &p.RowsTotal, &p.BytesTotal); err != nil {
				return err
			}
			out.PartHotspots = append(out.PartHotspots, p)
			return nil
		})
		out.Totals.MaxParts = measuredTotal(0, err)
		if len(out.PartHotspots) == 0 {
			return
		}
		lim, _ := s.readPartLimits(ctx, cn)
		for i := range out.PartHotspots {
			p := &out.PartHotspots[i]
			l := lim.of(p.Host, p.Database, p.Table)
			p.DelayLimit, p.ThrowLimit = l.delay, l.throw
		}
		top := out.PartHotspots[0]
		out.Totals.MaxParts.Value = top.MaxParts
		out.Totals.MaxPartsAt = top.Table + " · " + top.Partition
		out.Totals.PartsDelay, out.Totals.PartsThrow = top.DelayLimit, top.ThrowLimit
	})
	run(func() {
		n, err := s.scanCount(ctx, chReplicationLagSQL(cn, "count()", "LIMIT 1"))
		if err == nil && n > 0 {
			err = s.scanRows(ctx, chReplicationLagSQL(cn, "hostName() AS host, database, table, queue_size, absolute_delay", "ORDER BY absolute_delay DESC, queue_size DESC\n\t\tLIMIT 20"), nil, func(scan func(...any) error) error {
				var l CHReplicationLag
				if err := scan(&l.Host, &l.Database, &l.Table, &l.QueueSize, &l.AbsoluteDelay); err != nil {
					return err
				}
				out.Replication = append(out.Replication, l)
				return nil
			})
		}
		out.Totals.ReplicationLag = measuredTotal(n, err)
	})
	run(func() {
		n, err := s.scanCount(ctx, chMutationsSQL(cn, "count()", "LIMIT 1"))
		if err == nil && n > 0 {
			err = s.scanRows(ctx, chMutationsSQL(cn, `hostName() AS host, database, table, substring(command, 1, 200) AS cmd,
		       toUInt64(greatest(parts_to_do, 0)) AS parts, toInt64(dateDiff('millisecond', create_time, now64())) AS elapsed_ms, latest_fail_reason`,
				"ORDER BY parts DESC\n\t\tLIMIT 20"), nil, func(scan func(...any) error) error {
				var m CHMutation
				if err := scan(&m.Host, &m.Database, &m.Table, &m.Command, &m.Parts, &m.ElapsedMs, &m.LatestFail); err != nil {
					return err
				}
				out.Mutations = append(out.Mutations, m)
				return nil
			})
		}
		out.Totals.Mutations = measuredTotal(n, err)
	})
	if cn != "" {
		run(func() {
			h := s.store.ReplicaHealth(ctx)
			switch {
			case h == nil:
				out.Totals.NodesError = "sunucu listesi boş döndü"
			case h.State == chstore.ReplicaHealthUnknown:
				out.Totals.NodesError = h.Reason
			default:
				out.Totals.Nodes = len(h.Hosts)
				for _, x := range h.Hosts {
					if x.Reachable {
						out.Totals.NodesAnswered++
					}
				}
			}
		})
	}
	wg.Wait()
	return out
}
