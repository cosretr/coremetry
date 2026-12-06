package rca

import (
	"reflect"
	"testing"
)

// v0.10.2599 — bileşik sıfat ("deploy-induced") servis adı sayılmaz; gerçek
// biçimli ad yine yakalanır.
func TestScanUnknownEntitiesSkipsCompoundAdjectives(t *testing.T) {
	got := ScanUnknownEntities(LowerKnownSet("orders-api"),
		"A deploy-induced regression on orders-api, cpu-bound and event-driven; also payment-gateway.")
	if want := []string{"payment-gateway"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
