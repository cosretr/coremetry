package api

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/mcptools"
)

var tsTeams = []string{"payments", "team-orion", "SY-XYZ"}

func TestTypedTeam(t *testing.T) {
	svcs := []string{"payments", "payments-api"}
	for _, c := range []struct {
		q     string
		asked bool
		team  string
		own   bool
	}{
		{"takımım team-orion", false, "team-orion", true},
		{"team-orion takımındayım", false, "team-orion", true},
		{"Team-Orion takımının servisleri nasıl?", false, "team-orion", false},
		{"team-orion servislerinde hata var mı", false, "team-orion", false},
		{"team-orion", true, "team-orion", true},
		{"sy xyz", true, "SY-XYZ", true},
		{"payments", true, "payments", true},
		{"payments", false, "", false},                     // aynı adda servis var
		{"payments servisi neden yavaş", false, "", false}, // servis
		{"takımımın payments servisi nasıl", false, "", false},
		{"payments-api takımı", false, "", false}, // başka adın parçası
		{"yokboyle takımının hataları", false, "", false},
		{"payments takımı ile team-orion takımını kıyasla", false, "", false},
	} {
		if team, own := typedTeam(c.q, tsTeams, svcs, c.asked); team != c.team || own != c.own {
			t.Errorf("%q (sordu=%v) → %q %v; beklenen %q %v", c.q, c.asked, team, own, c.team, c.own)
		}
	}
}

func TestResolveTeamTurn(t *testing.T) {
	turn := func(c ChatContext, q, pick string) (ChatContext, string, string) {
		return resolveTeamTurn(c, teamTurn{Question: q, Pick: pick, Teams: tsTeams})
	}
	// Kart seçimi saklanır; kart alanı gelmeyen turda da geçer.
	c, team, _ := turn(ChatContext{}, "hatalar neler", "payments")
	if team != "payments" || c.Team != "payments" || !c.TeamOwn {
		t.Fatalf("kart: %q %+v", team, c)
	}
	// Yazılan takım, aynı kalan kart seçimini ezer ve sonraki turda sürer.
	c, team, _ = turn(c, "takımım team-orion", "payments")
	if team != "team-orion" {
		t.Fatalf("yazılan: %q", team)
	}
	if c, team, _ = turn(c, "takımımın hataları", "payments"); team != "team-orion" {
		t.Fatalf("eski kart yazılanı ezdi: %q", team)
	}
	// Yeni kart seçimi yazılanı değiştirir; eski takım yapışmaz.
	if c, team, _ = turn(c, "peki exception'lar", "SY-XYZ"); team != "SY-XYZ" || c.Team != "SY-XYZ" {
		t.Fatalf("yeni kart: %q", team)
	}
	// Seçim kaldırıldı.
	if c, team, _ = turn(c, "hatalar", ""); team != "" || c.Team != "" {
		t.Fatalf("kaldırılan seçim kaldı: %q", team)
	}
	// Katalogda olmayan ad saklanmaz.
	if c, _, _ = turn(ChatContext{}, "hatalar", "uydurma"); c.Team != "" {
		t.Fatalf("sahte takım saklandı: %+v", c)
	}
	if c, team, _ = turn(ChatContext{Team: "silinmis", TeamOwn: true}, "hatalar", ""); c.Team != "" || team != "" {
		t.Fatalf("katalogdan düşen takım kaldı: %+v", c)
	}
	// Başka takımı soran kullanıcının "takımım"ı hesabıdır; hesapta yoksa o takım.
	c, team, _ = turn(ChatContext{}, "team-orion takımının servisleri", "")
	if team != "team-orion" || c.TeamOwn {
		t.Fatalf("anılan takım: %q %+v", team, c)
	}
	if _, team, fb := turn(c, "takımımın hataları neler", ""); team != "" || fb != "team-orion" {
		t.Fatalf("takımım: %q yedek %q", team, fb)
	}
	if _, team, _ = turn(c, "peki exception'lar?", ""); team != "team-orion" {
		t.Fatalf("devam sorusu: %q", team)
	}
}

// Araya giren başka takım sorusu kullanıcının kendi takımını unutturmaz.
func TestOwnTeamSurvivesOtherTeamsQuestion(t *testing.T) {
	now := time.Now()
	for _, pick := range []string{"", "SY-XYZ"} {
		c, team := ChatContext{TeamPick: pick}, ""
		for _, x := range []struct{ q, team string }{{"team-orion takımındayım", "team-orion"}, {"payments takımının hataları?", "payments"},
			{"peki exception'lar?", "payments"}, {"takımımın servisleri?", "team-orion"}, {"peki hatalar?", "team-orion"}} {
			var fb string
			if c, team, fb = resolveTeamTurn(c, teamTurn{Question: x.q, Pick: pick, Teams: tsTeams}); team != x.team || fb != "" {
				t.Errorf("kart %q, %q: takım %q yedek %q, beklenen %q", pick, x.q, team, fb, x.team)
			}
			w, ok := validateStateEcho(chatStateWireOf(unscopedState(c), now, time.UTC), nil, nil, now) // Redis'siz kurulum
			if c = mergeStateEcho(ChatContext{}, w); !ok {
				t.Fatal("yankı düştü")
			}
		}
	}
}

func TestTeamStateSurvivesEchoAndExpiry(t *testing.T) {
	now := time.Now()
	c := ChatContext{Team: "team-orion", TeamOwn: true, TeamPick: "payments", Service: "svc-01"}
	w, ok := validateStateEcho(chatStateWireOf(c, now, time.UTC), []string{"svc-01"}, nil, now)
	if got := mergeStateEcho(ChatContext{}, w); !ok || got.Team != "team-orion" || !got.TeamOwn || got.TeamPick != "payments" {
		t.Fatalf("yankı takımı taşımalı: %+v", got)
	}
	if got := unscopedState(c); got.Team != "team-orion" || got.Service != "" {
		t.Fatalf("konu bırakılınca takım kalır, servis düşer: %+v", got)
	}
}

func TestNamedTeamProblemsIsRead(t *testing.T) {
	c, err := lfPlanTeamOverview(mcptools.LFTeamOverviewArgs{Team: "team-orion", View: "problems"})
	if err != nil || c.Route.Intent != guidedMyProblems || c.Route.Team != "team-orion" {
		t.Fatalf("%+v %v", c.Route, err)
	}
}

// Yazıyla söylenen takım: model team parametresini unutur, istekte kart seçimi
// yoktur; okuma yine o takımla koşar, takım sorulmaz — sonraki turda da.
func TestTypedTeamDrivesTeamOverview(t *testing.T) {
	for _, view := range []string{"top_errors"} {
		s, l, _ := raRig(t, func(n int) (int, map[string]any) {
			if n%2 == 0 {
				return 200, toolCallMsg([2]string{mcptools.LFTeamOverviewName, `{"view":"` + view + `"}`})
			}
			return 200, answerMsg("Takımın hataları tabloda.")
		})
		raPost(t, s, raAsk{q: "takımım team-orion, hatalarımız neler?", tz: "UTC"})
		if seen := modelSawToolResult(t, l); !strings.Contains(seen, `"team":"team-orion"`) || strings.Contains(seen, `"ask"`) {
			t.Fatalf("%s ilk tur:\n%s", view, seen)
		}
		body := raPost(t, s, raAsk{q: "takımımın en hatalı servisleri hangileri peki?", tz: "UTC", prior: []map[string]any{
			{"role": "user", "text": "takımım team-orion, hatalarımız neler?"}, {"role": "assistant", "text": "Takımın hataları tabloda."}}})
		if sc := raPart(t, body, "data-scope"); sc["team"] != "team-orion" || sc["teamPick"] != nil {
			t.Fatalf("%s ikinci tur kapsamı: %v", view, sc)
		}
	}
}
