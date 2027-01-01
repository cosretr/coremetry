package problemexport

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
)

func TestScrub(t *testing.T) {
	for in, want := range map[string]string{
		"giriş kisi.adi+x@ornek.com.tr başarısız":           "giriş [mail] başarısız",
		"password=abc123; db=x":                             "password=[gizli]; db=x",
		`{"clientSecret": "a b c", "n": 1}`:                 `{"clientSecret": [gizli], "n": 1}`,
		"Authorization: Bearer abcdef0123456789":            "Authorization: Bearer [gizli]",
		"redis://:sifre@onbellek:6379/0":                    "redis://[gizli]@onbellek:6379/0",
		"amqp://kul:sifre@kuyruk:5672":                      "amqp://[gizli]@kuyruk:5672",
		"jeton eyJhbGciOiJI.eyJzdWIiOiIx.c2lnbmF0dXJl son":  "jeton [gizli] son",
		"GET /odeme?access_token=abc&x=1":                   "GET /odeme?access_token=[gizli]&x=1",
		"-----BEGIN RSA PRIVATE KEY-----\nMIIE\nAAAA yarım": "[gizli]",
		"kart-prod isteklerinin %15'i hata veriyor":         "kart-prod isteklerinin %15'i hata veriyor",
		"topic orders@v2 gecikiyor":                         "topic orders@v2 gecikiyor",
	} {
		if got := Scrub(in); got != want {
			t.Errorf("%q → %q, beklenen %q", in, got, want)
		}
		if got := Scrub(Scrub(in)); got != want {
			t.Errorf("iki kez: %q", got)
		}
	}
}

func TestPlan(t *testing.T) {
	now := time.Date(2026, 1, 9, 0, 0, 0, 0, time.UTC)
	row := func(id, root, prio string, ago, lasted time.Duration, affected ...string) Problem {
		start := now.Add(-ago)
		p := Problem{SendPriority: prio, Problem: chstore.Problem{ID: id, StartedAt: start.UnixNano(), Facts: &chstore.EngineFacts{Entity: root, Affected: affected}}}
		if lasted > 0 {
			p.ResolvedAt = new(start.Add(lasted).UnixNano())
		}
		return p
	}
	lost := Problem{Problem: chstore.Problem{ID: "kacan", Service: "stok", StartedAt: now.Add(-50 * time.Hour).UnixNano(), ResolvedAt: new(now.Add(-49 * time.Hour).UnixNano())}}
	rep := &chstore.ProblemEngineShadow{Transition: &chstore.ProblemEngineTransition{Missed: []chstore.ProblemEngineMissed{{ID: "kacan"}}}}
	rels := []Relation{{Type: entity.RelCalls, Parent: "svc:vitrin", Child: "ext:odeme.ornek.test"}}
	got := plan([]Problem{
		row("eski-p2", "svc:a", "P2", 100*time.Hour, 10*time.Minute),
		row("yeni-p2", "svc:b", "P2", 10*time.Hour, 20*time.Minute, "c"),
		row("yaninda", "svc:d", "P2", 9*time.Hour+55*time.Minute, 0),
		row("p1", "ext:odeme.ornek.test", "P1", 90*time.Hour, 5*time.Hour),
		row("sunucu", "host:h1", "P1", 80*time.Hour, time.Hour), // servisi yok: ölçülecek dakika yok
	}, []Problem{lost, {Problem: chstore.Problem{ID: "ortak", Service: "x", StartedAt: now.Add(-time.Hour).UnixNano()}}}, rep, rels, now)
	var ids []string
	for _, w := range got {
		ids = append(ids, strings.Join(w.Problems, "+")+":"+strings.Join(w.Services, ","))
	}
	want := "kacan:stok | p1:vitrin | yeni-p2+yaninda:b,c,d | eski-p2:a"
	if s := strings.Join(ids, " | "); s != want {
		t.Errorf("%s\nbeklenen %s", s, want)
	}
	if got[1].Minutes != 120 || got[1].From != now.Add(-90*time.Hour-leadIn).Unix() {
		t.Errorf("süren arızada pencere sınırlı olmalı: %+v", got[1])
	}
}

func TestReadRejects(t *testing.T) {
	for _, s := range []string{"", "x", `{"schema":"baska/1"}`} {
		if _, err := Read(strings.NewReader(s)); err == nil {
			t.Errorf("%q kabul edildi", s)
		}
	}
}
