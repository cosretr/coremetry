package mcptools

// dependency_route.go — A'dan B'ye çağrı yolu: topoloji kenarlarında genişlik
// öncelikli arama. Yolu sunucu bulur; model atlama atlama araç çağırmaz.

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	pathMaxDepth = 4 // atlama başına tek sınırlı MV okuması
	pathMaxFound = 5
)

// FoundPath — ham düğüm kimlikleri ve kenar başına çağrı (len(Nodes)-1).
type FoundPath struct {
	Nodes []string
	Calls []uint64
}

// PathSearch — arama sonucu. Truncated: genişletilmeyen düğüm ya da dal kaldı.
type PathSearch struct {
	Service, Target string
	Depth           int
	Truncated       bool
	Paths           []FoundPath
}

// FindDependencyPath — [from, to) penceresinde service → target yolları.
func FindDependencyPath(ctx context.Context, st *chstore.Store, service, target, env string, from, to time.Time) (PathSearch, error) {
	if to.Sub(from) > chstore.DepPathMaxWindow {
		from = to.Add(-chstore.DepPathMaxWindow)
	}
	cur, none := chstore.PeriodWindow{From: from, To: to}, chstore.PeriodWindow{From: from, To: from}
	return searchPath(ctx, func(c context.Context, nodes []string) ([]chstore.DepHopEdge, error) {
		return st.DependencyHop(c, chstore.DepHopQuery{Nodes: nodes, Env: env, Cur: cur, Ref: none})
	}, service, target)
}

// pathTargetHit — SAF: servis adı tam eşleşir; veritabanı, kuyruk ve dış
// hedefte ad parçası yeter ("oracle" → db:oracle@…).
func pathTargetHit(node, target string) bool {
	kind, name := chstore.TopologyNodeIdentity(node)
	if strings.EqualFold(name, target) {
		return true
	}
	return kind != "" && strings.Contains(strings.ToLower(name), strings.ToLower(target))
}

// DependencyNodeName — düğüm kimliğinin gösterim adı.
func DependencyNodeName(id string) string {
	_, name := chstore.TopologyNodeIdentity(id)
	return name
}

func searchPath(ctx context.Context, hop func(context.Context, []string) ([]chstore.DepHopEdge, error), service, target string) (PathSearch, error) {
	res := PathSearch{Service: service, Target: target, Depth: pathMaxDepth}
	seen := map[string]bool{service: true}
	routes := map[string]FoundPath{service: {Nodes: []string{service}}}
	frontier := []string{service}
	for d := 0; d < pathMaxDepth && len(frontier) > 0; d++ {
		if len(frontier) > chstore.DepHopFrontierMax {
			frontier, res.Truncated = frontier[:chstore.DepHopFrontierMax], true
		}
		edges, err := hop(ctx, frontier)
		if err != nil {
			return res, err
		}
		sort.SliceStable(edges, func(i, j int) bool { return edges[i].Cur.Calls > edges[j].Cur.Calls })
		var next []string
		fan := map[string]int{}
		for _, e := range edges {
			if fan[e.Parent]++; fan[e.Parent] >= chstore.DepHopPerNode {
				res.Truncated = true
			}
			base, ok := routes[e.Parent]
			if !ok || seen[e.Child] || e.Cur.Calls == 0 {
				continue
			}
			p := FoundPath{Nodes: append(append([]string(nil), base.Nodes...), e.Child), Calls: append(append([]uint64(nil), base.Calls...), e.Cur.Calls)}
			if pathTargetHit(e.Child, target) {
				if len(res.Paths) < pathMaxFound {
					res.Paths = append(res.Paths, p)
				}
				continue
			}
			seen[e.Child], routes[e.Child] = true, p
			if kind, _ := chstore.TopologyNodeIdentity(e.Child); kind == "" {
				next = append(next, e.Child)
			}
		}
		if len(res.Paths) > 0 {
			return res, nil // en kısa yollar
		}
		frontier = next
	}
	res.Truncated = res.Truncated || len(frontier) > 0 // derinlik tavanı: bakılmayan düğüm kaldı
	return res, nil
}
