package notify

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Operatör kararı, 2027-01-01: 3 saat ölçülemediği için kapanan Problem "ÇÖZÜLDÜ" diye bildirilmez.
func TestUnmeasuredCloseIsNotResolved(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	n := &Notifier{}
	for _, reason := range []chstore.HoldReason{chstore.HoldUnread, chstore.HoldNoData} {
		v, p := trTestView()
		p.Priority = "P1"
		p, expired := chstore.StepProblemHold(p, reason, now.Add(-4*time.Hour), now)
		if !expired {
			t.Fatal("süre dolmadı")
		}
		life, th, persist := nextLifecycle(nil, "k", "m", p, now)
		if life != LifeUnmeasured || !persist || th.State != chstore.NotifyThreadResolved {
			t.Fatalf("%s: %q %v %q", reason, life, persist, th.State)
		}
		v.Life, v.Thread, v.Std.Since.Ongoing = life, th, false
		mail := n.buildEmailHTMLTR(v, p, nil, "") + n.buildEmailBodyTR(v, p, nil, "") + trChatTitle(v, p)
		for _, want := range []string{"KAPANDI, ölçülemedi", "ölçülemediği için kapandı", "düzeldiği doğrulanmadı"} {
			if !strings.Contains(mail, want) {
				t.Errorf("%s: %q yok", reason, want)
			}
		}
		for _, bad := range []string{"ÇÖZÜLDÜ", "#16a34a", "bitti"} {
			if strings.Contains(mail, bad) {
				t.Errorf("%s: %q olmamalı", reason, bad)
			}
		}
		if strings.Contains(strings.Join(trThreadHeaders(v, p), "\n"), "Importance") {
			t.Error("kapanış yüksek önemli gitmez")
		}
	}
	_, p := trTestView()
	p.Status = "resolved"
	if life, _, _ := nextLifecycle(nil, "k", "m", p, now); life != LifeResolved {
		t.Errorf("gerçek düzelme: %q", life)
	}
}
