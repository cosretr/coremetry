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
	for name, c := range map[string]struct {
		q    string
		args []any
	}{"geçmiş": {facts, fa}, "bekleyen": {pending, pa}} {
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
