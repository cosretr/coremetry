// OpAMP dilim 1a — sağlık türetme (docs/agent/opamp-server-design.md §S5).
// Öncelik: Çevrimdışı (bağlantı yok ve last_seen > 3×heartbeat) > Konfig
// hatası (FAILED ya da "geri döndü") > Sağlıksız (healthy=false) >
// Uyguluyor (APPLYING, 5 dk'dan kısa) > Sağlıklı > Bilinmiyor (ReportsHealth yok).
package opamp

import (
	"testing"
	"time"
)

func TestDeriveHealth(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	yes, no := true, false
	base := HealthInput{
		Connected:     true,
		LastSeen:      now,
		Now:           now,
		ReportsHealth: true,
		Healthy:       &yes,
	}
	cases := []struct {
		name   string
		mutate func(in *HealthInput)
		want   HealthState
	}{
		{"bağlı ve sağlıklı", func(in *HealthInput) {}, HealthHealthy},
		{"ReportsHealth yok → bilinmiyor", func(in *HealthInput) { in.ReportsHealth = false; in.Healthy = nil }, HealthUnknown},
		{"ReportsHealth var ama henüz rapor yok → bilinmiyor", func(in *HealthInput) { in.Healthy = nil }, HealthUnknown},
		{"sağlıksız", func(in *HealthInput) { in.Healthy = &no }, HealthUnhealthy},
		{"bağlantı yok, 3×hb içinde (HTTP ajanı) → çevrimdışı değil", func(in *HealthInput) {
			in.Connected = false
			in.LastSeen = now.Add(-89 * time.Second)
		}, HealthHealthy},
		{"bağlantı yok, tam 3×hb → çevrimdışı değil (kesin büyüktür)", func(in *HealthInput) {
			in.Connected = false
			in.LastSeen = now.Add(-90 * time.Second)
		}, HealthHealthy},
		{"bağlantı yok, 3×hb aşıldı → çevrimdışı", func(in *HealthInput) {
			in.Connected = false
			in.LastSeen = now.Add(-91 * time.Second)
		}, HealthOffline},
		{"bağlı ama last_seen eski → çevrimdışı değil", func(in *HealthInput) {
			in.LastSeen = now.Add(-1 * time.Hour)
		}, HealthHealthy},
		{"özel heartbeat 60 sn: 150 sn çevrimdışı değil", func(in *HealthInput) {
			in.Connected = false
			in.Heartbeat = 60 * time.Second
			in.LastSeen = now.Add(-150 * time.Second)
		}, HealthHealthy},
		{"özel heartbeat 60 sn: 181 sn çevrimdışı", func(in *HealthInput) {
			in.Connected = false
			in.Heartbeat = 60 * time.Second
			in.LastSeen = now.Add(-181 * time.Second)
		}, HealthOffline},
		{"çevrimdışı konfig hatasından önce gelir", func(in *HealthInput) {
			in.Connected = false
			in.LastSeen = now.Add(-10 * time.Minute)
			in.ConfigStatus = ConfigFailed
		}, HealthOffline},
		{"FAILED → konfig hatası", func(in *HealthInput) { in.ConfigStatus = ConfigFailed }, HealthConfigError},
		{"FAILED sağlıksızdan önce gelir", func(in *HealthInput) {
			in.ConfigStatus = ConfigFailed
			in.Healthy = &no
		}, HealthConfigError},
		{"APPLIED ve hash eşit → sağlıklı", func(in *HealthInput) {
			in.ConfigStatus = ConfigApplied
			in.DesiredHash, in.AppliedHash = "aa", "aa"
		}, HealthHealthy},
		{"APPLIED ama hash desired değil → geri döndü → konfig hatası", func(in *HealthInput) {
			in.ConfigStatus = ConfigApplied
			in.DesiredHash, in.AppliedHash = "aa", "bb"
		}, HealthConfigError},
		{"APPLIED, desired yok (gözlenen ajan) → sağlıklı", func(in *HealthInput) {
			in.ConfigStatus = ConfigApplied
			in.AppliedHash = "bb"
		}, HealthHealthy},
		{"sağlıksız uyguluyordan önce gelir", func(in *HealthInput) {
			in.ConfigStatus = ConfigApplying
			in.ConfigStatusSince = now.Add(-1 * time.Minute)
			in.Healthy = &no
		}, HealthUnhealthy},
		{"APPLYING 1 dk → uyguluyor", func(in *HealthInput) {
			in.ConfigStatus = ConfigApplying
			in.ConfigStatusSince = now.Add(-1 * time.Minute)
		}, HealthApplying},
		{"APPLYING tam 5 dk → uyguluyor değil, sağlıklıya düşer", func(in *HealthInput) {
			in.ConfigStatus = ConfigApplying
			in.ConfigStatusSince = now.Add(-5 * time.Minute)
		}, HealthHealthy},
		{"APPLYING, ReportsHealth yok, 1 dk → uyguluyor", func(in *HealthInput) {
			in.ReportsHealth = false
			in.Healthy = nil
			in.ConfigStatus = ConfigApplying
			in.ConfigStatusSince = now.Add(-1 * time.Minute)
		}, HealthApplying},
		{"ReportsHealth yokken gelen healthy=false yok sayılır", func(in *HealthInput) {
			in.ReportsHealth = false
			in.Healthy = &no
		}, HealthUnknown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := base
			c.mutate(&in)
			if got := DeriveHealth(in); got != c.want {
				t.Fatalf("DeriveHealth = %q, istenen %q", got, c.want)
			}
		})
	}
}

func TestHealthColumn(t *testing.T) {
	yes, no := true, false
	cases := []struct {
		in   *bool
		want int8
	}{{nil, -1}, {&no, 0}, {&yes, 1}}
	for _, c := range cases {
		if got := HealthColumn(c.in); got != c.want {
			t.Fatalf("HealthColumn(%v) = %d, istenen %d", c.in, got, c.want)
		}
	}
}
