package problemengine

// standdown.go — geri dönüş (`on` → `shadow` ya da `off`): motorun açık satırları
// "motor kapatıldı" diye kapanır (ÇÖZÜLDÜ gitmez, arıza bitmedi) ve `on` boyunca
// bildirimi düşmüş, hâlâ açık ve v2'nin de bildirmediği eski satırlar bir kez
// bildirilir. Silinen bir şey yoktur.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// standDownTicks — öteki süreçler kipi 30 sn'ye dek geç öğrenir ve o arada düşen
// açılışı kaydeder: temizlik birkaç tik sürer, sonra hiçbir okuma yapmaz.
const standDownTicks = 3

// standDown — her liderliğin başında ve `on`dan her inişte koşar. Ayar hiç
// okunamadıysa kip bilinmiyordur, dokunulmaz. e.mu tutulurken çağrılır.
func (e *Engine) standDown(ctx context.Context, now time.Time) error {
	if e.pub == nil || e.down <= 0 || !chstore.ProblemEngineKnown() {
		return nil
	}
	snap, err := e.r.OpenProblemsSnapshot(ctx)
	if err != nil {
		return fmt.Errorf("geri dönüş: açık problemler: %w", err)
	}
	var failed error
	for _, p := range snap.All() {
		if !chstore.IsEngineProblem(p.RuleID) {
			continue
		}
		if !e.leader.IsLeader() {
			return errLostLeader
		}
		if err := e.closeRow(ctx, *p, chstore.EngineClosedOff, now); err != nil {
			failed = err
		}
	}
	left, err := e.resend(ctx, snap, now)
	if failed = errors.Join(failed, err); failed == nil && left == 0 {
		e.down--
	}
	return failed
}

// handBack — motor `on`, bildirimi kapalı: bildirim açıkken düşmüş açılışlar eski
// motora geri verilir. Satırlar ve durum değişmez. e.mu tutulurken çağrılır.
func (e *Engine) handBack(ctx context.Context, now time.Time) error {
	if e.pub == nil || e.hush <= 0 {
		return nil
	}
	snap, err := e.r.OpenProblemsSnapshot(ctx)
	if err != nil {
		return fmt.Errorf("bildirim devri: açık problemler: %w", err)
	}
	left, err := e.resend(ctx, snap, now)
	if err == nil && left == 0 {
		e.hush--
	}
	return err
}

// resend — düşen açılışlar. Kayıt gönderimden ÖNCE silinir: silinemeyen
// gönderilmez, böylece hiçbir açılış iki kez gitmez. left: sonraki tike kalan.
func (e *Engine) resend(ctx context.Context, snap *chstore.OpenProblems, now time.Time) (left int, err error) {
	ds, err := e.pub.ListEngineDropped(ctx)
	if err != nil || len(ds) == 0 {
		return 0, err
	}
	type item struct {
		d   chstore.EngineDropped
		row chstore.Problem
	}
	var todo []item
	var done []chstore.EngineDropped
	var ids []string
	from := now.UnixNano()
	for _, d := range ds {
		row := snap.ByID(d.ProblemID)
		switch {
		case row == nil && now.UnixNano()-d.At <= int64(dropLag):
			left++ // satır okuması gecikmiş olabilir
		case row == nil || row.Status != "open" || row.StartedAt != d.StartedAt:
			done = append(done, d)
		default:
			todo, ids = append(todo, item{d, *row}), append(ids, d.ProblemID)
			from = min(from, d.StartedAt)
		}
	}
	since := time.Unix(0, max(from, now.Add(-factsMax).UnixNano()))
	told := map[string]bool{}
	for part := range slices.Chunk(ids, rowChunk) {
		facts, err := e.pub.ProblemSendFacts(ctx, part, since)
		if err != nil {
			return len(ds), fmt.Errorf("geri dönüş: gönderilmiş bildirimler: %w", err)
		}
		for id, f := range facts {
			told[id] = f.OK > 0
		}
	}
	todo = slices.DeleteFunc(todo, func(x item) bool {
		if told[x.d.ProblemID] {
			done = append(done, x.d)
		}
		return told[x.d.ProblemID]
	})
	if len(done) > 0 {
		if err := e.pub.ClearEngineDropped(ctx, done); err != nil {
			return len(ds), fmt.Errorf("geri dönüş: %w", err)
		}
	}
	prio := func(p chstore.Problem) string {
		s, _ := chstore.PreviewProblemPriority(p, now.UnixNano(), chstore.CurrentProblemPriority())
		return s
	}
	slices.SortStableFunc(todo, func(a, b item) int {
		return cmp.Or(cmp.Compare(prio(a.row), prio(b.row)), cmp.Compare(a.row.StartedAt, b.row.StartedAt))
	})
	began := time.Now()
	for i, x := range todo {
		if time.Since(began) > sendBudget {
			return left + len(todo) - i, nil
		}
		if !e.leader.IsLeader() {
			return left + len(todo) - i, errLostLeader
		}
		if err := e.pub.ClearEngineDropped(ctx, []chstore.EngineDropped{x.d}); err != nil {
			return left + len(todo) - i, fmt.Errorf("geri dönüş: %w", err)
		}
		log.Printf("[problem-engine] motor kapatıldı, atlanan açılış bildiriliyor: %s · %s", x.row.ID, x.row.RuleName)
		e.deliver(ctx, x.row, false)
	}
	return left, nil
}
