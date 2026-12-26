package api

// hosts_metric_read.go — v0.10.2720, operator: /hosts opens empty on an install
// with thousands of pods. The VictoriaMetrics half of the list:
//
//   - values are INSTANT reads of the last hostsRecentWindow, one point per
//     series (vmetrics/latest.go); a second kind of read gives the time of each
//     host's newest sample;
//   - the reads run in parallel, each with its own time limit. One that fails
//     is logged and named in `gaps`; the others still make the list;
//   - what a failed read leaves half known is unknown, never a smaller number,
//     and no host is called silent because a read failed.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/promapi"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

const (
	hostsProbeBudget = 3 * time.Second // MetricExists; no answer: ask the metric itself
	hostsReadsAtOnce = 4
)

// Vars for the tests: a read that hangs, a large fleet under the race detector.
var (
	hostsReadTimeout = 10 * time.Second // one read
	hostsReadBudget  = 16 * time.Second // all; with hostsKeepBudget below refreshKey's 20 s
)

// hostsReads — runs the list's reads and collects what went wrong.
type hostsReads struct {
	latestSource
	src  metricSource
	sem  chan struct{}
	mu   sync.Mutex
	gaps []string
	errs map[int]error // read order → error
}

// run — read, bounded in time and number. order makes the reported error the
// same one every time; gap says which part of the page it leaves out.
func (r *hostsReads) run(ctx context.Context, order int, what, gap string, read func(ctx context.Context) error) error {
	err := ctx.Err()
	if err == nil {
		select {
		case r.sem <- struct{}{}:
			rctx, cancel := context.WithTimeout(ctx, hostsReadTimeout)
			err = read(rctx)
			cancel()
			<-r.sem
		case <-ctx.Done():
			err = ctx.Err()
		}
	}
	if err != nil {
		r.fail(order, what, gap, err)
	}
	return err
}

func (r *hostsReads) fail(order int, what, gap string, err error) {
	if errors.Is(err, vmetrics.ErrPartial) {
		gap = hostsGapPartial
	}
	if !errors.Is(err, context.Canceled) {
		log.Printf("[hosts] %s could not be read (%s): %v", what, gap, err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.addGap(gap)
	r.errs[order] = err
}

func (r *hostsReads) addGap(gap string) {
	if !slices.Contains(r.gaps, gap) {
		r.gaps = append(r.gaps, gap)
	}
}

// firstErr — what the backend said, before "no time was left to ask".
func (r *hostsReads) firstErr() error {
	var first error
	for _, i := range slices.Sorted(maps.Keys(r.errs)) {
		if errors.Is(r.errs[i], errUpstream) {
			return r.errs[i]
		}
		if first == nil {
			first = r.errs[i]
		}
	}
	return first
}

// hostsMissing — the host set itself is not known to be whole, the total is a
// lower bound.
func (r *hostsReads) hostsMissing() {
	gap := hostsGapPartial
	for _, err := range r.errs {
		if errors.Is(err, promapi.ErrTooLarge) {
			gap = hostsGapSeries
		}
	}
	r.addGap(gap)
}

// hostSlotRead — one candidate metric's answer.
type hostSlotRead struct {
	name, agg string
	series    []chstore.SpanMetricSeries
	absent    bool
	err       error
}

// candidate — the current values of one metric. An absent metric is no error.
func (r *hostsReads) candidate(ctx context.Context, name string, groupBy []string, from, to time.Time) hostSlotRead {
	agg, by := hostAgg(name, groupBy)
	out := hostSlotRead{name: name, agg: agg}
	pctx, cancel := context.WithTimeout(ctx, hostsProbeBudget)
	ok, err := r.src.MetricExists(pctx, name)
	cancel()
	if err == nil && !ok {
		out.absent = true
		return out
	}
	out.series, out.err = r.QueryMetricLatest(ctx, vmetrics.LatestQuery{Filter: chstore.MetricQueryFilter{
		Name: name, Aggregation: agg, GroupBy: by, From: from, To: to, MaxSeries: hostsLatestSeriesCap,
	}})
	if agg == "sum" && errors.Is(out.err, vmetrics.ErrPartial) {
		out.series = nil // half a JVM is a wrong number
	}
	return out
}

// hostSlot — one column's candidates, in priority order.
type hostSlot struct {
	what, gap string
	names, by []string
	reads     []hostSlotRead
}

func (s *hostSlot) failed() bool {
	return slices.ContainsFunc(s.reads, func(r hostSlotRead) bool { return r.err != nil })
}

func (s *hostSlot) present() []string {
	var out []string
	for _, r := range s.reads {
		if !r.absent {
			out = append(out, r.name)
		}
	}
	return out
}

// hostSeen — the newest sample's time per group key; err: some are missing.
type hostSeen struct {
	series []chstore.SpanMetricSeries
	err    error
}

// hostSysRead — the system.* half (whole machine).
type hostSysRead struct {
	plan           hostSysPlan
	planErr        error
	cpu, mem, util []chstore.SpanMetricSeries
	cpuErr, memErr error
	seen           map[string]time.Time
	seenErr        error
}

// unknownAlive — a server may be reporting without this read knowing it.
func (s *hostSysRead) unknownAlive() bool {
	return s.planErr != nil || s.seenErr != nil && (s.cpuErr != nil || s.memErr != nil)
}

// buildHostsMetric — chstore.GetHosts through the seam. gaps names the parts of
// the page that could not be read; an error only when nothing was read.
func buildHostsMetric(ctx context.Context, src metricSource, from, to time.Time) ([]chstore.HostRow, []string, error) {
	latest, ok := src.(latestSource)
	if !ok {
		return nil, nil, fmt.Errorf("hosts: source %s has no latest-value read", src.Name())
	}
	from, to = chstore.ClampHostWindow(from, to)
	recent := hostsRecentFrom(from, to)
	rctx, cancel := context.WithTimeout(ctx, hostsReadBudget)
	defer cancel()
	r := &hostsReads{latestSource: latest, src: src, sem: make(chan struct{}, hostsReadsAtOnce), errs: map[int]error{}}

	cpu := &hostSlot{what: "cpu", gap: hostsGapCPU, names: chstore.InstCPUSources, by: hostGroupCPU}
	mem := &hostSlot{what: "memory", gap: hostsGapMemory, names: chstore.InstMemSources, by: hostGroupMem}
	lim := &hostSlot{what: "memory limit", gap: hostsGapLimit, names: chstore.InstLimSources, by: hostGroupMem}
	var (
		wg              sync.WaitGroup
		cpuSeen, memSen hostSeen
		sys             hostSysRead
	)
	order := 0
	for _, s := range []*hostSlot{cpu, mem, lim} {
		s.reads = make([]hostSlotRead, len(s.names))
		for i, name := range s.names {
			s.reads[i] = hostSlotRead{name: name}
			n := order
			order++
			wg.Go(func() {
				err := r.run(rctx, n, s.what+" "+name, s.gap, func(ctx context.Context) error {
					s.reads[i] = r.candidate(ctx, name, s.by, recent, to)
					return s.reads[i].err
				})
				s.reads[i].err = err
			})
		}
	}
	for i, q := range []struct {
		dst   *hostSeen
		names []string
	}{{&cpuSeen, chstore.InstCPUSources}, {&memSen, slices.Concat(chstore.InstMemSources, chstore.InstLimSources)}} {
		wg.Go(func() {
			q.dst.err = r.run(rctx, order+i, "last sample times", hostsGapSeen, func(ctx context.Context) (err error) {
				q.dst.series, err = r.MetricLastSeen(ctx, vmetrics.LastSeenQuery{Names: q.names, GroupBy: hostGroupMem,
					From: recent, To: to, MaxSeries: hostsLatestSeriesCap})
				return err
			})
		})
	}
	wg.Go(func() { sys = r.system(rctx, order+2, recent, to) })
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, nil, err // the caller left: its half answer is nobody's result
	}

	samples := foldHostSlots(cpu, mem, lim)
	addSeen(samples, cpuSeen.series)
	addSeen(samples, memSen.series)
	sysRows := sys.rows()
	unknown := cpuSeen.err != nil && cpu.failed() || memSen.err != nil && (mem.failed() || lim.failed()) || sys.unknownAlive()
	if unknown {
		r.hostsMissing()
	}
	if recent.After(from) {
		if unknown {
			r.fail(1000, "hosts that stopped reporting", hostsGapOlder, errors.New("it is not known which hosts report now"))
		} else {
			sysRows = append(sysRows, r.stopped(rctx, samples, sysRows, sys.plan, cpu, mem, lim, from, recent, to)...)
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
		}
	}
	dropHalfKnown(samples, cpu.failed(), mem.failed(), lim.failed())

	const step = 60
	fresh := hostsFresh(to, step)
	rows := foldHostRows(samples, to, step)
	rows = markUnreadSystem(chstore.MergeHostSystem(rows, sysRows, fresh), sysRows, &sys, fresh)
	if len(rows) == 0 && len(r.errs) > 0 {
		return nil, nil, r.firstErr()
	}
	sort.Strings(r.gaps)
	return rows, r.gaps, nil
}

// foldHostSlots — SAF: the candidates' answers in priority order, whichever
// came first.
func foldHostSlots(cpu, mem, lim *hostSlot) map[[2]string]*hostSample {
	samples := map[[2]string]*hostSample{}
	for _, s := range []*hostSlot{cpu, mem, lim} {
		filled := map[[2]string]string{}
		fill := map[*hostSlot]func(*hostSample, chstore.SpanMetricSeries, chstore.SpanMetricPoint){cpu: fillCPU, mem: fillMem, lim: fillLim}[s]
		failed := false
		for _, rd := range s.reads {
			foldCandidate(rd.series, rd.name, rd.agg, filled, samples, func(sm *hostSample, ser chstore.SpanMetricSeries, p chstore.SpanMetricPoint) {
				fill(sm, ser, p)
				sm.current = true
				sm.memLater = sm.memLater || s == mem && failed
			})
			failed = failed || rd.err != nil
			if failed && s == lim {
				break // a later limit could be another one than the host's own
			}
		}
	}
	return samples
}

// addSeen — SAF: sample times into the samples; a pair without a value is
// still a host.
func addSeen(samples map[[2]string]*hostSample, seen []chstore.SpanMetricSeries) {
	for _, ser := range seen {
		p, ok := latestPoint(ser)
		key := [2]string{groupKeyAt(ser, 0), groupKeyAt(ser, 1)}
		if !ok || key[0] == "" {
			continue
		}
		if s, t := sampleOf(samples, key), time.Unix(0, p.Time); t.After(s.lastSeen) {
			s.lastSeen = t
		}
	}
}

// dropHalfKnown — SAF: after a failed read a host's total is shown only when
// every service on it has its value; otherwise the sum would be too small.
func dropHalfKnown(samples map[[2]string]*hostSample, cpu, mem, lim bool) {
	noCPU, noMem, noLim := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, s := range samples {
		noCPU[s.host] = noCPU[s.host] || cpu && !s.hasCPU
		noMem[s.host] = noMem[s.host] || mem && !s.hasMem
		// Process memory is no share of a JVM heap.
		noLim[s.host] = noLim[s.host] || lim && !s.hasLim || s.memLater && s.limHeap
	}
	for _, s := range samples {
		if noCPU[s.host] {
			s.cpu, s.hasCPU = 0, false
		}
		if noMem[s.host] {
			s.mem, s.memCap, s.hasMem = 0, 0, false
		}
		if noMem[s.host] || noLim[s.host] {
			s.lim, s.hasLim, s.limHeap = 0, false, false
		}
	}
}

// sysNames — SAF: host label → the readable system.* metrics that carry it.
func (p hostSysPlan) sysNames() map[string][]string {
	out := map[string][]string{}
	for _, l := range []vmetrics.HostSysLabels{p.CPU, p.MemUse, p.MemUtil} {
		if l.OK() {
			out[l.Host] = append(out[l.Host], l.Metric)
		}
	}
	return out
}

type hostSysQuery struct {
	what string
	ok   bool
	f    chstore.MetricQueryFilter
	host string
	dst  *[]chstore.SpanMetricSeries
	err  *error
}

func (s *hostSysRead) queries(from, to time.Time, utilErr *error) []hostSysQuery {
	return []hostSysQuery{
		{chstore.HostSysCPUUtil, s.plan.CPU.OK(), vmetrics.HostSysCPUFilter(s.plan.CPU, "", true, from, to, 0, 0), s.plan.CPU.Host, &s.cpu, &s.cpuErr},
		{chstore.HostSysMemUse, s.plan.MemUse.OK(), vmetrics.HostSysMemFilter(s.plan.MemUse, "", false, from, to, 0, 0), s.plan.MemUse.Host, &s.mem, &s.memErr},
		{chstore.HostSysMemUtil, s.plan.MemUtil.OK(), vmetrics.HostSysUtilFilter(s.plan.MemUtil, from, to, 0, 0), s.plan.MemUtil.Host, &s.util, utilErr},
	}
}

// system — labels first, then the values and the sample times.
func (r *hostsReads) system(ctx context.Context, order int, from, to time.Time) hostSysRead {
	s := hostSysRead{seen: map[string]time.Time{}}
	s.planErr = r.run(ctx, order, "system.* labels", hostsGapSystem, func(ctx context.Context) (err error) {
		s.plan, err = hostSysPlanFor(ctx, r.src)
		return err
	})
	if s.planErr != nil { // a metric whose labels are unknown is unread, not absent
		if !s.plan.CPU.OK() {
			s.cpuErr = s.planErr
		}
		if !s.plan.MemUse.OK() {
			s.memErr = s.planErr
		}
	}
	var utilErr error
	r.readSystem(ctx, order+1, &s, s.queries(from, to, &utilErr), vmetrics.LatestQuery{},
		vmetrics.LastSeenQuery{From: from, To: to}, hostsGapSystem, hostsGapSeen)
	return s
}

func (r *hostsReads) readSystem(ctx context.Context, order int, s *hostSysRead, queries []hostSysQuery, q vmetrics.LatestQuery, seen vmetrics.LastSeenQuery, gap, seenGap string) {
	var wg sync.WaitGroup
	var mu sync.Mutex
	for i, sq := range queries {
		if !sq.ok {
			continue
		}
		wg.Go(func() {
			*sq.err = r.run(ctx, order+i, sq.what, gap, func(ctx context.Context) (err error) {
				q := q
				q.Filter, q.StoppedBy = sq.f, []string{sq.host}
				q.Filter.MaxSeries = hostsLatestSeriesCap
				*sq.dst, err = r.QueryMetricLatest(ctx, q)
				if errors.Is(err, vmetrics.ErrPartial) {
					*sq.dst = nil // a missing state or CPU changes the number
				}
				return err
			})
		})
	}
	for label, names := range s.plan.sysNames() {
		wg.Go(func() {
			err := r.run(ctx, order+len(queries), "system.* sample times", seenGap, func(ctx context.Context) error {
				q := seen
				q.Names, q.GroupBy, q.MaxSeries = names, []string{label}, hostsLatestSeriesCap
				out, err := r.MetricLastSeen(ctx, q)
				mu.Lock()
				defer mu.Unlock()
				for _, ser := range out {
					h := groupKeyAt(ser, 0)
					if p, ok := latestPoint(ser); ok && h != "" && time.Unix(0, p.Time).After(s.seen[h]) {
						s.seen[h] = time.Unix(0, p.Time)
					}
				}
				return err
			})
			if err != nil {
				mu.Lock()
				s.seenErr = err
				mu.Unlock()
			}
		})
	}
	wg.Wait()
}

// rows — SAF: the hosts measured in the current window.
func (s *hostSysRead) rows() []chstore.HostSystemRow {
	rows := foldHostSysSeries(s.cpu, s.mem, s.util)
	for i := range rows {
		t := s.seen[rows[i].Host]
		rows[i].LastSeen, rows[i].Current = t, t.IsZero()
	}
	return rows
}

// markUnreadSystem — SAF: a server whose system.* values could not be read
// stays in the list with unknown values; its processes' sum is not the machine's.
func markUnreadSystem(rows []chstore.HostRow, sysRows []chstore.HostSystemRow, s *hostSysRead, fresh time.Time) []chstore.HostRow {
	if s.cpuErr == nil && s.memErr == nil {
		return rows
	}
	at := make(map[string]int, len(rows))
	for i, r := range rows {
		at[r.Host] = i
	}
	read := make(map[string]chstore.HostSystemRow, len(sysRows))
	for _, r := range sysRows {
		read[r.Host] = r
	}
	for h, t := range s.seen {
		i, ok := at[h]
		if !ok {
			rows = append(rows, chstore.HostRow{Host: h, Services: []string{}})
			i = len(rows) - 1
			at[h] = i
		} else if !rows[i].HostLevel {
			rows[i].App = &chstore.HostAppUsage{CPUPct: rows[i].CPUPct, HasCPU: rows[i].HasCPU, MemBytes: rows[i].MemBytes,
				MemPct: rows[i].MemPct, MemLimitBytes: rows[i].MemLimitBytes, MemLimitKind: rows[i].MemLimitKind}
		}
		rows[i].HostLevel, rows[i].Up = true, rows[i].Up || t.After(fresh)
		rows[i].LastSeen = max(rows[i].LastSeen, t.UnixNano())
	}
	for i := range rows {
		h := &rows[i]
		if !h.HostLevel {
			continue
		}
		if s.cpuErr != nil && !read[h.Host].HasCPU {
			h.CPUPct, h.HasCPU = 0, false
		}
		if s.memErr != nil && read[h.Host].MemUsed <= 0 {
			h.MemBytes, h.MemPct, h.MemTotalBytes, h.MemLimitBytes, h.MemLimitKind = 0, 0, 0, 0, ""
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].CPUPct != rows[j].CPUPct {
			return rows[i].CPUPct > rows[j].CPUPct
		}
		return rows[i].Host < rows[j].Host
	})
	return rows
}

// stopped — the hosts seen in [from, recent] with no sample since: the app
// pairs go into samples, the servers come back as rows. Best effort: what fails
// here is hostsGapOlder, the current list stands.
func (r *hostsReads) stopped(ctx context.Context, samples map[[2]string]*hostSample, sysNow []chstore.HostSystemRow, plan hostSysPlan,
	cpu, mem, lim *hostSlot, from, recent, to time.Time) []chstore.HostSystemRow {
	ctx, cancel := context.WithTimeout(ctx, hostsStoppedBudget)
	defer cancel()
	const order = 1000
	var (
		wg   sync.WaitGroup
		seen []chstore.SpanMetricSeries
		sys  = hostSysRead{plan: plan, seen: map[string]time.Time{}}
		old  = &hostSlot{names: cpu.present()}
	)
	old.reads = make([]hostSlotRead, len(old.names))
	wg.Go(func() {
		_ = r.run(ctx, order, "hosts that stopped reporting", hostsGapOlder, func(ctx context.Context) (err error) {
			seen, err = r.MetricLastSeen(ctx, vmetrics.LastSeenQuery{Names: cpu.names, GroupBy: hostGroupMem,
				From: from, To: to, StoppedAt: recent, MaxSeries: hostsLatestSeriesCap})
			return err
		})
	})
	for i, name := range old.names {
		wg.Go(func() {
			_ = r.run(ctx, order+1+i, "last "+name+" of stopped hosts", hostsGapOlder, func(ctx context.Context) error {
				agg, by := hostAgg(name, cpu.by)
				out, err := r.QueryMetricLatest(ctx, vmetrics.LatestQuery{StoppedAt: recent, StoppedBy: hostGroupMem,
					Filter: chstore.MetricQueryFilter{Name: name, Aggregation: agg, GroupBy: by, From: from, To: to, MaxSeries: hostsLatestSeriesCap}})
				old.reads[i] = hostSlotRead{name: name, agg: agg, series: out, err: err}
				return err
			})
		})
	}
	wg.Go(func() {
		var utilErr error
		r.readSystem(ctx, order+10, &sys, sys.queries(from, to, &utilErr), vmetrics.LatestQuery{StoppedAt: recent},
			vmetrics.LastSeenQuery{From: from, To: to, StoppedAt: recent}, hostsGapOlder, hostsGapOlder)
	})
	wg.Wait()

	// Only a pair whose time is known is listed as stopped.
	older := map[[2]string]*hostSample{}
	addSeen(older, seen)
	for k := range older {
		if samples[k] != nil {
			delete(older, k)
		}
	}
	filled := map[[2]string]string{}
	for _, rd := range old.reads {
		for _, ser := range rd.series {
			if older[[2]string{groupKeyAt(ser, 0), groupKeyAt(ser, 1)}] != nil {
				foldCandidate([]chstore.SpanMetricSeries{ser}, rd.name, rd.agg, filled, older, fillCPU)
			}
		}
	}
	r.stoppedMemory(ctx, order+20, older, mem.present(), lim.present(), from, recent)
	for k, s := range older {
		if samples[k] == nil {
			samples[k] = s
		}
	}

	now := make(map[string]bool, len(sysNow))
	for _, s := range sysNow {
		now[s.Host] = true
	}
	var rows []chstore.HostSystemRow
	for _, s := range sys.rows() {
		if !now[s.Host] && !s.LastSeen.IsZero() {
			rows = append(rows, s)
		}
	}
	return rows
}

// stoppedMemory — memory and limit of the hosts that stopped last. A range read
// of a few hosts: a sum over the whole window would also count the processes
// that were restarted in it.
func (r *hostsReads) stoppedMemory(ctx context.Context, order int, older map[[2]string]*hostSample, mem, lim []string, from, to time.Time) {
	hosts := lastStopped(older, hostsStoppedCap)
	step := hostsMetricStep(from, to)
	var wg sync.WaitGroup
	var mu sync.Mutex
	for i := 0; i < len(hosts); i += hostsStoppedChunk {
		only := []chstore.FilterExpr{{Key: "host.name", Op: "IN", Values: hosts[i:min(i+hostsStoppedChunk, len(hosts))]}}
		wg.Go(func() {
			_ = r.run(ctx, order+i, "memory of stopped hosts", hostsGapOlder, func(ctx context.Context) error {
				got := map[[2]string]*hostSample{}
				if err := collectHostSamples(ctx, r.src, mem, hostGroupMem, only, from, to, step, got, fillMem); err != nil {
					return err
				}
				limErr := collectHostSamples(ctx, r.src, lim, hostGroupMem, only, from, to, step, got, fillLim)
				mu.Lock()
				defer mu.Unlock()
				for k, g := range got {
					if limErr != nil {
						g.lim, g.hasLim, g.limHeap = 0, false, false
					}
					if s := older[k]; s != nil { // keep the exact time and the CPU
						g.lastSeen, g.cpu, g.hasCPU, g.zone = s.lastSeen, s.cpu, s.hasCPU, s.zone
					}
					older[k] = g
				}
				return limErr
			})
		})
	}
	wg.Wait()
}

// lastStopped — SAF: at most limit host names, the last to stop first.
func lastStopped(older map[[2]string]*hostSample, limit int) []string {
	seen := map[string]time.Time{}
	for k, s := range older {
		if s.lastSeen.After(seen[k[0]]) {
			seen[k[0]] = s.lastSeen
		}
	}
	hosts := make([]string, 0, len(seen))
	for h := range seen {
		hosts = append(hosts, h)
	}
	sort.Slice(hosts, func(i, j int) bool {
		if a, b := seen[hosts[i]], seen[hosts[j]]; !a.Equal(b) {
			return a.After(b)
		}
		return hosts[i] < hosts[j]
	})
	return hosts[:min(len(hosts), limit)]
}
