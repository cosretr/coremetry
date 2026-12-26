package chstore

// v0.8.449 — /hosts inventory read layer (SigNoz/Uptrace gap-closure
// Wave 3 / A4). The global sibling of ServiceInstances
// (service_instances.go): one row per host/pod emitting metrics in the
// window, with the latest CPU / memory and which services run there.
// Same metric-source coalesce chains, same argMaxIf idiom — no
// raw-spans scan.
//
// Scale note: unlike ServiceInstances this query carries no
// service_name prefix, so it scans the window's metric rows for the
// fixed source-metric set. Guards: window clamped to ≤6h, LIMIT +
// max_execution_time, 60s server cache. If prod p99 breaches the
// budget the read promotes to a host_summary_5m MV as its own release
// (measure first — the doorway lesson).

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"
)

// HostRow is one row of the /hosts overview.
type HostRow struct {
	Host     string   `json:"host"`
	Zone     string   `json:"zone,omitempty"`
	Services []string `json:"services"`
	CPUPct   float64  `json:"cpuPct"`
	HasCPU   bool     `json:"hasCpu"` // false = no CPU metric; CPUPct 0 is not a reading
	MemBytes float64  `json:"memBytes"`
	MemPct   float64  `json:"memPct"` // 0 when no limit is reported
	// MemTotalBytes — host's physical memory from system.memory.usage
	// (used + free + buffered + cached); 0 = no host-level reading.
	MemTotalBytes float64 `json:"memTotalBytes,omitempty"`
	// MemLimitBytes / MemLimitKind — what MemPct is a share of when it is not
	// the whole machine: the JVM heap's limit or the container's. 0 = none.
	MemLimitBytes float64 `json:"memLimitBytes,omitempty"`
	MemLimitKind  string  `json:"memLimitKind,omitempty"`
	Up            bool    `json:"up"`
	LastSeen      int64   `json:"lastSeen"` // unix ns; 0 = the time could not be read
	// HostLevel — CPU / memory above are the whole machine's (system.*).
	HostLevel bool `json:"hostLevel,omitempty"`
	// App — the processes' own values that a host-level reading replaced. A pod
	// whose application also sends system.* reports its NODE there; the page
	// shows a pod these instead.
	App *HostAppUsage `json:"app,omitempty"`
	// Batch — every service on it is a batch job (Settings → Anomaly, batch
	// name patterns) and the row is not a whole machine: data ends with the job.
	Batch bool `json:"batch,omitempty"`
}

// HostRow.MemLimitKind.
const (
	HostLimitHeap      = "heap"
	HostLimitContainer = "container"
)

// HostAppUsage — what the applications on the host measured themselves.
type HostAppUsage struct {
	CPUPct        float64 `json:"cpuPct"`
	HasCPU        bool    `json:"hasCpu"`
	MemBytes      float64 `json:"memBytes"`
	MemPct        float64 `json:"memPct"`
	MemLimitBytes float64 `json:"memLimitBytes,omitempty"`
	MemLimitKind  string  `json:"memLimitKind,omitempty"`
}

// HostServiceRow is the per-service breakdown in the host drawer.
type HostServiceRow struct {
	Service  string  `json:"service"`
	CPUPct   float64 `json:"cpuPct"`
	MemBytes float64 `json:"memBytes"`
	LastSeen int64   `json:"lastSeen"`
}

// HostTrendPoint is one minute of the host's CPU/memory trend. When the
// host reports host-level system.* metrics (TrendSource "system") CPU /
// memory are the whole machine and Proc* carry the per-service process
// sum as a separate series; otherwise (TrendSource "process") CPU is
// the sum of per-service utilisation (≈ pod CPU) and memory the sum of
// per-service latest RSS. nil = no sample that minute → the chart draws
// a gap, never a 0 or a carried value.
type HostTrendPoint struct {
	Bucket        int64    `json:"bucket"` // unix seconds
	CPUPct        *float64 `json:"cpuPct"`
	MemBytes      *float64 `json:"memBytes"`
	MemPct        *float64 `json:"memPct,omitempty"`
	MemTotalBytes *float64 `json:"memTotalBytes,omitempty"`
	ProcCPUPct    *float64 `json:"procCpuPct,omitempty"`
	ProcMemBytes  *float64 `json:"procMemBytes,omitempty"`
}

// Trend sources (HostDetail.TrendSource).
const (
	HostTrendSystem  = "system"
	HostTrendProcess = "process"
)

// HostNow — the latest non-null value of each host-level field in the
// trend (drawer header). Only set when TrendSource is "system".
type HostNow struct {
	CPUPct        *float64 `json:"cpuPct,omitempty"`
	MemBytes      *float64 `json:"memBytes,omitempty"`
	MemPct        *float64 `json:"memPct,omitempty"`
	MemTotalBytes *float64 `json:"memTotalBytes,omitempty"`
	// LastSeen — unix seconds of the newest host-level point. The trend also
	// carries the processes' points, which go on after the agent has stopped.
	LastSeen int64 `json:"lastSeen,omitempty"`
}

// HostDetail is the drawer payload.
type HostDetail struct {
	Host        string           `json:"host"`
	Zone        string           `json:"zone,omitempty"`
	Services    []HostServiceRow `json:"services"`
	Trend       []HostTrendPoint `json:"trend"`
	TrendSource string           `json:"trendSource,omitempty"`
	Now         *HostNow         `json:"now,omitempty"`
	// Failed — parts that could not be read (cpuMem, hostCpuMem): not empty, unknown.
	Failed []string `json:"failed,omitempty"`
}

// ClampHostWindow bounds the scan the page can trigger — the
// inventory question is "what runs where NOW", not archaeology.
func ClampHostWindow(from, to time.Time) (time.Time, time.Time) {
	if to.IsZero() {
		to = time.Now()
	}
	if lo := to.Add(-6 * time.Hour); from.Before(lo) {
		from = lo
	}
	return from, to
}

// hostMetricArgs renders the shared "metric IN (…)" holder list +
// args for the union of CPU/mem/limit source metrics.
func hostMetricArgs() (string, []any) {
	all := append(append(append([]string{}, InstCPUSources...), InstMemSources...), InstLimSources...)
	holders := make([]string, len(all))
	args := make([]any, len(all))
	for i, n := range all {
		holders[i] = "?"
		args[i] = n
	}
	return strings.Join(holders, ","), args
}

// GetHosts returns every host/pod seen in the (clamped) window,
// busiest CPU first. cut = the read hit hostsReadLimit, so hosts are missing.
// The page's own row cap is applied by the caller, which knows the hosts that
// must survive it (internal/api/hosts_list.go).
//
// v0.8.449 review-fix: the aggregation is two-pass — the inner query
// picks each SERVICE's latest cpu/mem/limit on the host, the outer
// sums across services. A flat argMaxIf per host (the ServiceInstances
// idiom) is only correct when scoped to one service; host-wide it
// returns whichever service exported last, so multi-service hosts
// flip-flopped between services' values and MemPct could divide
// service A's usage by service B's limit. The pct now pairs each
// service's usage with its OWN limit: only limit-reporting services
// count in the numerator.
func (s *Store) GetHosts(ctx context.Context, from, to time.Time) (out []HostRow, cut bool, err error) {
	from, to = ClampHostWindow(from, to)
	holders, metricArgs := hostMetricArgs()
	args := append([]any{from, to}, metricArgs...)

	rows, err := s.conn.Query(ctx, `
		SELECT
		  host_name,
		  sum(cpu_s)              AS cpu_raw,
		  sum(mem_s)              AS mem_raw,
		  sumIf(mem_s, lim_s > 0) AS mem_capped,
		  sum(lim_s)              AS lim_sum,
		  anyLast(zone_s)         AS zone,
		  arraySort(groupUniqArray(16)(service_name)) AS services,
		  max(last_seen_s)        AS last_seen,
		  sum(cpu_c)              AS cpu_n
		FROM (
		  SELECT
		    host_name, service_name,
		    argMaxIf(value, time, metric IN (`+inList(InstCPUSources)+`)) AS cpu_s,
		    argMaxIf(value, time, metric IN (`+inList(InstMemSources)+`)) AS mem_s,
		    argMaxIf(value, time, metric IN (`+inList(InstLimSources)+`)) AS lim_s,
		    anyLast(res_values[indexOf(res_keys, 'cloud.availability_zone')]) AS zone_s,
		    max(time) AS last_seen_s,
		    countIf(metric IN (`+inList(InstCPUSources)+`)) AS cpu_c
		  FROM metric_points
		  WHERE time >= ? AND time <= ?
		    AND host_name != ''
		    AND metric IN (`+holders+`)
		  GROUP BY host_name, service_name
		)
		GROUP BY host_name
		ORDER BY cpu_raw DESC
		LIMIT `+strconv.Itoa(hostsReadLimit)+`
		SETTINGS max_execution_time = 10`, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()

	fresh := to.Add(-5 * time.Minute) // same rule as the metricSource path (hostsFresh)
	out = []HostRow{}
	for rows.Next() {
		var (
			h         HostRow
			cpuRaw    float64
			memCapped float64
			limSum    float64
			lastSeen  time.Time
			cpuN      uint64
		)
		if err := rows.Scan(&h.Host, &cpuRaw, &h.MemBytes, &memCapped, &limSum,
			&h.Zone, &h.Services, &lastSeen, &cpuN); err != nil {
			return nil, false, err
		}
		h.HasCPU = cpuN > 0
		h.CPUPct = clampPct(cpuRaw * 100)
		if limSum > 0 && memCapped > 0 {
			h.MemPct = clampPct(memCapped / limSum * 100)
			h.MemLimitBytes, h.MemLimitKind = limSum, HostLimitContainer
		}
		h.Up = lastSeen.After(fresh)
		h.LastSeen = lastSeen.UnixNano()
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	// Windows ajanı Faz 1 — yalnız hostmetrics (system.*) basan host'lar
	// (hosts_system.go).
	sys, err := s.hostSystemRows(ctx, from, to)
	if err != nil {
		return nil, false, err
	}
	cut = len(out) >= hostsReadLimit || len(sys) >= hostsReadLimit
	return MergeHostSystem(out, sys, fresh), cut, nil
}

// GetHostDetail returns the drawer payload for one host: per-service
// breakdown + per-minute CPU/mem trend. Both queries carry the
// host_name filter, so they touch a sliver of the window.
func (s *Store) GetHostDetail(ctx context.Context, host string, from, to time.Time) (*HostDetail, error) {
	from, to = ClampHostWindow(from, to)
	holders, metricArgs := hostMetricArgs()
	d := &HostDetail{Host: host}

	args := append([]any{host, from, to}, metricArgs...)
	rows, err := s.conn.Query(ctx, `
		SELECT
		  service_name,
		  argMaxIf(value, time, metric IN (`+inList(InstCPUSources)+`)) AS cpu_raw,
		  argMaxIf(value, time, metric IN (`+inList(InstMemSources)+`)) AS mem_raw,
		  anyLast(res_values[indexOf(res_keys, 'cloud.availability_zone')]) AS zone,
		  max(time) AS last_seen
		FROM metric_points
		WHERE host_name = ?
		  AND time >= ? AND time <= ?
		  AND metric IN (`+holders+`)
		GROUP BY service_name
		ORDER BY cpu_raw DESC
		LIMIT 100
		SETTINGS max_execution_time = 10`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var (
			r        HostServiceRow
			cpuRaw   float64
			zone     string
			lastSeen time.Time
		)
		if err := rows.Scan(&r.Service, &cpuRaw, &r.MemBytes, &zone, &lastSeen); err != nil {
			rows.Close()
			return nil, err
		}
		r.CPUPct = clampPct(cpuRaw * 100)
		r.LastSeen = lastSeen.UnixNano()
		if d.Zone == "" && zone != "" {
			d.Zone = zone
		}
		d.Services = append(d.Services, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if d.Services == nil {
		d.Services = []HostServiceRow{}
	}

	// Per-minute trend. v0.8.449 review-fix: the cross-service sum
	// happens in Go (SumHostTrend), not SQL — CPU/RSS are GAUGES, and
	// a (service, minute) bucket that merely missed a sample (60s
	// export aralığının dakika sınırı jitter'ı) SQL toplamında 0
	// sayılıp sahte testere-dişi düşüşler çiziyordu. Go tarafı boş
	// dakikalarda servisin son değerini ≤3 dk taşır (sonrası: servis
	// gerçekten gitti, katkısı düşer).
	targs := append([]any{host, from, to}, metricArgs...)
	trows, err := s.conn.Query(ctx, `
		SELECT service_name,
		       toStartOfMinute(time) AS b,
		       avgIf(value, metric IN (`+inList(InstCPUSources)+`)) AS cpu_s,
		       countIf(metric IN (`+inList(InstCPUSources)+`)) AS cpu_n,
		       argMaxIf(value, time, metric IN (`+inList(InstMemSources)+`)) AS mem_s,
		       countIf(metric IN (`+inList(InstMemSources)+`)) AS mem_n
		FROM metric_points
		WHERE host_name = ?
		  AND time >= ? AND time <= ?
		  AND metric IN (`+holders+`)
		GROUP BY service_name, b
		ORDER BY b ASC
		LIMIT 5000
		SETTINGS max_execution_time = 10`, targs...)
	if err != nil {
		return nil, err
	}
	defer trows.Close()
	var samples []HostTrendSample
	for trows.Next() {
		var (
			sm     HostTrendSample
			bucket time.Time
			cpuN   uint64
			memN   uint64
		)
		if err := trows.Scan(&sm.Service, &bucket, &sm.CPU, &cpuN, &sm.Mem, &memN); err != nil {
			return nil, err
		}
		sm.Minute = bucket.Unix() / 60
		sm.HasCPU, sm.HasMem = cpuN > 0, memN > 0
		samples = append(samples, sm)
	}
	if err := trows.Err(); err != nil {
		return nil, err
	}
	// Fikstür bulgusu (Windows host, süreç + system.* birlikte): eskiden
	// system.* trendi yalnız süreç trendi BOŞSA okunuyordu → detay CPU 0 ve
	// bellek = süreç RSS toplamı gösterirken liste %53 / %61 diyordu.
	// Artık system.* varsa ana seri odur, süreç toplamı ayrı seri.
	st, err := s.hostSystemTrend(ctx, host, from, to)
	if err != nil {
		return nil, err
	}
	d.Trend, d.TrendSource = MergeHostTrend(st, SumHostTrend(samples))
	d.Now = HostNowOf(d.Trend, d.TrendSource)
	return d, nil
}

// HostTrendSample is one (service, minute) reading from the drawer
// trend query. HasCPU/HasMem distinguish "no sample this minute" from
// a genuine zero (avgIf yields nan, argMaxIf yields 0 on no match).
type HostTrendSample struct {
	Service string
	Minute  int64 // unix minutes
	CPU     float64
	HasCPU  bool
	Mem     float64
	HasMem  bool
}

// trendCarryMinutes — how long a service's last gauge value survives a
// sample gap before the service stops contributing (it's genuinely
// gone, not jittered). One 60s export interval + slack.
const trendCarryMinutes = 3

// SumHostTrend sums per-service gauge series into the host trend,
// forward-filling per-service gaps ≤ trendCarryMinutes. Pure —
// table-tested in hosts_trend_test.go (v0.8.449 review-fix: SQL-side
// summing counted missing gauge samples as 0 → false sawtooth dips).
func SumHostTrend(samples []HostTrendSample) []HostTrendPoint {
	if len(samples) == 0 {
		return []HostTrendPoint{}
	}
	lo, hi := samples[0].Minute, samples[0].Minute
	perSvc := map[string]map[int64]HostTrendSample{}
	for _, sm := range samples {
		if sm.Minute < lo {
			lo = sm.Minute
		}
		if sm.Minute > hi {
			hi = sm.Minute
		}
		m := perSvc[sm.Service]
		if m == nil {
			m = map[int64]HostTrendSample{}
			perSvc[sm.Service] = m
		}
		m[sm.Minute] = sm
	}

	type carry struct {
		cpu, mem         float64
		cpuSeen, memSeen int64 // minute of the last real sample
		hasCPU, hasMem   bool
	}
	state := map[string]*carry{}
	out := make([]HostTrendPoint, 0, hi-lo+1)
	for min := lo; min <= hi; min++ {
		var cpu, mem float64
		var hasCPU, hasMem bool
		for svc, series := range perSvc {
			c := state[svc]
			if c == nil {
				c = &carry{}
				state[svc] = c
			}
			if sm, ok := series[min]; ok {
				if sm.HasCPU && !isNaN(sm.CPU) {
					c.cpu, c.cpuSeen, c.hasCPU = sm.CPU, min, true
				}
				if sm.HasMem {
					c.mem, c.memSeen, c.hasMem = sm.Mem, min, true
				}
			}
			if c.hasCPU && min-c.cpuSeen <= trendCarryMinutes {
				cpu += c.cpu
				hasCPU = true
			}
			if c.hasMem && min-c.memSeen <= trendCarryMinutes {
				mem += c.mem
				hasMem = true
			}
		}
		if !hasCPU && !hasMem {
			continue // no live series this minute — skip, don't draw 0
		}
		p := HostTrendPoint{Bucket: min * 60}
		if hasCPU {
			p.CPUPct = f64p(cpu * 100)
		}
		if hasMem {
			p.MemBytes = f64p(mem)
		}
		out = append(out, p)
	}
	return out
}

func isNaN(f float64) bool { return f != f }

func f64p(v float64) *float64 { return &v }

// MergeHostTrend — SAF: host-level system.* trend + per-service process
// trend → one drawer trend. Any system point with a value makes the
// system reading primary (CPU / memory = whole machine) and the process
// sum rides along as ProcCPUPct / ProcMemBytes on the union of minutes;
// a minute only one side saw keeps the other side nil (gap). No system
// value at all → the process trend as before. Table-tested
// (hosts_system_test.go, "process + system both present").
func MergeHostTrend(sys, proc []HostTrendPoint) ([]HostTrendPoint, string) {
	hasSys := false
	for _, p := range sys {
		if p.CPUPct != nil || p.MemBytes != nil || p.MemPct != nil {
			hasSys = true
			break
		}
	}
	if !hasSys {
		if len(proc) == 0 {
			return []HostTrendPoint{}, ""
		}
		return proc, HostTrendProcess
	}
	by := make(map[int64]*HostTrendPoint, len(sys)+len(proc))
	order := make([]int64, 0, len(sys)+len(proc))
	get := func(b int64) *HostTrendPoint {
		p := by[b]
		if p == nil {
			p = &HostTrendPoint{Bucket: b}
			by[b] = p
			order = append(order, b)
		}
		return p
	}
	for _, s := range sys {
		p := get(s.Bucket)
		p.CPUPct, p.MemBytes, p.MemPct, p.MemTotalBytes = s.CPUPct, s.MemBytes, s.MemPct, s.MemTotalBytes
	}
	for _, s := range proc {
		p := get(s.Bucket)
		p.ProcCPUPct, p.ProcMemBytes = s.CPUPct, s.MemBytes
	}
	sort.Slice(order, func(i, j int) bool { return order[i] < order[j] })
	out := make([]HostTrendPoint, 0, len(order))
	for _, b := range order {
		out = append(out, *by[b])
	}
	return out, HostTrendSystem
}

// HostNowOf — SAF: latest non-null host-level value of each field
// (system trend only; the process sum has its own table in the drawer).
func HostNowOf(trend []HostTrendPoint, source string) *HostNow {
	if source != HostTrendSystem {
		return nil
	}
	n := &HostNow{}
	for i := len(trend) - 1; i >= 0; i-- {
		p := trend[i]
		if n.LastSeen == 0 && (p.CPUPct != nil || p.MemBytes != nil || p.MemPct != nil) {
			n.LastSeen = p.Bucket
		}
		if n.CPUPct == nil {
			n.CPUPct = p.CPUPct
		}
		if n.MemBytes == nil {
			n.MemBytes = p.MemBytes
		}
		if n.MemPct == nil {
			n.MemPct = p.MemPct
		}
		if n.MemTotalBytes == nil {
			n.MemTotalBytes = p.MemTotalBytes
		}
	}
	return n
}
