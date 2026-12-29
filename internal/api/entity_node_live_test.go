package api

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
)

// 2026-12-29, operatör: listede görünen node'un sayfası "Record not found" diyordu;
// envanterde satırı yoktu, metrikte vardı.
func TestNodeLiveDetail(t *testing.T) {
	const vec = `{"status":"success","data":{"resultType":"vector","result":[`
	node := `{"metric":{"node":"worker-1.example","internal_ip":"10.0.0.7","kernel_version":"5.14","os_image":"Linux 9","system_uuid":"u-1"},"value":[1790496000,"1"]}`
	pod := `{"metric":{"node":"worker-1.example","namespace":"shop","pod":"cart-0","uid":"p-1"},"value":[1790496000,"1"]}`
	ref := entity.Ref{Type: entity.TypeNode, ClusterID: tpmCID, Name: "worker-1.example"}
	for _, c := range []struct {
		name, body, ip, uid string
		code                int
		want                error
	}{
		{"node serisi", vec + pod + "," + node + `]}}`, "10.0.0.7", "u-1", 200, nil},
		{"yalnız pod serisi", vec + pod + `]}}`, "", "", 200, nil},
		{"metrikte de yok", vec + `]}}`, "", "", 200, errNotFound},
		{"metrik okunamadı", `{"status":"error"}`, "", "", 500, errUpstream},
	} {
		t.Run(c.name, func(t *testing.T) {
			var asked string
			f := newTPMFake(t, func(_, q string) (int, string) { asked = q; return c.code, c.body })
			s, _ := newTPMServer(t, f)
			got, err := s.nodeLiveDetail(context.Background(), ref, time.Time{})
			if !strings.Contains(asked, `kube_node_info{node="worker-1.example"}`) {
				t.Errorf("sorgu tek node'a daraltılmadı: %s", asked)
			}
			if c.want != nil {
				if !errors.Is(err, c.want) {
					t.Fatalf("err=%v, beklenen %v", err, c.want)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			m := got.(map[string]any)
			rec := m["entity"].(chstore.EntityRecord)
			if rec.ID != "node:"+tpmCID+"/worker-1.example" || rec.UID != c.uid || rec.Labels["internal_ip"] != c.ip || m["liveOnly"] != true || m["atMatch"] != true {
				t.Errorf("kayıt yanlış: %+v %v", rec, m)
			}
		})
	}
	s, _ := newTPMServer(t, newTPMFake(t, func(_, _ string) (int, string) { return 200, vec + node + `]}}` }))
	if _, err := s.nodeLiveDetail(context.Background(), entity.Ref{Type: entity.TypeNode, ClusterID: "yok", Name: "n"}, time.Time{}); !errors.Is(err, errNotFound) {
		t.Errorf("tanımsız cluster: %v", err)
	}
	if got, err := s.nodeLiveDetail(context.Background(), ref, time.Now().Add(-time.Hour)); err != nil || got.(map[string]any)["atMatch"] != false {
		t.Errorf("geçmiş an için o ana ait kayıt iddia edildi: %v %v", got, err)
	}
}
