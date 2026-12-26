package api

// annotation_feed_test.go — v0.10.2081: zaman şeridi ML olayını da çizer;
// ML olayının hedefi ML olay sayfası (eski /anomalies?event= ML kimliğini
// çözemez), eski olay eski hedefi korur.

import (
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestAnomalyAnnotation(t *testing.T) {
	old := anomalyAnnotation(chstore.AnomalyEvent{ID: "a1", Kind: "trace_op", Pattern: "GET /x", Service: "orders-api", StartedAt: 5})
	if old.TargetType != "anomaly" || old.TargetID != "a1" || old.Link != "" {
		t.Fatalf("eski olay hedefi değişti: %+v", old)
	}
	ml := anomalyAnnotation(chstore.AnomalyEvent{ID: "m/1", Kind: "ml:new_template", Pattern: "Batch job <*> failed", Service: "orders-api", StartedAt: 5})
	if ml.TargetType != "event" || ml.Link != "/anomalies/ml/m%2F1" || ml.Kind != "anomaly" || ml.TS != 5 {
		t.Fatalf("ML olay hedefi: %+v", ml)
	}
}

// v0.10.2721 (H14) — sürüm ayrı alanda gider; yeniden başlatma sürüm getirmez.
func TestRolloutAnnotationVersion(t *testing.T) {
	dep := rolloutAnnotation(chstore.Rollout{TimeUnixNs: 7, Kind: "deploy", PodsRemoved: 2, VersionAfter: "1.4.2"}, "orders-api")
	if dep.Version != "1.4.2" || dep.Title != "rollout ↻ 2 pod · 1.4.2" || dep.Kind != "rollout" || dep.TS != 7 || dep.TargetType != "rollout" {
		t.Fatalf("sürümlü rollout: %+v", dep)
	}
	if re := rolloutAnnotation(chstore.Rollout{Kind: "restart", PodsRemoved: 1, VersionAfter: "1.4.2"}, "orders-api"); re.Version != "" || re.Title != "rollout ↻ 1 pod · 1.4.2" {
		t.Fatalf("yeniden başlatma sürüm taşımamalı: %+v", re)
	}
	if k := rolloutAnnotation(chstore.Rollout{Source: "ksm", Kind: "deploy", Workload: "orders", Status: "done", VersionAfter: "2.0"}, "orders-api"); k.Title != "rollout ↻ orders · done · 2.0" || k.Version != "2.0" {
		t.Fatalf("ksm satırı: %+v", k)
	}
}
