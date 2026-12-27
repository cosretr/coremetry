package api

// Servis metot ekranı: birim doğru, farklı birimler toplanmaz, zaman çubukları
// ve budanmış birleşik ağaç aynı profillerden çıkar.

import (
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/profileconv"
)

func TestServiceHotspotsUnitsAndTimeline(t *testing.T) {
	cpu := spanFixtureRows(t)[0].PprofData // samples/count + cpu/nanoseconds
	from := time.Unix(1000, 0)
	to := from.Add(48 * time.Second)
	run := func(amount bool, extra ...[]byte) *serviceHotspotsResult {
		res, err := serviceHotspots(func(fn func(chstore.ProfilePayload) error) error {
			for i, b := range append([][]byte{cpu, cpu}, extra...) {
				if err := fn(chstore.ProfilePayload{Bytes: b, StartTime: from.Add(time.Duration(i) * 24 * time.Second)}); err != nil {
					return err
				}
			}
			return nil
		}, from, to, amount, 5)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	ns, n := run(true), run(false)
	if ns.Unit != "nanoseconds" || n.Unit != "count" || n.TotalSamples == 0 || ns.TotalSamples != n.TotalSamples*10_000_000 {
		t.Fatalf("birim %s/%s toplam %d/%d", ns.Unit, n.Unit, ns.TotalSamples, n.TotalSamples)
	}
	if ns.ProfilesUsed != 2 || len(ns.Hotspots) != 5 || ns.Flame == nil || ns.Flame.Value != ns.TotalSamples {
		t.Fatalf("%d profil, %d metot", ns.ProfilesUsed, len(ns.Hotspots))
	}
	if len(ns.Timeline) != hotspotSlots || ns.Timeline[0].Profiles != 1 || ns.Timeline[24].Profiles != 1 || ns.Timeline[1].Profiles != 0 {
		t.Fatalf("zaman çubukları %+v", ns.Timeline)
	}
	if got := ns.Timeline[0].Total() + ns.Timeline[24].Total(); got != ns.TotalSamples {
		t.Errorf("çubukların toplamı %d, %d olmalı", got, ns.TotalSamples)
	}
	// Yalnız sayı taşıyan eski profil ns ile toplanmaz.
	if mixed := run(true, goPprof(t)); mixed.TotalSamples != ns.TotalSamples || mixed.ProfilesFailed != 1 {
		t.Errorf("farklı birim toplandı: %d, atlanan %d", mixed.TotalSamples, mixed.ProfilesFailed)
	}
}

func TestPruneFlame(t *testing.T) {
	root := &chstore.FlameNode{Name: "root", Value: 1000, Children: []*chstore.FlameNode{
		{Name: "big", Value: 995, Children: []*chstore.FlameNode{{Name: "leaf", Value: 995, Self: 995}}}, {Name: "tiny", Value: 5, Self: 5}}}
	profileconv.PruneFlame(root, 10)
	if len(root.Children) != 1 || root.Value != 1000 || len(root.Children[0].Children) != 1 {
		t.Errorf("budama: %+v", root)
	}
}

func TestClassifyJavaSlashFrames(t *testing.T) {
	if k := profileconv.ClassifyFrame("sun/nio/ch/EPoll.wait"); k != profileconv.FrameIO {
		t.Errorf("sun/nio/ch → %s", k)
	}
}
