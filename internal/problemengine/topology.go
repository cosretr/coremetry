package problemengine

import (
	"math"
	"slices"

	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemdetect"
)

const (
	maxCallees = 64
	maxParents = 64
)

// topology — problemcore.Topology'nin entity_relations + canlı dizin karşılığı.
type topology struct {
	callees map[string][]string
	targets map[string][]string // kesilmemiş çağrılan listesi; yalnız hedef çözmek için
	callers map[string]int
	// callersOf — çağıran yönü okunmuş varlıklar; nil: verilen kenarlar tam
	// kabul edilir. Yalnız çağrılan yönünden görülen varlığın çağıran sayısı
	// eksik olur, "bilinmiyor" denir.
	callersOf map[string]bool
	parents   map[string][]string
	share     map[[2]string]int // servis, node → pod
	pods      map[string]int    // servis → node'u bilinen pod
	podIDs    map[string]string // pod adı → kimlik; "" = birden çok
	truncated bool
	// measured — çağıran varlık → istemci ölçüsü okunan ham hedefler; yalnız
	// kendi tespitinde dolu.
	measured map[string][]measuredTarget
}

type measuredTarget struct {
	raw   string
	class problemcore.Class
	clean bool
}

// NewTopology — SAF. rels: calls (çağıran → çağrılan) ve serves (iş yükü →
// servis); views: cluster görüntüleri ve host görüntüsü. truncated: okuma
// eksik, bu tikte bağ kurulmaz. Measured kendi tespiti yokken hep false: hangi
// çağıran × hedef serisinin var olduğu bilinmez.
func NewTopology(rels []entity.Relation, views []*entity.LiveView, truncated bool) problemcore.Topology {
	return newTopology(rels, views, truncated, nil)
}

// cutTopology — aynı graf, "eksik" işaretli: olay listesi kesildiyse görünen
// olaylardan bağ kurmak yanlış kök üretir.
type cutTopology struct{ *topology }

func (cutTopology) Truncated() bool { return true }

type set map[string]map[string]bool

func (s set) add(k, v string) {
	if k == "" || v == "" || k == v {
		return
	}
	if s[k] == nil {
		s[k] = map[string]bool{}
	}
	s[k][v] = true
}

func (s set) sorted(limit int) map[string][]string {
	out := make(map[string][]string, len(s))
	for k, m := range s {
		vs := make([]string, 0, len(m))
		for v := range m {
			vs = append(vs, v)
		}
		slices.Sort(vs)
		out[k] = vs[:min(limit, len(vs))]
	}
	return out
}

func newTopology(rels []entity.Relation, views []*entity.LiveView, truncated bool, callersOf map[string]bool) *topology {
	callees, callers, parents := set{}, set{}, set{}
	t := &topology{callersOf: callersOf, share: map[[2]string]int{}, pods: map[string]int{}, podIDs: map[string]string{}, truncated: truncated}
	for _, r := range rels {
		switch r.Type {
		case entity.RelCalls:
			callees.add(r.ParentID, r.ChildID)
			callers.add(r.ChildID, r.ParentID)
		case entity.RelServes:
			parents.add(r.ChildID, entity.CanonicalID(r.ParentID))
		}
	}
	for _, v := range views {
		if v == nil {
			continue
		}
		for _, p := range v.Pods {
			pod := entity.PodID(v.ClusterID, p.Namespace, p.Name)
			if old, ok := t.podIDs[p.Name]; !ok {
				t.podIDs[p.Name] = pod
			} else if old != pod {
				t.podIDs[p.Name] = ""
			}
			node, wl := "", ""
			if p.Node != "" {
				node = entity.NodeID(v.ClusterID, p.Node)
			}
			if p.Workload != "" {
				wl = entity.CanonicalID(p.Workload)
				parents.add(pod, wl)
				parents.add(wl, node)
			} else {
				parents.add(pod, node)
			}
			for _, s := range p.Services {
				svc := entity.ServiceID(s.Name)
				if wl != "" {
					parents.add(svc, wl)
				} else {
					parents.add(svc, node)
				}
				if node != "" {
					t.share[[2]string{svc, node}]++
					t.pods[svc]++
				}
			}
		}
		for _, h := range v.Hosts {
			for _, s := range h.Services {
				parents.add(entity.ServiceID(s.Name), entity.HostID(h.Name))
			}
		}
	}
	t.targets = callees.sorted(math.MaxInt)
	t.callees = make(map[string][]string, len(t.targets))
	for k, v := range t.targets {
		t.callees[k] = v[:min(maxCallees, len(v))]
	}
	t.parents = parents.sorted(maxParents)
	t.callers = make(map[string]int, len(callers))
	for k, m := range callers {
		t.callers[k] = len(m)
	}
	return t
}

func (t *topology) Callees(id string) []string { return t.callees[id] }
func (t *topology) Parents(id string) []string { return t.parents[id] }
func (t *topology) Truncated() bool            { return t.truncated }

// setMeasured — bu tikin istemci ölçüleri; nil: bilinmiyor.
func (t *topology) setMeasured(m map[problemdetect.MeasuredKey]bool) {
	t.measured = make(map[string][]measuredTarget, len(m)/2)
	for k, clean := range m {
		id := entity.ServiceID(k.Caller)
		t.measured[id] = append(t.measured[id], measuredTarget{k.TargetRaw, k.Class, clean})
	}
}

// Measured — çağıranın bu hedefe çağrıları ölçülüyor ve temiz. Kuşkuda false:
// yanlış "temiz" gerçek bağı reddederdi. Hedefe çözülen her ham ad temiz olmalı.
func (t *topology) Measured(caller, callee string, class problemcore.Class) bool {
	found := false
	for _, m := range t.measured[caller] {
		if m.class != class {
			continue
		}
		if id, n := ResolveTarget(m.raw, t.targets[caller]); n != 1 || id != callee {
			continue
		}
		if !m.clean {
			return false
		}
		found = true
	}
	return found
}

// unresolved — çağrılanları okunmuş çağıranlarda tek varlığa çözülemeyen ham
// hedef sayısı.
func (t *topology) unresolved() (none, many int) {
	for caller, l := range t.measured {
		if len(t.targets[caller]) == 0 {
			continue
		}
		seen := map[string]bool{}
		for _, m := range l {
			if seen[m.raw] {
				continue
			}
			seen[m.raw] = true
			switch _, n := ResolveTarget(m.raw, t.targets[caller]); {
			case n == 0:
				none++
			case n > 1:
				many++
			}
		}
	}
	return none, many
}

func (t *topology) Callers(id string) (int, bool) {
	if t.callersOf != nil && !t.callersOf[id] {
		return 0, false
	}
	n, ok := t.callers[id]
	return n, ok
}

func (t *topology) PodShare(service, node string) (onNode, total int, ok bool) {
	total = t.pods[service]
	return t.share[[2]string{service, node}], total, total > 0
}

// podID — adı tek bir canlı pod'a uyan pod'un kimliği.
func (t *topology) podID(name string) (string, bool) {
	id := t.podIDs[name]
	return id, id != ""
}
