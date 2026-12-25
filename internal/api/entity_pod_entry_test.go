package api

import (
	"fmt"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// v0.10.2720 (H9) — pod tablosu yalnız gelen isteği sayar; bilinmeyen sayı 0 olmaz.

func entryRow(cluster, pod string, spans, errs int64) servicePodRow {
	return servicePodRow{EntitySeenAgg: chstore.EntitySeenAgg{Cluster: cluster, Namespace: "shop", Pod: pod, Spans: spans, Errors: errs}, ClusterID: "cid"}
}

func TestApplyPodLatencyEntryOnly(t *testing.T) {
	// 1 istek + 20 DB çağrısı olan pod: 21 span, 1 gelen istek.
	rows := []servicePodRow{entryRow("c1", "api-1", 21, 4), entryRow("c1", "api-2", 7, 0)}
	applyPodLatency(rows, []chstore.PodLatencyRow{{Cluster: "c1", Namespace: "shop", Pod: "api-1", EntrySpans: 1, Errors: 1, AvgMs: 40, P95Ms: 40}})
	if r := rows[0]; !r.EntryKnown || r.EntrySpans != 1 || r.EntryErrors != 1 || r.EntryAvgMs != 40 || r.Spans != 21 || r.Errors != 4 {
		t.Fatalf("gelen istek 1, bütün span 21 kalmalı: %+v", r)
	}
	if r := rows[1]; !r.EntryKnown || r.EntrySpans != 0 {
		t.Fatalf("eksiksiz okumada listede olmayan pod gerçek 0'dır: %+v", r)
	}
}

func TestApplyPodLatencyBeyondLimitUnknown(t *testing.T) {
	lat := make([]chstore.PodLatencyRow, chstore.PodLatencyLimit)
	for i := range lat {
		lat[i] = chstore.PodLatencyRow{Cluster: "c1", Namespace: "shop", Pod: fmt.Sprintf("api-%d", i), EntrySpans: 5}
	}
	rows := []servicePodRow{entryRow("c1", "api-0", 9, 0), entryRow("c1", "api-disarida", 9, 0)}
	applyPodLatency(rows, lat)
	if !rows[0].EntryKnown || rows[1].EntryKnown {
		t.Fatalf("ilk %d dışındaki pod bilinmiyor olmalı: %+v", chstore.PodLatencyLimit, rows[1])
	}
}

func TestMergeServicePodRowsEntryStats(t *testing.T) {
	a, b := entryRow("c1", "api-1", 30, 0), entryRow("c1-eski", "api-1", 10, 0)
	rows := []servicePodRow{a, b}
	applyPodLatency(rows, []chstore.PodLatencyRow{
		{Cluster: "c1", Namespace: "shop", Pod: "api-1", EntrySpans: 1, Errors: 1, AvgMs: 100, P95Ms: 100},
		{Cluster: "c1-eski", Namespace: "shop", Pod: "api-1", EntrySpans: 3, Errors: 0, AvgMs: 20, P95Ms: 25},
	})
	out := mergeServicePodRows(rows)
	if len(out) != 1 {
		t.Fatalf("aynı pod tek satır: %d", len(out))
	}
	if m := out[0]; !m.EntryKnown || m.EntrySpans != 4 || m.EntryErrors != 1 || m.EntryAvgMs != 40 || m.P95Ms != 25 {
		t.Fatalf("istekler toplanmalı, ortalama ağırlıklı, yüzdelik çok istekli parçadan: %+v", m)
	}
	rows = []servicePodRow{a, b}
	rows[0].EntryKnown, rows[0].EntrySpans = true, 1
	if m := mergeServicePodRows(rows)[0]; m.EntryKnown {
		t.Fatalf("parçalardan biri bilinmiyorsa toplam bilinmiyor: %+v", m)
	}
}
