package chstore

// hosts_system.go — Windows ajanı Faz 1 (docs/agent/windows-agent-design.md
// B2 / K12): yalnız host metriği (OTel hostmetrics receiver, system.*) basan
// bir host /hosts'ta görünür. Önceden kaynak listesi yalnız süreç / JVM
// metrikleriydi (service_instances.go Inst*Sources) → yalnız hostmetrics
// gönderen sunucu listede hiç yoktu.
//
// hostmetrics değerleri durum (state) ve CPU başına ayrı seri taşır:
//   - system.cpu.utilization{cpu, state}: CPU% = 1 − ort(idle), CPU'lar
//     üzerinde ortalama (ajan bu metriği açar; upstream varsayılanı kapalı).
//   - system.memory.usage{state}: kullanılan = state=used, toplam = used +
//     free + buffered + cached (Linux'un slab_* durumları used'la örtüştüğü
//     için toplama girmez).
//   - system.memory.utilization{state=used}: varsa bellek % doğrudan buradan.
// Öznitelik adı semconv geçişine dayanıklı: state | cpu.mode |
// system.memory.state, cpu | cpu.logical_number.
//
// Maliyet: GetHosts'un mevcut okumasıyla aynı sınıf — ≤6 sa pencere,
// sabit 3 metriklik IN, LIMIT + max_execution_time, 60 sn sunucu önbelleği
// (api/hosts.go). Ham spans yok.

import (
	"context"
	"fmt"
	"sort"
	"time"
)

// Host-level system metric names (OTel hostmetrics receiver).
const (
	HostSysCPUUtil = "system.cpu.utilization"
	HostSysMemUse  = "system.memory.usage"
	HostSysMemUtil = "system.memory.utilization"
)

// HostSystemSources — the fixed source set for host-level CPU / memory.
var HostSystemSources = []string{HostSysCPUUtil, HostSysMemUse, HostSysMemUtil}

// hostsRowLimit — /hosts satır tavanı (GetHosts ile aynı).
const hostsRowLimit = 2000

const (
	sysStateExpr = `if(has(attr_keys, 'state'), attr_values[indexOf(attr_keys, 'state')], ` +
		`if(has(attr_keys, 'cpu.mode'), attr_values[indexOf(attr_keys, 'cpu.mode')], ` +
		`attr_values[indexOf(attr_keys, 'system.memory.state')]))`
	sysCPUExpr = `if(has(attr_keys, 'cpu'), attr_values[indexOf(attr_keys, 'cpu')], ` +
		`attr_values[indexOf(attr_keys, 'cpu.logical_number')])`
)

// hostSystemSQL — SAF; testte pinli. İç sorgu her (host, metrik, durum,
// CPU) serisinin SON değerini alır; dış sorgu host başına birleştirir.
var hostSystemSQL = `
		SELECT
		  host_name,
		  countIf(metric = '` + HostSysCPUUtil + `' AND st = 'idle') AS cpu_n,
		  avgIf(v, metric = '` + HostSysCPUUtil + `' AND st = 'idle') AS cpu_idle,
		  sumIf(v, metric = '` + HostSysMemUse + `' AND st = 'used') AS mem_used,
		  sumIf(v, metric = '` + HostSysMemUse + `' AND st IN ('used', 'free', 'buffered', 'cached')) AS mem_total,
		  countIf(metric = '` + HostSysMemUtil + `' AND st = 'used') AS util_n,
		  maxIf(v, metric = '` + HostSysMemUtil + `' AND st = 'used') AS mem_util,
		  max(t) AS last_seen
		FROM (
		  SELECT host_name, metric,
		         ` + sysStateExpr + ` AS st,
		         ` + sysCPUExpr + ` AS cpu,
		         argMax(value, time) AS v,
		         max(time) AS t
		  FROM metric_points
		  WHERE time >= ? AND time <= ?
		    AND host_name != ''
		    AND metric IN (` + inList(HostSystemSources) + `)
		  GROUP BY host_name, metric, st, cpu
		)
		GROUP BY host_name
		HAVING cpu_n > 0 OR mem_used > 0 OR util_n > 0
		LIMIT 2000
		SETTINGS max_execution_time = 10`

// HostSystemRow — one host's latest host-level CPU / memory.
type HostSystemRow struct {
	Host       string
	HasCPU     bool
	CPUIdle    float64 // fraction 0..1, averaged over CPUs
	MemUsed    float64 // bytes
	MemTotal   float64 // bytes (used + free + buffered + cached)
	HasMemUtil bool
	MemUtil    float64 // fraction 0..1
	LastSeen   time.Time
}

func (s *Store) hostSystemRows(ctx context.Context, from, to time.Time) ([]HostSystemRow, error) {
	rows, err := s.conn.Query(ctx, hostSystemSQL, from, to)
	if err != nil {
		return nil, fmt.Errorf("hosts system metrics: %w", err)
	}
	defer rows.Close()
	var out []HostSystemRow
	for rows.Next() {
		var (
			r           HostSystemRow
			cpuN, utilN uint64
		)
		if err := rows.Scan(&r.Host, &cpuN, &r.CPUIdle, &r.MemUsed, &r.MemTotal, &utilN, &r.MemUtil, &r.LastSeen); err != nil {
			return nil, err
		}
		r.HasCPU, r.HasMemUtil = cpuN > 0, utilN > 0
		out = append(out, r)
	}
	return out, rows.Err()
}

// MergeHostSystem — SAF: host-level system metrics into the /hosts rows.
// A host only seen through system.* gets its own row (services empty).
// Where both exist the host-level reading wins for CPU / memory: the
// process-metric sum covers only instrumented processes, the system
// reading is the whole machine. Result is busiest-CPU first, ≤ limit.
func MergeHostSystem(rows []HostRow, sys []HostSystemRow, fresh time.Time, limit int) []HostRow {
	at := make(map[string]int, len(rows))
	for i, r := range rows {
		at[r.Host] = i
	}
	for _, s := range sys {
		if !s.HasCPU && s.MemUsed <= 0 && !s.HasMemUtil {
			continue // durumsuz / boş seri: host düzeyi okuma değil
		}
		i, ok := at[s.Host]
		if !ok {
			rows = append(rows, HostRow{Host: s.Host, Services: []string{}})
			i = len(rows) - 1
			at[s.Host] = i
		}
		h := &rows[i]
		if s.HasCPU {
			h.CPUPct = clampPct((1 - s.CPUIdle) * 100)
		}
		if s.MemUsed > 0 {
			h.MemBytes = s.MemUsed
			switch {
			case s.HasMemUtil:
				h.MemPct = clampPct(s.MemUtil * 100)
			case s.MemTotal > 0:
				h.MemPct = clampPct(s.MemUsed / s.MemTotal * 100)
			}
		}
		if ns := s.LastSeen.UnixNano(); ns > h.LastSeen {
			h.LastSeen = ns
		}
		h.Up = h.Up || s.LastSeen.After(fresh)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].CPUPct != rows[j].CPUPct {
			return rows[i].CPUPct > rows[j].CPUPct
		}
		return rows[i].Host < rows[j].Host
	})
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	return rows
}

// hostSystemTrendSQL — drawer trendi, yalnız host'un süreç / JVM trendi
// boşsa (yalnız hostmetrics basan host). host_name süzgeci → pencerenin
// küçük bir dilimi.
var hostSystemTrendSQL = `
		SELECT toStartOfMinute(time) AS b,
		       countIf(metric = '` + HostSysCPUUtil + `' AND st = 'idle') AS cpu_n,
		       avgIf(value, metric = '` + HostSysCPUUtil + `' AND st = 'idle') AS cpu_idle,
		       countIf(metric = '` + HostSysMemUse + `' AND st = 'used') AS mem_n,
		       argMaxIf(value, time, metric = '` + HostSysMemUse + `' AND st = 'used') AS mem_used
		FROM (
		  SELECT time, metric, value, ` + sysStateExpr + ` AS st
		  FROM metric_points
		  WHERE host_name = ?
		    AND time >= ? AND time <= ?
		    AND metric IN ('` + HostSysCPUUtil + `', '` + HostSysMemUse + `')
		)
		GROUP BY b
		ORDER BY b ASC
		LIMIT 5000
		SETTINGS max_execution_time = 10`

func (s *Store) hostSystemTrend(ctx context.Context, host string, from, to time.Time) ([]HostTrendPoint, error) {
	rows, err := s.conn.Query(ctx, hostSystemTrendSQL, host, from, to)
	if err != nil {
		return nil, fmt.Errorf("host system trend: %w", err)
	}
	defer rows.Close()
	out := []HostTrendPoint{}
	for rows.Next() {
		var (
			b          time.Time
			cpuN, memN uint64
			idle, used float64
		)
		if err := rows.Scan(&b, &cpuN, &idle, &memN, &used); err != nil {
			return nil, err
		}
		out = append(out, SystemTrendPoint(b, cpuN, idle, memN, used))
	}
	return out, rows.Err()
}

// SystemTrendPoint — SAF: one minute of the system trend. A minute with
// no idle sample reports CPU 0 rather than avgIf's nan.
func SystemTrendPoint(b time.Time, cpuN uint64, idle float64, memN uint64, used float64) HostTrendPoint {
	p := HostTrendPoint{Bucket: b.Unix()}
	if cpuN > 0 {
		p.CPUPct = clampPct((1 - idle) * 100)
	}
	if memN > 0 {
		p.MemBytes = used
	}
	return p
}
