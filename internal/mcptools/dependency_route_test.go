package mcptools

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestSearchDependencyPath(t *testing.T) {
	graph := map[string][]string{"a-api": {"b-api", "db:redis@c1"}, "b-api": {"c-api", "a-api"}, "c-api": {"db:oracle@ORD", "ext:oracle.example.test"}}
	hop := func(_ context.Context, nodes []string) ([]chstore.DepHopEdge, error) {
		var out []chstore.DepHopEdge
		for _, n := range nodes {
			for i, c := range graph[n] {
				out = append(out, chstore.DepHopEdge{Parent: n, Child: c, Cur: chstore.DepPathCell{Calls: uint64(100 - i)}})
			}
		}
		return out, nil
	}
	p, err := searchPath(context.Background(), hop, "a-api", "oracle")
	if err != nil || len(p.Paths) != 2 || !reflect.DeepEqual(p.Paths[0].Nodes, []string{"a-api", "b-api", "c-api", "db:oracle@ORD"}) || len(p.Paths[0].Calls) != 3 {
		t.Fatalf("%+v %v", p, err)
	}
	if p, _ = searchPath(context.Background(), hop, "a-api", "c-api"); len(p.Paths) != 1 || len(p.Paths[0].Nodes) != 3 {
		t.Errorf("servis hedefi: %+v", p)
	}
	// Servis adı parçası hedef sayılmaz.
	if p, _ = searchPath(context.Background(), hop, "a-api", "api"); len(p.Paths) != 0 || p.Truncated {
		t.Errorf("bulunamadı: %+v", p)
	}
	// Derinlik tavanında genişletilmemiş düğüm kaldıysa arama kesilmiştir.
	chain := map[string][]string{"s1": {"s2"}, "s2": {"s3"}, "s3": {"s4"}, "s4": {"s5"}, "s5": {"s6"}}
	deep := func(_ context.Context, nodes []string) (out []chstore.DepHopEdge, _ error) {
		for _, n := range nodes {
			for _, c := range chain[n] {
				out = append(out, chstore.DepHopEdge{Parent: n, Child: c, Cur: chstore.DepPathCell{Calls: 1}})
			}
		}
		return out, nil
	}
	if p, _ = searchPath(context.Background(), deep, "s1", "s6"); len(p.Paths) != 0 || !p.Truncated {
		t.Errorf("derinlik tavanı: %+v", p)
	}
	bad := func(context.Context, []string) ([]chstore.DepHopEdge, error) { return nil, errors.New("x") }
	if _, err = searchPath(context.Background(), bad, "a-api", "oracle"); err == nil {
		t.Error("okuma hatası yutuldu")
	}
}

func TestServicePlacesBody(t *testing.T) {
	rows := []chstore.ServicePlace{{Cluster: "c1", Namespace: "pay", Services: 3, Names: []string{"a-api"}}, {Cluster: "", Namespace: "", Services: 1}}
	b := servicePlacesBody(rows, false)
	places := b["places"].([]map[string]any)
	if len(places) != 2 || places[0]["services"] != uint64(3) || places[1]["cluster"] != unknownPlaceTR || places[1]["namespace"] != unknownPlaceTR {
		t.Errorf("%+v", b)
	}
	if servicePlacesBody(rows, true)["truncated"] != true {
		t.Error("kesik tablo söylenmeli")
	}
}
