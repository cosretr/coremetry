package api

import (
	"testing"

	"github.com/cilcenk/coremetry/internal/mcptools"
)

// v0.10.2513 — Türkçe ünsüz yumuşaması: kök tablosu önek eşler; "grafik" kökü
// "grafiğini"yi tutmadığı için "p95 grafiğini göster" yalnız health seçiyor,
// grafik aracı (metrics skill'i) kataloğa girmiyordu (çevrimdışı ölçümde ıska).
func TestRankChatSkillsConsonantSoftening(t *testing.T) {
	cases := []struct {
		q    string
		want string
	}{
		{"p95 grafiğini göster", mcptools.SkillMetrics},
		{"cpu metriğini çiz", mcptools.SkillMetrics},
		{"belleği ne durumda", mcptools.SkillMetrics},
		{"kuyruğu büyüyen servis var mı", mcptools.SkillTopology},
		{"trafiği düşen servis hangisi", mcptools.SkillHealth},
		// Yumuşamayan biçimler eskisi gibi.
		{"p95 grafik", mcptools.SkillMetrics},
		{"kuyruk durumu", mcptools.SkillTopology},
	}
	for _, c := range cases {
		got := rankChatSkills(skillSelectIn{Question: c.q})
		if !containsStr(got, c.want) {
			t.Errorf("%q: seçilen %v, %q bekleniyordu", c.q, got, c.want)
		}
	}
}
