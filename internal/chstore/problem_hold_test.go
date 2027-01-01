package chstore

import (
	"strings"
	"testing"
	"time"
)

func TestStepProblemHold(t *testing.T) {
	t0 := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	p := Problem{ID: "p1", RuleID: "r1", Status: "acknowledged", Assignee: "ekip-a", Description: "error_rate = 9.00 (threshold > 5.00)"}

	// İlk adım: süre son ölçümden; sonraki adımlar damgadan (updated_at tazelense de).
	q, done := StepProblemHold(p, HoldUnread, t0, t0.Add(3*time.Minute))
	if done || !ProblemHeld(q.Description) || q.Status != "acknowledged" || q.Assignee != "ekip-a" {
		t.Fatalf("ilk adım: %v %+v", done, q)
	}
	q, done = StepProblemHold(q, HoldUnread, t0.Add(2*time.Hour), t0.Add(2*time.Hour+59*time.Minute))
	if done || strings.Count(q.Description, string(HoldUnread)) != 1 {
		t.Fatalf("2:59: kapandı=%v %q", done, q.Description)
	}
	if StripProblemHold(q.Description) != p.Description {
		t.Errorf("not düşünce açıklama değişmiş: %q", StripProblemHold(q.Description))
	}
	for reason, want := range map[HoldReason]string{
		HoldUnread: "ölçüm 3 saattir okunamıyor, düzeldiği doğrulanmadı",
		HoldNoData: "3 saattir ölçüm gelmiyor, düzeldiği doğrulanmadı",
	} {
		c, done := StepProblemHold(q, reason, time.Time{}, t0.Add(ProblemHoldMax))
		if !done || c.Status != "resolved" || c.ResolvedAt == nil || ProblemHeld(c.Description) || !strings.HasSuffix(c.Description, " · auto-resolved: "+want) {
			t.Errorf("%s süre sonu: %v %+v", reason, done, c)
		}
	}
	// Son ölçümün anı bilinmiyorsa not ondan söz etmez; biçim sonraki adımda korunur.
	u, _ := StepProblemHold(p, HoldUnread, time.Time{}, t0)
	u, _ = StepProblemHold(u, HoldUnread, t0, t0.Add(time.Hour))
	if want := "ölçüm okunamıyor (2027-01-01 15:00 +03:00 saatinden beri) · " + p.Description; u.Description != want {
		t.Errorf("bilinmeyen an: %q, beklenen %q", u.Description, want)
	}
	if !strings.Contains(q.Description, "(son geçerli ölçüm 2027-01-01 15:00 +03:00)") {
		t.Errorf("bilinen an: %q", q.Description)
	}
	if _, done := StepProblemHold(u, HoldUnread, time.Time{}, t0.Add(ProblemHoldMax)); !done {
		t.Error("bilinmeyen anla başlayan süre dolmadı")
	}
	// Ölçüm gelip düzelen satır bugünkü gibi kapanır: not kalmaz.
	MarkResolved(&q, t0.UnixNano())
	if q.Description != p.Description {
		t.Errorf("kapanışta not kaldı: %q", q.Description)
	}
	if ProblemHeld("ölçüm okunamıyor diye bir cümle") {
		t.Error("damgasız cümle not sayılmaz")
	}
}

// Liste ve detay aynı bağlam satırını gösterir; not başlığa karışmaz.
func TestStandardShowsHoldNote(t *testing.T) {
	p := Problem{ID: "p1", RuleID: "r1", RuleName: "Hata oranı", Service: "orders-api", Metric: "error_rate", Comparator: ">", Value: 9, Threshold: 5,
		Status: "open", Description: "error_rate = 9.00 (threshold > 5.00)"}
	plain := StandardizeProblem(p, StdFacts{})
	held, _ := StepProblemHold(p, HoldNoData, time.Time{}, time.Now())
	std := StandardizeProblem(held, StdFacts{})
	if len(std.Context) != len(plain.Context)+1 || !strings.HasPrefix(std.Context[0], string(HoldNoData)) {
		t.Errorf("bağlam: %v", std.Context)
	}
	if len(std.ContextMsgs) != len(std.Context) || std.ContextMsgs[0].K != "ctx.heldNoDataSince" {
		t.Errorf("bağlam anahtarları: %+v", std.ContextMsgs)
	}
	if std.Headline != plain.Headline {
		t.Errorf("başlık değişti: %q / %q", std.Headline, plain.Headline)
	}
}
