package ml

// v0.10.2588 — etiket keşfi hatası 1 saat önbellekte kalmaz ve dedektör
// notunda görünür (prod: HTTP keşfi düştü, gRPC çözüldü, yanıt süresi / uç
// nokta dedektörleri iz bırakmadan kördü).

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestFamilyDiscoveryFailureIsRetriedAndReported(t *testing.T) {
	pin := httpPin(t)
	disc := REDDiscoveryMetric(pin)
	vm := &probeVM{labErr: map[string]error{disc: errors.New("context deadline exceeded")}}
	d := NewTraceRED()
	now := time.Now()

	fl := d.familyLabels(context.Background(), vm, pin, now.Add(-time.Hour), now)
	if fl.ok || !fl.failed {
		t.Fatalf("hatalı keşif başarısız kaydedilmeli: %+v", fl)
	}
	notes := d.Unmeasured()
	for _, det := range []string{detSvcResponseTime, detEndpointImpact, detSvcErrorRate} {
		if !strings.Contains(notes[det], "ölçülemedi: etiket keşfi başarısız") || !strings.Contains(notes[det], "context deadline exceeded") {
			t.Errorf("%s notu: %q", det, notes[det])
		}
	}
	// Başarısız kayıt saatlik değil kısa aralıkla yeniden denenir.
	if (traceFamilyLabels{at: now.Add(-2 * famDiscoveryRetry), failed: true}).fresh(now) {
		t.Error("başarısız keşif famDiscoveryRetry sonra bayat sayılmalı")
	}
	if !(traceFamilyLabels{at: now.Add(-30 * time.Minute), ok: true}).fresh(now) {
		t.Error("başarılı keşif bir saat taze")
	}

	// Keşif düzelince not kalkar.
	vm.labErr = nil
	vm.labels = map[string][]string{disc: {"service_name", "http_route", "http_response_status_code"}}
	d.mu.Lock()
	d.labels[pin.ID] = traceFamilyLabels{at: now.Add(-time.Hour), failed: true}
	d.mu.Unlock()
	if fl := d.familyLabels(context.Background(), vm, pin, now.Add(-time.Hour), now); !fl.ok {
		t.Fatalf("düzelen keşif: %+v", fl)
	}
	if n := d.Unmeasured()[detSvcResponseTime]; strings.Contains(n, "etiket keşfi") {
		t.Errorf("düzelince not kalkmalı: %q", n)
	}

	// Son iyi keşif varken hata: iyi etiketler kullanılır, not "kısmen".
	vm.labErr = map[string]error{disc: errors.New("timeout")}
	d.mu.Lock()
	good := d.labels[pin.ID]
	good.at = now.Add(-2 * time.Hour)
	d.labels[pin.ID] = good
	d.mu.Unlock()
	if fl := d.familyLabels(context.Background(), vm, pin, now.Add(-time.Hour), now); !fl.ok || fl.route != "http_route" {
		t.Fatalf("bayat iyi keşif kullanılmalı: %+v", fl)
	}
	if n := d.Unmeasured()[detSvcResponseTime]; !strings.Contains(n, "kısmen ölçülüyor: etiket keşfi başarısız") {
		t.Errorf("bayat keşif notu: %q", n)
	}
}
