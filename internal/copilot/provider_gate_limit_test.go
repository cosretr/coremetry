package copilot

// Operatör kararı 2026-12-19: kapının etkileşimli sınırı profil başına
// (maxConcurrent); host'u paylaşan profillerin en büyüğü geçerli, ayarsız
// host varsayılanda (2). Yükselen sınır bekleyenleri uyandırır, FIFO aynen.

import (
	"context"
	"testing"
)

func TestHostGateCanStartRaisedLimit(t *testing.T) {
	g := &hostGate{inter: 2}
	if g.canStart(gateInteractive, 0) {
		t.Fatal("varsayılan sınır 2: üçüncü başlamamalı")
	}
	g.interMax = 4
	if !g.canStart(gateInteractive, 0) || !g.canStart(gateInteractive, 1) {
		t.Fatal("sınır 4: sıranın ilk iki bekleyeni başlamalı")
	}
	if g.canStart(gateInteractive, 2) {
		t.Fatal("sınır 4: üçüncü sıradaki önündekileri atlamamalı")
	}
	g.inter, g.interMax = 0, 1
	if !g.canStart(gateInteractive, 0) || g.canStart(gateInteractive, 1) {
		t.Fatal("sınır 1: yalnız sıranın başı")
	}
}

func TestProviderGateRaiseWakesWaitersFIFO(t *testing.T) {
	p := newProviderGate()
	ctx := context.Background()
	i1, _, _ := p.acquire(ctx, "gpu:8000", gateInteractive)
	i2, _, _ := p.acquire(ctx, "gpu:8000", gateInteractive)
	a, _ := started(p, gateInteractive, ctx)
	waitQueued(t, p, 1)
	b, _ := started(p, gateInteractive, ctx)
	waitQueued(t, p, 2)
	c, _ := started(p, gateInteractive, ctx)
	waitQueued(t, p, 3)

	p.setInteractiveLimits(map[string]int{"gpu:8000": 3})
	ra := mustStart(t, a, "yükselen sınırda sıranın başı")
	mustNotStart(t, b, "ikinci bekleyen (sınır 3 dolu)")
	ra()
	rb := mustStart(t, b, "sıradaki bekleyen")
	mustNotStart(t, c, "üçüncü bekleyen")

	// Sınır listeden düşünce host varsayılana (2) döner; uçuştaki kesilmez.
	p.setInteractiveLimits(nil)
	i1()
	mustNotStart(t, c, "varsayılan sınırda (uçuşta 2)")
	i2()
	mustStart(t, c, "slot boşalınca")()
	rb()

	// Yeni açılan host da kayıtlı sınırı alır.
	p.setInteractiveLimits(map[string]int{"other:1": 5})
	p.mu.Lock()
	if g := p.host("other:1"); g.interactiveMax() != 5 {
		t.Errorf("yeni host sınırı %d", g.interactiveMax())
	}
	if g := p.hosts["gpu:8000"]; g.interactiveMax() != gateInteractiveMax {
		t.Errorf("ayarsız host varsayılan olmalı: %d", g.interactiveMax())
	}
	p.mu.Unlock()
}

func TestHostInteractiveLimits(t *testing.T) {
	got := hostInteractiveLimits([]ModelProfile{
		{ID: "a", Provider: ProviderOpenAI, BaseURL: "http://gw.local:8000/v1", MaxConcurrent: 4},
		{ID: "b", Provider: ProviderOpenAI, BaseURL: "http://gw.local:8000/v1/", MaxConcurrent: 8},
		{ID: "c", Provider: ProviderOpenAI, BaseURL: "http://gw.local:8000/v1"},                   // ayarsız özel uç: SelfHostedMaxConcurrent
		{ID: "d", Provider: ProviderOpenAI, BaseURL: "http://other:9000/v1"},                      // ayarsız özel uç: 8
		{ID: "e", Provider: ProviderAnthropic, MaxConcurrent: 3},                                  // bulut varsayılanı
		{ID: "f", Provider: ProviderOpenAI, MaxConcurrent: 6},                                     // bulut varsayılanı
		{ID: "g", Provider: ProviderOpenAI, BaseURL: "http://gw.local:8001/v1", MaxConcurrent: 1}, // port ayrı host
		{ID: "h", Provider: ProviderOpenAI, BaseURL: "http://gw.local:8000/v1", MaxConcurrent: 2}, // küçüğü kazanmaz
		{ID: "i", Provider: ProviderGitHub, MaxConcurrent: 2},                                     // github bulutu
		{ID: "j", Provider: ProviderOpenAI, BaseURL: "://bad", MaxConcurrent: 9},                  // ayrışmayan uç atlanır
	})
	want := map[string]int{"gw.local:8000": 8, "other:9000": SelfHostedMaxConcurrent, "api.anthropic.com": 3, "api.openai.com": 6, "gw.local:8001": 1, "api.githubcopilot.com": 2}
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for h, n := range want {
		if got[h] != n {
			t.Errorf("%s: %d want %d (all %v)", h, got[h], n, got)
		}
	}
}

// Profil kümesi her uygulandığında (kayıt / config reload) kapı yeniden
// hesaplanır; aynı host'taki iki profilin büyüğü, biri silinince diğeri.
func TestSetProfilesRecomputesGateLimits(t *testing.T) {
	prev := gate
	gate = newProviderGate()
	t.Cleanup(func() { gate = prev })
	limit := func(h string) int {
		gate.mu.Lock()
		defer gate.mu.Unlock()
		return gate.host(h).interactiveMax()
	}
	s := &Service{}
	gw := "http://gw.local:8000/v1"
	s.SetProfiles([]ModelProfile{{ID: "a", Provider: ProviderOpenAI, BaseURL: gw}}, "a", nil)
	if n := limit("gw.local:8000"); n != SelfHostedMaxConcurrent {
		t.Fatalf("ayarsız özel uç (operatör 2026-12-19): %d", n)
	}
	s.SetProfiles([]ModelProfile{
		{ID: "a", Provider: ProviderOpenAI, BaseURL: gw, MaxConcurrent: 4},
		{ID: "b", Provider: ProviderOpenAI, BaseURL: gw, MaxConcurrent: 6},
	}, "a", nil)
	if n := limit("gw.local:8000"); n != 6 {
		t.Fatalf("iki profil, en büyüğü: %d", n)
	}
	s.SetProfiles([]ModelProfile{{ID: "a", Provider: ProviderOpenAI, BaseURL: gw, MaxConcurrent: 4}}, "a", nil)
	if n := limit("gw.local:8000"); n != 4 {
		t.Fatalf("b silindi: %d", n)
	}
	s.SetProfiles([]ModelProfile{{ID: "a", Provider: ProviderOpenAI, BaseURL: gw}}, "a", nil)
	if n := limit("gw.local:8000"); n != SelfHostedMaxConcurrent {
		t.Fatalf("temizlenince özel uç varsayılanı: %d", n)
	}
	s.SetProfiles([]ModelProfile{{ID: "a", Provider: ProviderAnthropic}}, "a", nil)
	if n := limit("api.anthropic.com"); n != gateInteractiveMax {
		t.Fatalf("bulut varsayılanı 2 kalır: %d", n)
	}
}

func TestValidateProfileMaxConcurrent(t *testing.T) {
	for n, ok := range map[int]bool{0: true, 1: true, 16: true, MaxConcurrentLimit: true, -1: false, MaxConcurrentLimit + 1: false} {
		err := ValidateProfile(ModelProfile{ID: "p", Provider: ProviderOpenAI, BaseURL: "http://gw:8000/v1", MaxConcurrent: n})
		if (err == nil) != ok {
			t.Errorf("maxConcurrent=%d err=%v", n, err)
		}
	}
	a := ModelProfile{ID: "p", Provider: ProviderOpenAI, MaxConcurrent: 2}
	b := a
	b.MaxConcurrent = 3
	if sameProfile(a, b) {
		t.Error("maxConcurrent değişimi profil değişimi sayılmalı")
	}
}

// Kayıt → blob → başka pod'un LoadPersisted'ı (config reload yolu): alan
// kalıcı ve kapı her iki serviste de yeniden hesaplanır.
func TestMaxConcurrentPersistRoundTrip(t *testing.T) {
	prev := gate
	gate = newProviderGate()
	t.Cleanup(func() { gate = prev })
	ctx := context.Background()
	store := newMemStore()
	a := New(ProviderOpenAI, "", "")
	p := ModelProfile{ID: "gw", Provider: ProviderOpenAI, BaseURL: "http://gw.local:8000/v1", Model: "m", MaxConcurrent: 5}
	if err := a.UpsertProfile(ctx, store, p); err != nil {
		t.Fatal(err)
	}
	gate.setInteractiveLimits(nil) // öteki pod: kapı henüz varsayılanda
	b := New(ProviderOpenAI, "", "")
	if err := b.LoadPersisted(ctx, store); err != nil {
		t.Fatal(err)
	}
	var got int
	for _, q := range b.Profiles() {
		if q.ID == "gw" {
			got = q.MaxConcurrent
		}
	}
	if got != 5 {
		t.Fatalf("blob'dan maxConcurrent: %d", got)
	}
	gate.mu.Lock()
	n := gate.host("gw.local:8000").interactiveMax()
	gate.mu.Unlock()
	if n != 5 {
		t.Fatalf("LoadPersisted kapıyı güncellemeli: %d", n)
	}
}
