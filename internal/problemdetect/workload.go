package problemdetect

// workload.go — Thanos'tan iş yükü: hazır pod yok, bellek yetersizliği, çökme
// (§2.3). Cluster başına dakikada bir sorgu, yeni bellek ölümü varsa bir tane
// daha. Bir cluster'ın hatası yalnız onu ölçülemedi yapar. Pod → iş yükü →
// servis bağı yalnız canlı dizinden gelir; addan tahmin edilmez.

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/ml"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemcore/detect"
	"github.com/cilcenk/coremetry/internal/thanos"
)

const (
	thanosBudget = 15 * time.Second
	freshSec     = 120 // yeni ölüm penceresi (ml OOMKillsExpr'in en azı)
	workloadKeep = 4 * hourSec
)

// Birleşik sorgunun kolları (w etiketi).
const (
	armAny   = "n"   // kube-state-metrics verisi var
	armDep   = "dep" // hazır pod'u olmayan Deployment
	armSts   = "sts"
	armWas   = "was"  // hazır pod'u olmayan ama son bir günde hazır görülmüş iş yükü
	armOOM   = "oom"  // yeni bellek ölümü
	armCrash = "cr"   // yeni çökme
	armCr15  = "cr15" // 15 dakikadaki çökme
)

type clusterState struct {
	asked  int64           // son sorulan dakika
	ok     map[int64]bool  // ölçülen dakikalar
	capped map[string]bool // tavana değen kollar
	lost   int             // canlı dizinde iş yüküne bağlanamayan pod
	note   string

	dir  bool             // canlı dizin en az bir kez okundu
	apps map[string]int64 // namespace → telemetri gönderen iş yükü en son görüldü
}

const appsKeep = 2 * daySec // tatilde susan uygulama platform sayılmasın

// kills — sayılan olgunun son hâli.
type kills struct {
	n, pods     int
	first, last int64 // unix sn; last 0 = hiç görülmedi
	loop        bool
}

type workloadState struct {
	id, cluster, service string
	total                int            // canlı pod
	down                 map[int64]bool // hazır pod'u olmayan dakikalar
	was                  int64          // önceden hazırken durduğu son dakika; 0 = bilinmiyor
	oom, crash           kills
	seen                 int64
}

func (d *Detector) workload(id string, end int64) *workloadState {
	w := d.workloads[id]
	if w == nil {
		ref, _ := entity.ParseID(id)
		w = &workloadState{id: id, cluster: ref.ClusterID, down: map[int64]bool{}}
		d.workloads[id] = w
	}
	w.seen = end
	return w
}

// adoptWorkload — devralınan olayın son ölümü bilinmiyor: sessizlik şimdiden
// sayılır.
func (d *Detector) adoptWorkload(key epKey, endNs int64) {
	end := endNs / int64(time.Second)
	w := d.workload(key.ent, end)
	switch key.measure {
	case pc.MOOM:
		w.oom = kills{n: 1, first: end, last: end}
	case pc.MCrash:
		w.crash = kills{n: detect.CrashRule.Need, first: end, last: end}
	}
}

func (d *Detector) anyOpen(id string) bool {
	for _, m := range []string{pc.MWorkloadDown, pc.MOOM, pc.MCrash} {
		if d.isOpen(epKey{measure: m, ent: id}) {
			return true
		}
	}
	return false
}

// workloadExpr — cluster'ın tek sorgusu.
func workloadExpr(nsm string) string {
	arm := func(expr, w string) string { return fmt.Sprintf(`label_replace(%s, "w", "%s", "", "")`, expr, w) }
	down := func(want, ready, name string) string {
		by := "max by (namespace, " + name + ") ("
		return "(" + by + ml.KubeSel(want, nsm) + ") > 0 and on (namespace, " + name + ") (" + by + ml.KubeSel(ready, nsm) + ") == 0))"
	}
	// Hiç hazır görülmemiş iş yükü yeni bir arıza değildir: motor ilk baktığında
	// zaten duran her şeyi P1 açıyordu (operatör, 2027-01-01).
	was := func(want, ready, name string) string {
		var past []string
		for _, ago := range []string{"1h", "6h", "1d"} {
			past = append(past, "max by (namespace, "+name+") ("+ml.KubeSel(ready, nsm)+" offset "+ago+") > 0")
		}
		return "(" + down(want, ready, name) + " and on (namespace, " + name + ") (" + strings.Join(past, " or ") + "))"
	}
	return strings.Join([]string{
		arm("(count("+ml.KubeSel("kube_deployment_spec_replicas", nsm)+") or count("+ml.KubeSel("kube_statefulset_replicas", nsm)+"))", armAny),
		arm(down("kube_deployment_spec_replicas", "kube_deployment_status_replicas_ready", "deployment"), armDep),
		arm(down("kube_statefulset_replicas", "kube_statefulset_status_replicas_ready", "statefulset"), armSts),
		arm(was("kube_deployment_spec_replicas", "kube_deployment_status_replicas_ready", "deployment"), armWas),
		arm(was("kube_statefulset_replicas", "kube_statefulset_status_replicas_ready", "statefulset"), armWas),
		arm(ml.OOMKillsExpr(freshSec, nsm), armOOM),
		arm(ml.PodRestartsExpr(fmt.Sprintf("%ds", freshSec), nsm), armCrash),
		arm(ml.PodRestartsExpr(fmt.Sprintf("%dm", detect.CrashRule.Window), nsm), armCr15),
	}, " or ")
}

type clusterRead struct {
	rows, extras   []ml.ThanosSample
	err, extrasErr error
}

// readClusters — sorguları başlatır; dönen işlev biteni bekler ve belleğe
// işler. VM sorgularıyla yan yana koşar: ikisi de dış kaynağı bekler.
func (r *run) readClusters(ctx context.Context) (finish func()) {
	d := r.d
	if d.o.Thanos == nil {
		return func() {}
	}
	all := d.o.Thanos.Clusters()
	known := map[string]bool{}
	var ask []ml.ThanosCluster
	for _, c := range all {
		known[c.ID] = true
		st := d.clusters[c.ID]
		if st == nil {
			st = &clusterState{ok: map[int64]bool{}, apps: map[string]int64{}}
			d.clusters[c.ID] = st
		}
		if st.asked == r.end || d.wait.active("thanos:"+c.ID, r.now) {
			continue
		}
		st.asked = r.end
		ask = append(ask, c)
	}
	maps.DeleteFunc(d.clusters, func(id string, _ *clusterState) bool { return !known[id] })
	if len(ask) == 0 {
		return func() {}
	}
	var mu sync.Mutex
	got := map[string]*clusterRead{}
	pods := map[string][]entity.LivePod{}
	var wg sync.WaitGroup
	ctx, cancel := context.WithTimeout(ctx, thanosBudget)
	at := time.Unix(r.end, 0)
	wg.Go(func() {
		ml.ForClusters(ctx, ask, func(ctx context.Context, c ml.ThanosCluster) {
			x := &clusterRead{}
			nsm := thanos.NamespaceMatcher(c.NamespaceFilter)
			x.rows, x.err = d.o.Thanos.Instant(ctx, c.ID, workloadExpr(nsm), at)
			ns := map[string]bool{}
			for _, row := range ml.OOMRows(x.rows) {
				if row.W == armOOM {
					ns[row.NS] = true
				}
			}
			if x.err == nil && len(ns) > 0 {
				x.extras, x.extrasErr = d.o.Thanos.Instant(ctx, c.ID, ml.OOMExtrasExpr(slices.Sorted(maps.Keys(ns)), nsm), at)
			}
			mu.Lock()
			got[c.ID] = x
			mu.Unlock()
		})
	})
	if d.o.Live != nil {
		wg.Go(func() {
			views, ok := d.o.Live.ClusterViews(ctx)
			if !ok {
				return
			}
			for _, v := range views {
				if v != nil {
					pods[v.ClusterID] = v.Pods
				}
			}
		})
	}
	return func() {
		wg.Wait()
		cancel()
		for _, c := range ask {
			r.applyCluster(c.ID, got[c.ID], pods[c.ID])
		}
	}
}

func (r *run) applyCluster(id string, x *clusterRead, pods []entity.LivePod) {
	d, st, key := r.d, r.d.clusters[id], "thanos:"+id
	st.note = ""
	if x.err != nil {
		r.fail(key + ": " + x.err.Error())
		if ml.HeavyVMError(x.err) {
			d.wait.fail(key, r.now)
		}
		return
	}
	delete(d.wait, key)
	if x.extrasErr != nil {
		r.fail(key + " bellek: " + x.extrasErr.Error())
	}
	n, present := map[string]int{}, false
	for _, s := range x.rows {
		w := s.Labels["w"]
		n[w]++
		present = present || w == armAny && s.Value > 0
	}
	if !present {
		st.note = "iş yükü (" + id + "): kube-state-metrics verisi yok"
		return
	}
	st.ok[r.end], st.capped = true, map[string]bool{}
	for _, w := range []string{armOOM, armCrash, armCr15} {
		st.capped[w] = n[w] >= ml.OOMMaxRows
	}

	byWl := map[string][]entity.LivePod{}
	wlOf := map[string]string{}
	st.dir = st.dir || len(pods) > 0
	maps.DeleteFunc(st.apps, func(_ string, at int64) bool { return at < r.end-appsKeep })
	for _, p := range pods {
		if len(p.Services) > 0 {
			st.apps[p.Namespace] = r.end
		}
		if wl := entity.CanonicalID(p.Workload); strings.HasPrefix(wl, "wl:") {
			byWl[wl] = append(byWl[wl], p)
			wlOf[p.Namespace+"/"+p.Name] = wl
		}
	}
	for _, s := range x.rows {
		arm := s.Labels["w"]
		// Platform bileşenleri (depolama, pipeline, izleme) uygulama arızası değildir;
		// adı listede olmayanı reach ayırır.
		if arm != armDep && arm != armSts && arm != armWas || entity.IsSystemNamespace(s.Labels["namespace"]) {
			continue
		}
		kind, name := "Deployment", s.Labels["deployment"]
		if name == "" {
			kind, name = "StatefulSet", s.Labels["statefulset"]
		}
		if name == "" {
			continue
		}
		w := d.workload(entity.CanonicalID(entity.WorkloadID(id, s.Labels["namespace"], kind, name)), r.end)
		if arm == armWas {
			w.was = r.end
		} else {
			w.down[r.end] = true
		}
	}

	type sum struct {
		n    int
		pods map[string]bool
	}
	lost := map[string]bool{}
	group := func(rows []ml.OOMRow, arm string) map[string]*sum {
		out := map[string]*sum{}
		for _, row := range rows {
			if row.W != arm {
				continue
			}
			pod := row.NS + "/" + row.Pod
			wl := wlOf[pod]
			if wl == "" {
				lost[pod] = true
				continue
			}
			if out[wl] == nil {
				out[wl] = &sum{pods: map[string]bool{}}
			}
			out[wl].n += int(math.Round(row.V))
			out[wl].pods[pod] = true
		}
		return out
	}
	rows, extras := ml.OOMRows(x.rows), ml.OOMRows(x.extras)
	total30 := group(extras, "30")
	for wl, s := range group(rows, armOOM) {
		w := d.workload(wl, r.end)
		if t := total30[wl]; t != nil && t.n >= s.n {
			s = t
		}
		w.oom.hit(r.end, detect.OOMRule.Quiet)
		w.oom.n, w.oom.pods, w.total = s.n, len(s.pods), len(byWl[wl])
		w.oom.loop = w.oom.loop || detect.OOMLoop(s.n, len(s.pods), w.total)
	}
	for wl := range group(rows, armCrash) {
		d.workload(wl, r.end).crash.hit(r.end, detect.CrashRule.Quiet)
	}
	crashed := group(rows, armCr15)
	for wl, s := range crashed {
		d.workload(wl, r.end).crash.n = s.n
	}
	for wl, w := range d.workloads {
		if w.cluster != id {
			continue
		}
		if crashed[wl] == nil && !st.capped[armCr15] {
			w.crash.n = 0
		}
		if svc := ml.DominantService(byWl[wl]); svc != "" {
			w.service = svc // pod'u kalmayan iş yükünün servisi hatırlanır
		}
	}
	st.lost = len(lost)
}

// hit — bu dakika yeni ölüm var; öncekinden quiet dakika geçtiyse yeni bölüm.
func (k *kills) hit(end int64, quiet int) {
	if k.last == 0 || end-k.last >= int64(quiet)*minuteSec {
		*k = kills{first: end}
	}
	k.last = end
}

func (d *Detector) judgeWorkloads(r *run, res *Result) {
	c := &res.Coverage
	c.Clusters = len(d.clusters)
	for _, id := range slices.Sorted(maps.Keys(d.clusters)) {
		st := d.clusters[id]
		for m := range st.ok {
			if m < r.end-workloadKeep {
				delete(st.ok, m)
			}
		}
		if st.note != "" {
			c.Unmeasured = append(c.Unmeasured, st.note)
		}
		if !st.ok[r.end] {
			c.BlindClusters = append(c.BlindClusters, id)
			res.Blind = append(res.Blind, pc.Scope{Source: srcThanos, Cluster: id})
			continue
		}
		c.ClustersMeasured++
		c.PodsUnresolved += st.lost
	}
	for _, id := range slices.Sorted(maps.Keys(d.workloads)) {
		w := d.workloads[id]
		st := d.clusters[w.cluster]
		ok := st != nil && st.ok[r.end]
		d.judgeDown(r, w, st, ok, res)
		d.judgeKills(r, w, pc.MOOM, &w.oom, detect.OOMRule, ok && (w.oom.last == r.end || !st.capped[armOOM]), res)
		d.judgeKills(r, w, pc.MCrash, &w.crash, detect.CrashRule, ok && (w.crash.last == r.end || !st.capped[armCrash] && !st.capped[armCr15]), res)
	}
}

// reach — iş yükünün kullanıcıyla bağı; platform bileşeni Problem açmaz.
func (d *Detector) reach(w *workloadState) detect.Reach {
	ref, _ := entity.ParseID(w.id)
	st := d.clusters[w.cluster]
	return detect.Reached(entity.IsSystemNamespace(ref.Namespace), st != nil && st.dir, st != nil && st.apps[ref.Namespace] > 0, w.service)
}

// lostLoad — iş yükü dururken servise gelmeyen istek (5 dakikada).
func (d *Detector) lostLoad(svc string, r *run) float64 {
	if svc == "" {
		return 0
	}
	hours := d.baseHours(r.hour())
	for f := range d.fams {
		b := d.baselineOf(seriesKey{f, svc}, hours)
		if !b.loadOK || !(b.load > 0) {
			continue
		}
		fr := d.frames[r.end]
		if fr == nil {
			return 0
		}
		if p := fr.winner(svc, len(d.fams)); p.ok || fr.rt[f].full() { // satırı olmayan servisin yükü 0'dır
			return detect.LostLoad(b.load, p.Load)
		}
		return 0
	}
	return 0
}

func (d *Detector) judgeDown(r *run, w *workloadState, st *clusterState, ok bool, res *Result) {
	maps.DeleteFunc(w.down, func(m int64, _ bool) bool { return m < r.end-workloadKeep })
	key := epKey{measure: pc.MWorkloadDown, ent: w.id}
	// Açık olay sürer: uzun arızada bir gün öncesi de hazır değildir.
	fresh := w.was > 0 && w.was >= r.end-workloadKeep
	if !ok || !d.isOpen(key) && (len(w.down) == 0 || !fresh) {
		d.track(key, nil, r, &res.Events)
		return
	}
	v := detect.Lasting(func(back int) detect.FactState {
		m := r.end - int64(back)*minuteSec
		switch {
		case !st.ok[m]:
			return detect.FactBlind
		case w.down[m]:
			return detect.FactOn
		}
		return detect.FactOff
	}, detect.WorkloadDownRule)
	lost := 0.0
	if v.Fire {
		lost = d.lostLoad(w.service, r)
	}
	d.track(key, &reading{seen: true, svc: w.service, closeAt: detect.WorkloadDownRule.Clean, lost: lost,
		evidence: d.reach(w) == detect.ReachPlatform,
		start:    (r.end - int64(v.Since+1)*minuteSec) * int64(time.Second),
		v:        detect.Verdict{Fire: v.Fire, CleanRun: v.CleanRun}}, r, &res.Events)
}

// judgeKills — kapanışa dek CleanRun 0'dır: teyit bu olayları elemez.
func (d *Detector) judgeKills(r *run, w *workloadState, measure string, k *kills, rule detect.CountRule, ok bool, res *Result) {
	key := epKey{measure: measure, ent: w.id}
	if k.last == 0 {
		return
	}
	if !ok {
		d.track(key, nil, r, &res.Events)
		return
	}
	quiet := int((r.end - k.last) / minuteSec)
	x := &reading{seen: true, svc: w.service, closeAt: rule.Quiet, evidence: d.reach(w) == detect.ReachPlatform, start: (k.first - minuteSec) * int64(time.Second),
		v: detect.Verdict{Fire: rule.Fire(k.n) && !rule.Clear(quiet), Observed: float64(k.n), Threshold: float64(rule.Need), Peak: float64(k.n)}}
	if measure == pc.MOOM && !k.loop {
		x.class = pc.ClsResource
	}
	if rule.Clear(quiet) {
		x.v.CleanRun = quiet
	}
	d.track(key, x, r, &res.Events)
}
