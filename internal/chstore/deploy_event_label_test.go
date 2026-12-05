package chstore

import (
	"testing"
	"time"
)

// v0.10.2564 — pipeline deploy olayının etiketi (v0.10.1582 kararı) korunur:
// imaj tag'i bilinen görüşmede tag gösterilir, tag yoksa etiket sürümdür;
// service.version hiçbir kolda sürüm olmaz.
func TestBuildDeploysEventLabel(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC).UnixNano()
	min := int64(time.Minute)
	from, to := t0-60*min, t0+60*min

	t.Run("olay tek başına: etiket sürümdür", func(t *testing.T) {
		got := buildDeploys(nil, []deployEvent{{Service: "svc-a", Label: "build-42", Ns: t0}}, nil, from, to)
		if len(got) != 1 || got[0].Version != "build-42" || got[0].Source != "event" {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("tag'li görüşme: tag kalır, zaman olaydan", func(t *testing.T) {
		rows := []deployRow{{Service: "svc-a", Key: "1.4.2", Tag: "1.4.2", Ns: t0 + 2*min, Spans: 10}}
		got := buildDeploys(rows, []deployEvent{{Service: "svc-a", Label: "build-42", Ns: t0}}, nil, from, to)
		if len(got) != 1 || got[0].Version != "1.4.2" || got[0].FirstSeenNs != t0 || got[0].Source != "event" {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("tag'siz görüşme (yalnız service.version): etiket sürümdür", func(t *testing.T) {
		rows := []deployRow{{Service: "svc-a", Key: "2.1.6.Final-vendor-00001", Tag: "", Ns: t0 + 2*min, Spans: 10}}
		got := buildDeploys(rows, []deployEvent{{Service: "svc-a", Label: "build-42", Ns: t0}}, nil, from, to)
		if len(got) != 1 || got[0].Version != "build-42" {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("etiketsiz olay: sürümsüz deploy", func(t *testing.T) {
		got := buildDeploys(nil, []deployEvent{{Service: "svc-a", Ns: t0}}, nil, from, to)
		if len(got) != 1 || got[0].Version != "" {
			t.Fatalf("got %+v", got)
		}
	})
}
