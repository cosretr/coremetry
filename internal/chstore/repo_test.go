package chstore

import (
	"strings"
	"testing"
	"time"
)

// v0.9.64 (review MAJÖR) — prior pencere sınırı: floor5(winStart)
// bucket'ı HER İKİ pencereye tam giriyordu (başlangıç aşağı yuvarlanır
// + son dahil). priorEnd = floor5(ws)-1s önceki bucket'ta bitmeli;
// round2 payload disiplinini de pinler.
func TestComparedPriorBoundaryAndRound2(t *testing.T) {
	ws := time.Date(2026, 7, 18, 10, 4, 30, 0, time.UTC)
	priorEnd := ws.Truncate(5 * time.Minute).Add(-time.Second)
	want := time.Date(2026, 7, 18, 9, 59, 59, 0, time.UTC)
	if !priorEnd.Equal(want) {
		t.Fatalf("priorEnd=%v, want %v", priorEnd, want)
	}
	// floor5(priorEnd) = 09:55 → floor5(ws)=10:00 bucket'ı prior'a giremez.
	if pe := priorEnd.Truncate(5 * time.Minute); !pe.Before(ws.Truncate(5 * time.Minute)) {
		t.Fatalf("prior son bucket'ı current'ın ilk bucket'ıyla çakışıyor: %v", pe)
	}
	for in, want := range map[float64]float64{12.3456: 12.35, 0.004: 0, 199.999: 200} {
		if got := round2(in); got != want {
			t.Errorf("round2(%v)=%v, want %v", in, got, want)
		}
	}
}

// v0.9.66 (operator-reported) — image tag önde. v0.10.2564 — sürüm
// zinciri YALNIZ imaj tag'i (service.version sürüm değil); tespit anahtarı
// imaj tag'i → service.version.
func TestEffectiveVersionExprImageTagFirst(t *testing.T) {
	iTag := strings.Index(effectiveVersionExpr, "'container.image.tag'")
	iK8s := strings.Index(effectiveVersionExpr, "'k8s.container.image.tag'")
	if iTag < 0 || iK8s < 0 || iTag > iK8s {
		t.Fatalf("sürüm zinciri container.image.tag → k8s.container.image.tag olmalı: tag=%d k8s=%d", iTag, iK8s)
	}
	if strings.Contains(effectiveVersionExpr, "'service.version'") {
		t.Fatal("service.version sürüm zincirinde olmamalı")
	}
	kTag := strings.Index(deployKeyExpr, "'k8s.container.image.tag'")
	kSvc := strings.Index(deployKeyExpr, "'service.version'")
	if kTag < 0 || kSvc < 0 || kTag > kSvc {
		t.Fatalf("tespit anahtarı imaj tag'i → service.version olmalı")
	}
}

// v0.9.68 (operatör direktifi) — cache-refresh broadcast'ı topoloji
// kenarı üretmez: config-server'ın tüm deployment'lara yayını her
// servisi ilişkili gösteriyordu (yanlış all-to-all). Yardımcı iki
// yazımı da (nokta/altçizgi) case-insensitive dışlamalı.
func TestTopoNoiseExcludeSQL(t *testing.T) {
	q := topoNoiseExcludeSQL("c.name")
	for _, frag := range []string{
		"positionCaseInsensitive(c.name, 'cache.refresh') = 0",
		"positionCaseInsensitive(c.name, 'cache_refresh') = 0",
	} {
		if !strings.Contains(q, frag) {
			t.Errorf("dışlama parçası eksik: %s", frag)
		}
	}
}
