package api

import (
	"context"
	"slices"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

func TestFoldHostServices(t *testing.T) {
	state := func(name, display, mode string, v float64) chstore.SpanMetricSeries {
		return minuteSer([]float64{v}, name, display, mode)
	}
	got := foldHostServices([]chstore.SpanMetricSeries{
		state("Spooler", "Print Spooler", "auto_start", 4),
		state("Orders", "Orders Service", "auto_start", 1),
		state("Batch", "", "demand_start", 1),
		state("Pay", "Pay Service", "auto_start", 4), // ayağa kalktı, duruş serisi hâlâ pencerede
		state("Queue", "Queue", "auto_start", 2),
		state("Renamed", "Eski ad", "auto_start", 1), state("Renamed", "Yeni ad", "auto_start", 4),
	}, []chstore.SpanMetricSeries{
		minuteSer([]float64{720}, "Orders", "1067", "true"),
		minuteSer([]float64{720}, "Pay", "1067", "true"),
	})
	want := []HostService{
		{Name: "Orders", Display: "Orders Service", State: "failed", Auto: true, ExitCode: "1067", SinceSec: 720, Alarming: true},
		{Name: "Batch", Display: "Batch", State: "stopped"},
		{Name: "Queue", Display: "Queue", State: "changing", Auto: true},
		{Name: "Pay", Display: "Pay Service", State: "running", Auto: true},
		{Name: "Spooler", Display: "Print Spooler", State: "running", Auto: true},
		{Name: "Renamed", Display: "Yeni ad", State: "running", Auto: true},
	}
	if !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
}

func TestFoldFailedServices(t *testing.T) {
	down := func(host, name, display string) chstore.SpanMetricSeries {
		return minuteSer([]float64{900}, host, name, display, "true")
	}
	got := foldFailedServices([]HostAttention{{Host: "a", Items: []HostAttentionItem{{Kind: "disk_full", Name: "C:"}}}, {Host: "b"}},
		[]chstore.SpanMetricSeries{down("a", "Orders", "Orders Service"), down("a", "Orders", "Orders Service"), down("b", "Pay", ""), down("yok", "Pay", "")},
		[]chstore.SpanMetricSeries{minuteSer([]float64{1}, "a", "Orders"), minuteSer([]float64{4}, "b", "Pay")})
	if len(got[0].Items) != 2 || got[0].Items[1] != (HostAttentionItem{Kind: "service_failed", Name: "Orders Service"}) || len(got[1].Items) != 0 {
		t.Errorf("%+v", got)
	}
}

// Servis metriği hiç yoksa (Linux, eski ajan) boş liste döner, hata değil.
func TestBuildHostServicesWithoutMetric(t *testing.T) {
	resetHostSysPlans()
	defer resetHostSysPlans()
	src := stackSource()
	got, err := buildHostServices(context.Background(), src, "app-01", stackT0)
	if err != nil || got == nil || len(got) != 0 {
		t.Errorf("%v, %v", got, err)
	}
	if src.exists[vmetrics.HostServiceStatusMetric] {
		t.Error("test kaynağı değişmiş")
	}
}
