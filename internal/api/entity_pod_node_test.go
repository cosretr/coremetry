package api

import (
	"testing"

	"github.com/cilcenk/coremetry/internal/thanos"
)

// Servis pod listesi cluster'dan okunan node adını atıyordu; endpoint sayfası
// "yazmıyor" derken pod sayfası aynı adı gösteriyordu.
func TestApplyThanosStatusFillsNode(t *testing.T) {
	var r servicePodRow
	applyThanosStatus(&r, thanos.PodRow{Node: "worker-2", Phase: "Running", Restarts: 3})
	if r.Node != "worker-2" || !r.StatusKnown || r.Phase != "Running" || r.Restarts != 3 {
		t.Errorf("satır = %+v", r)
	}
	r = servicePodRow{}
	r.Node = "span-node"
	applyThanosStatus(&r, thanos.PodRow{Node: "worker-2"})
	if r.Node != "span-node" {
		t.Errorf("span'in node'u ezildi: %q", r.Node)
	}
}
