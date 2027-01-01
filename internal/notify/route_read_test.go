package notify

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Okunamayan kanal listesi, ekip kaydı ya da cluster "kimseye gitmedi" diye
// yazılmaz; huni gerçek SendProblemAlert'ten geçer, yalnız okumalar taklittir.
func TestRoutingReadFailures(t *testing.T) {
	down := errors.New("read: i/o timeout")
	bySRE := chstore.ChannelMatchRules{SRETeams: []string{"sre-a"}}
	byCluster := chstore.ChannelMatchRules{Clusters: []string{"c-1"}}
	type fails struct{ teams, contacts, channels, clusters, owner int } // baştan kaç deneme düşer
	const always = 99
	for name, c := range map[string]struct {
		fail     fails
		rules    []chstore.ChannelMatchRules
		mailOn   bool
		mailed   bool // ekip maili önceden gitmiş
		service  string
		sent     int
		rows     []string // işaret satırlarının channel_kind'i
		inReason string
	}{
		"kanal listesi ikinci denemede":    {fail: fails{channels: 1}, rules: []chstore.ChannelMatchRules{{}}, sent: 1},
		"kanal listesi hiç":                {fail: fails{channels: always}, rules: []chstore.ChannelMatchRules{{}}, rows: []string{"unread"}, inReason: "kanal listesi"},
		"ekip kaydı ikinci denemede":       {fail: fails{teams: 1}, rules: []chstore.ChannelMatchRules{bySRE}, sent: 1},
		"ekip kaydı hiç, biri süzgeçsiz":   {fail: fails{teams: always}, rules: []chstore.ChannelMatchRules{bySRE, {}}, sent: 1, rows: []string{"unread"}, inReason: "gönderilemeyen kanal: k0."},
		"ekip kaydı hiç ama gerekmiyor":    {fail: fails{teams: always}, rules: []chstore.ChannelMatchRules{{}}, sent: 1},
		"ekip kaydı hiç, servis süzgeci":   {fail: fails{teams: always}, rules: []chstore.ChannelMatchRules{{Services: []string{"baska"}, SRETeams: []string{"sre-a"}}}, rows: []string{"none"}},
		"ekip kaydı hiç, ekip maili":       {fail: fails{teams: always}, mailOn: true, rows: []string{"unread"}, inReason: "Ekip maili gönderilemedi"},
		"ekip kaydı hiç, mail zaten gitti": {fail: fails{teams: always}, mailOn: true, mailed: true},
		"ekip adresleri hiç":               {fail: fails{contacts: always}, rows: []string{"unread"}, inReason: "ekip adresleri"},
		"db sahibi hiç":                    {fail: fails{owner: always}, mailOn: true, service: "db:oracle@db-1", rows: []string{"unread"}, inReason: "servisin ekip kaydı"},
		"cluster ikinci denemede":          {fail: fails{clusters: 1}, rules: []chstore.ChannelMatchRules{byCluster}, sent: 1},
		"cluster hiç":                      {fail: fails{clusters: always}, rules: []chstore.ChannelMatchRules{byCluster}, rows: []string{"unread"}, inReason: "cluster"},
		"cluster hiç, süzen kanal yok":     {fail: fails{clusters: always}, rules: []chstore.ChannelMatchRules{{}}, sent: 1},
		"okundu, eşleşme yok":              {rules: []chstore.ChannelMatchRules{{Clusters: []string{"c-9"}}}, rows: []string{"none"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newMaintRig(t)
			n := r.attach(New(nil))
			n.mwAt = time.Now() // bakım penceresi yok
			calls := map[string]int{}
			try := func(what string, failures int) error {
				calls[what]++
				if calls[what] <= failures {
					return down
				}
				return nil
			}
			isDB := strings.HasPrefix(c.service, "db:")
			n.route = routeSources{
				ignored: func(context.Context, string) (bool, error) { return false, nil },
				teams: func(context.Context, string) (*chstore.ServiceMetadata, error) {
					if err := try("teams", c.fail.teams); err != nil || isDB {
						return nil, err
					}
					return &chstore.ServiceMetadata{SRETeam: "sre-a"}, nil
				},
				owner: func(context.Context, string) (chstore.DBOwner, bool, error) {
					return chstore.DBOwner{}, false, try("owner", c.fail.owner)
				},
				contacts: func(context.Context) (chstore.TeamContacts, error) {
					return chstore.TeamContacts{Enabled: c.mailOn, MinSeverity: "info", Contacts: map[string]string{"sre-a": "sre-a@example.test"}}, try("contacts", c.fail.contacts)
				},
				channels: func(context.Context, string) ([]chstore.NotificationChannel, error) {
					var out []chstore.NotificationChannel
					for i, m := range c.rules {
						out = append(out, chstore.NotificationChannel{ID: string(rune('0' + i)), Name: "k" + string(rune('0'+i)), Type: "slack",
							Config: []byte(`{"webhookUrl":"` + r.srv.URL + `"}`), MatchRules: m})
					}
					return out, try("channels", c.fail.channels)
				},
				clusters: func(context.Context, time.Duration) (map[string][]string, error) {
					return map[string][]string{"svc-a": {"c-1"}}, try("clusters", c.fail.clusters)
				},
				mails: func(context.Context, []string, string) (chstore.TeamMailFacts, error) {
					if c.mailed {
						return chstore.TeamMailFacts{SentAt: time.Now().UnixNano()}, nil
					}
					return chstore.TeamMailFacts{}, nil
				},
			}
			p := holdProblem("p-1", time.Second)
			p.RuleID, p.RunbookURL = "", "https://runbook.example.test" // kural okuması yok
			if isDB {
				p.Service, p.Kind = c.service, chstore.ProblemKindDB
			}
			n.SendProblemAlert(context.Background(), p)
			n.shadow.wg.Wait()

			if len(r.bodies) != c.sent {
				t.Errorf("giden mesaj %d, istenen %d", len(r.bodies), c.sent)
			}
			var rows []string
			for _, e := range r.log {
				if e.ChannelKind != "unread" && e.ChannelKind != "none" {
					continue
				}
				rows = append(rows, e.ChannelKind)
				if e.OK || !strings.Contains(e.Error, c.inReason) {
					t.Errorf("satır: ok=%v %q, %q geçmeli", e.OK, e.Error, c.inReason)
				}
			}
			if !slices.Equal(rows, c.rows) {
				t.Errorf("işaret satırları %v, istenen %v", rows, c.rows)
			}
			if c.sent > 0 && calls["clusters"] == 0 {
				t.Error("cluster okunmadı: webhook gövdesi cluster'sız gider")
			}
			for what, k := range calls {
				if k > routeReadTries {
					t.Errorf("%s %d kez okundu", what, k)
				}
			}
		})
	}
}

// İptal edilen ctx yeniden denemez; paylaşılan süre bitince de denenmez.
func TestReadRouteStops(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	for name, c := range map[string]struct {
		ctx  context.Context
		left time.Duration
	}{"ctx iptal": {canceled, routeRetryBudget}, "süre bitti": {context.Background(), 0}} {
		tries, began := 0, time.Now()
		_, err := readRoute(c.ctx, &routeReads{left: c.left}, routeReadTries, func(context.Context) (int, error) {
			tries++
			return 0, errors.New("ch")
		})
		if err == nil || tries != 1 || time.Since(began) > routeBackoff {
			t.Errorf("%s: %d deneme, hata %v", name, tries, err)
		}
	}
}

// Önceki okumalar ortak süreyi bitirse de kanal listesi yeniden denenir; exception
// bildirimi hiç yeniden denemez ve "okunamadı" yazmaz.
func TestChannelListHasItsOwnRetries(t *testing.T) {
	for name, c := range map[string]struct {
		rule  string
		tries int
		notes int
	}{"Problem": {"r1", 2, 1}, "exception grubu": {chstore.ExceptionGroupRulePrefix + "new", 1, 0}} {
		tries := 0
		n := New(nil)
		n.route.channels = func(context.Context, string) ([]chstore.NotificationChannel, error) {
			if tries++; tries < 2 {
				return nil, errors.New("ch")
			}
			return []chstore.NotificationChannel{{ID: "k"}}, nil
		}
		rr := newRouteReads(chstore.Problem{RuleID: c.rule})
		rr.left = 0
		if _, err := n.readChannels(context.Background(), rr, "critical"); tries != c.tries || (err == nil) != (c.tries == 2) {
			t.Errorf("%s: %d deneme, %v", name, tries, err)
		}
		rr.note("kanal listesi", errors.New("ch"))
		if len(rr.notes) != c.notes {
			t.Errorf("%s: %d not", name, len(rr.notes))
		}
	}
}

// Eskiden cevap veren yavaş okuma kesilmez: "mail gitti mi" sorgusunun sunucu
// sınırı 10 sn; daha kısa bir istemci sınırı ikinci maili doğururdu.
func TestFirstReadKeepsDriverLimit(t *testing.T) {
	n := New(nil)
	n.route.mails = func(ctx context.Context, _ []string, _ string) (chstore.TeamMailFacts, error) {
		at, ok := ctx.Deadline()
		if !ok || time.Until(at) < 15*time.Second {
			t.Errorf("sınır çok kısa: %v", time.Until(at))
		}
		return chstore.TeamMailFacts{SentAt: 1}, nil
	}
	if send, _ := n.teamMailGate(context.Background(), &routeReads{}, chstore.Problem{ID: "p"}); send {
		t.Error("gitmiş mail görülmedi")
	}
}
