package chstore

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// Ekip maili açılış başına: 90 günde bir kimliğe tek mail kuralı, kimliği sabit
// Problem'in sonraki arızalarında ekibi habersiz bırakıyordu.
func TestTeamMailVerdict(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	ago := func(d time.Duration) int64 { return now.Add(-d).UnixNano() }
	const week = 7 * 24 * time.Hour
	for name, c := range map[string]struct {
		f        TeamMailFacts
		started  int64
		want     string
		reopened bool
	}{
		"hiç gitmemiş":                       {TeamMailFacts{}, ago(0), TeamMailSend, false},
		"hiç gitmemiş, yeni kapanmış":        {TeamMailFacts{ClosedAt: ago(time.Minute)}, ago(0), TeamMailSend, false},
		"yalnız başarısız deneme":            {TeamMailFacts{FailedAt: ago(time.Hour)}, ago(2 * time.Hour), TeamMailSend, false},
		"bu açılışa gitmiş":                  {TeamMailFacts{SentAt: ago(time.Hour)}, ago(time.Hour + time.Second), TeamMailSent, false},
		"önceki kapanış eski, buna gitmiş":   {TeamMailFacts{SentAt: ago(time.Hour), ClosedAt: ago(week)}, ago(2 * time.Hour), TeamMailSent, false},
		"kaynağın saati 30 sn ileride":       {TeamMailFacts{SentAt: ago(time.Hour)}, ago(time.Hour - 30*time.Second), TeamMailSent, false},
		"29 dk önce kapanmış":                {TeamMailFacts{SentAt: ago(week), ClosedAt: ago(29 * time.Minute)}, ago(0), TeamMailHold, true},
		"30 dk önce kapanmış":                {TeamMailFacts{SentAt: ago(week), ClosedAt: ago(30 * time.Minute)}, ago(0), TeamMailSend, true},
		"başlangıcı ilk mailden önce":        {TeamMailFacts{SentAt: ago(week), ClosedAt: ago(5 * 24 * time.Hour)}, ago(2 * week), TeamMailSend, true},
		"kapanış işareti yok, sonra açılmış": {TeamMailFacts{SentAt: ago(week)}, ago(0), TeamMailSend, true},
		"mail yoldayken kapanmış":            {TeamMailFacts{SentAt: ago(10 * time.Minute), ClosedAt: ago(11 * time.Minute)}, ago(0), TeamMailHold, true},
	} {
		if got, re := c.f.Verdict(c.started, now); got != c.want || re != c.reopened {
			t.Errorf("%s: %s/%v, istenen %s/%v", name, got, re, c.want, c.reopened)
		}
	}
}

func TestTeamMailPendingOf(t *testing.T) {
	for name, c := range map[string]struct {
		f    TeamMailFacts
		want bool
	}{
		"işaret yok":        {TeamMailFacts{SentAt: 1, ClosedAt: 2}, false},
		"bekliyor":          {TeamMailFacts{SentAt: 1, ClosedAt: 2, HeldAt: 3, FailedAt: 4}, true},
		"gitti":             {TeamMailFacts{ClosedAt: 2, HeldAt: 3, SentAt: 4}, false},
		"düşürüldü":         {TeamMailFacts{SentAt: 1, ClosedAt: 2, HeldAt: 3, DroppedAt: 4}, false},
		"beklerken kapandı": {TeamMailFacts{SentAt: 1, HeldAt: 3, ClosedAt: 4}, false},
		"yeniden beklemeye": {TeamMailFacts{SentAt: 1, ClosedAt: 4, HeldAt: 5, DroppedAt: 3}, true},
	} {
		if got := c.f.Pending(); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// Kapanış işareti yalnız KAPATAN yazımda ve yeniden gelebilecek kimlikte düşer.
func TestNeedsCloseMark(t *testing.T) {
	closed := Problem{ID: "ml-svc:svc-a", Status: "open"}
	MarkResolved(&closed, 1)
	random := closed
	random.ID = "0123456789abcdef01234567"
	reread := Problem{ID: "ml-svc:svc-a", Status: "resolved"} // atama / AI özeti yazımı
	reopened := closed
	reopened.Status = "open"
	for name, c := range map[string]struct {
		p    Problem
		want bool
	}{"kapatan yazım": {closed, true}, "rastgele kimlik": {random, false}, "kapalı satırın sonraki yazımı": {reread, false}, "açık satır": {reopened, false}} {
		if got := needsCloseMark(c.p); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	src, err := os.ReadFile("problem.go")
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := strings.Cut(string(src), "func (s *Store) UpsertProblem(")
	body, _, _ = strings.Cut(body, "\nfunc ")
	if !strings.Contains(body, "if err == nil && needsCloseMark(p) {") {
		t.Error("UpsertProblem kapanış işaretini yazmıyor")
	}
}

func TestTeamMailSQLBounds(t *testing.T) {
	facts, fa := teamMailFactsSQL([]string{"problem"}, "p", "team-routing")
	pending, pa := teamMailPendingSQL(time.Unix(0, 0), "team-routing")
	events, ea := teamMailEventsSQL([]string{"p"}, "team-routing")
	for name, c := range map[string]struct {
		q    string
		args []any
	}{"geçmiş": {facts, fa}, "bekleyen": {pending, pa}, "kapanış": {events, ea}} {
		for _, must := range []string{"WHERE sent_at >=", "LIMIT", "max_execution_time"} {
			if !strings.Contains(c.q, must) {
				t.Errorf("%s: %q yok", name, must)
			}
		}
		if n := strings.Count(c.q, "?"); n != len(c.args) {
			t.Errorf("%s: %d yer, %d argüman (%s)", name, n, len(c.args), fmt.Sprint(c.args...))
		}
	}
}

// Ekip, açılışını aldığı her arıza için bir ÇÖZÜLDÜ maili alır.
func TestTeamMailClosingOf(t *testing.T) {
	min := func(m int) int64 { return int64(m) * int64(time.Minute) }
	mail := func(m int) TeamMailEvent {
		return TeamMailEvent{At: min(m), Channel: "team-routing", OK: true, Target: "a@x, b@x"}
	}
	done := func(m int, to string) TeamMailEvent {
		return TeamMailEvent{At: min(m), Channel: TeamMailResolvedChannel, OK: true, Target: to}
	}
	fail := func(ch string, m int) TeamMailEvent { return TeamMailEvent{At: min(m), Channel: ch, Code: "smtp"} }
	mark := func(code string, m int) TeamMailEvent {
		return TeamMailEvent{At: min(m), Channel: "team_mail", Code: code}
	}
	const week = 7 * 24 * 60
	for name, c := range map[string]struct {
		events  []TeamMailEvent
		started int
		want    string
		failed  int
	}{
		"hiç gitmemiş":                   {nil, 1, "", 0},
		"gönderim başarısız":             {[]TeamMailEvent{fail("team-routing", 1), mark(TeamMailClosed, 20)}, 1, "", 0},
		"gitti, kapandı":                 {[]TeamMailEvent{mail(1), mark(TeamMailClosed, 20)}, 1, "a@x, b@x", 0},
		"rastgele kimlik, işaret yok":    {[]TeamMailEvent{mail(1)}, 1, "a@x, b@x", 0},
		"satırlar yeniden eskiye":        {[]TeamMailEvent{done(36, "a@x, b@x"), mark(TeamMailClosed, 20), mail(1)}, 1, "", 0},
		"bir alıcı aldı":                 {[]TeamMailEvent{mail(1), done(36, "a@x"), fail(TeamMailResolvedChannel, 36)}, 1, "b@x", 36},
		"mail yoldayken kapandı":         {[]TeamMailEvent{mark(TeamMailClosed, 1), mail(2)}, 1, "a@x, b@x", 0},
		"beklemeye alınan aynı arıza":    {[]TeamMailEvent{mail(1), mark(TeamMailClosed, 20), mark(TeamMailHeld, 30), mark(TeamMailClosed, 45)}, 30, "a@x, b@x", 0},
		"kapanışı gitti, bekleyen düştü": {[]TeamMailEvent{mail(1), mark(TeamMailClosed, 20), done(36, "a@x, b@x"), mark(TeamMailHeld, 40), mark(TeamMailClosed, 45)}, 40, "", 0},
		"yeni açılış haber verilmemiş":   {[]TeamMailEvent{mail(1), mark(TeamMailClosed, 20), mark(TeamMailClosed, week+20)}, 1, "", 0},
		"işaretsiz, yeni açılış":         {[]TeamMailEvent{mail(1)}, week, "", 0},
	} {
		got := TeamMailClosingOf(c.events, "team-routing", min(c.started))
		if got.To != c.want || got.FailedAt != min(c.failed) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
