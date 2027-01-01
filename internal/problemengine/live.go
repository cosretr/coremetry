package problemengine

// live.go — `on` kipi: motorun Problemleri `pm:` satırı olarak yazılır ve aynı
// bildirim yolundan (notify.SendProblemAlert) gider
// (docs/anomaly/problem-motoru-v2.md §4.1, §5).
//
// Sıra, her adım bir sonrakinin şartı: kimlik dizini → satır → bildirim. Böylece
// tik ortasında ölen liderin yerine geçen motor yazılmış her satırı tanır,
// yazılamayan Problem bildirilmez. Her yazım ve gönderimden önce liderlik sorulur.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
)

const (
	sendBudget  = time.Minute      // bir tikte gönderime ayrılan süre; kalan sonraki tikte
	sendTimeout = 20 * time.Second // yanıt vermeyen kanal motoru tutmaz
	rowChunk    = 500
	historyRows = 2000
	factsMax    = 80 * day // notification_log ömrü 90 gün
	dropLag     = 5 * time.Minute
	rowAffected = 10
)

var errLostLeader = errors.New("liderlik tik ortasında bitti; kalanı yeni lider yapar")

// Publisher — `on` kipinin depo yüzü. Gölge bu yüzü yalnız geri dönüşte kullanır.
type Publisher interface {
	UpsertProblem(ctx context.Context, p chstore.Problem) error
	EngineProblemRows(ctx context.Context, ids []string) ([]chstore.Problem, error)
	ListProblems(ctx context.Context, f chstore.ProblemFilter) ([]chstore.Problem, error)
	ProblemSendFacts(ctx context.Context, ids []string, since time.Time) (map[string]chstore.ResolvedSendFacts, error)
	ListEngineDropped(ctx context.Context) ([]chstore.EngineDropped, error)
	ClearEngineDropped(ctx context.Context, ds []chstore.EngineDropped) error
}

// SendFunc — notify.Notifier.SendProblemAlert. refire: zaten bildirilmiş Problem
// P1'e yükseldi. Bildirim anahtarı kapalıyken de çağrılır: kanala gitmez, "gönderilirdi"
// kaydını ve ekran yenilemesini notify yapar (engine_gate.go).
type SendFunc func(ctx context.Context, p chstore.Problem, refire bool)

// SetPublisher — Start'tan önce, bir kez. quiet: satırı bildirimsiz üreten kaynak
// (Oracle gölge kipi); yalnız onlardan açılan Problem yazılır, bildirilmez.
func (e *Engine) SetPublisher(p Publisher, send SendFunc, quiet func(chstore.Problem) bool) {
	e.pub, e.send, e.quiet, e.down = p, send, quiet, standDownTicks
}

// published — `on` kipinde bu liderliğin bildiği satırlar.
type published struct {
	since     int64
	loud      int64                      // bildirim ne zaman açıldı; 0 = kapalı
	rows      map[string]chstore.Problem // açık pm: satırları, son yazılan hâli
	wrote     map[string]time.Time
	dismissed map[string]bool   // satırı operatör kapattı: arıza sürse de yeniden açılmaz
	told      map[string]bool   // `on` öncesinde bildirilmiş, hâlâ açık eski kayıtlar
	notes     map[string]string // biten Problem → neden

	briefs []chstore.Problem // yazılacak kısa arızalar

	failures, waiting, dropped int
}

func (l *published) report() *chstore.ProblemEngineLive {
	return &chstore.ProblemEngineLive{Since: l.since, Rows: len(l.rows), RowFailures: l.failures, Waiting: l.waiting, Dropped: l.dropped}
}

// adoptRows — SAF: dizinde adı geçmeyen açık satırlar da devralınır (dizini
// yazamadan ölen lider). Tohum olay kimliğin özetinden bulunur.
func adoptRows(idx []pc.IndexEntry, rows []chstore.Problem, evs []pc.Event) []pc.IndexEntry {
	known := map[string]bool{}
	for _, x := range idx {
		known[x.ProblemID] = true
	}
	var seeds map[string]string
	for _, p := range rows {
		if known[p.ID] {
			continue
		}
		if seeds == nil {
			seeds = map[string]string{}
			for i := range evs {
				if evs[i].State != pc.StClosed {
					seeds[pc.ProblemID(&evs[i])] = evs[i].ID
				}
			}
		}
		idx = append(idx, pc.IndexEntry{ProblemID: p.ID, SeedEvent: seeds[p.ID], StartNs: p.StartedAt, OpenNs: p.StartedAt, Title: p.RuleName})
	}
	return idx
}

// takeOver — `on` kipinin ya da liderliğin ilk tiki ve bildirim anahtarının her
// değişimi: yazılmış satırlar ve gerçekten gitmiş bildirimler okunur. Biri bile
// okunamazsa karar verilmez. Bildirim yeni açıldıysa o an açık Problemler
// bildirilmiş sayılır: yalnız P1'e yükselişleri ve sonradan açılanlar gider.
func (e *Engine) takeOver(ctx context.Context, t *term, in input, notify bool, now time.Time) error {
	mark := t.mark
	if mark.Since == 0 {
		mark.Since = now.UnixNano()
	}
	unmuted := notify && mark.Loud == 0
	switch {
	case unmuted:
		mark.Loud = now.UnixNano()
	case !notify:
		mark.Loud = 0
	}
	l := &published{since: mark.Since, loud: mark.Loud, rows: map[string]chstore.Problem{}, wrote: map[string]time.Time{},
		dismissed: map[string]bool{}, told: map[string]bool{}, notes: map[string]string{}}

	var ids, old []string
	from := now.UnixNano()
	for _, p := range t.st.Problems() {
		if p.Status == "open" || p.Status == "analysis" {
			ids = append(ids, p.ID)
			from = min(from, p.StartNs)
		}
	}
	for _, p := range in.old {
		if chstore.EngineOwnsRule(p.RuleID) {
			old = append(old, p.ID)
			from = min(from, p.StartedAt)
		}
	}
	since := time.Unix(0, max(from, now.Add(-factsMax).UnixNano()))
	facts := map[string]chstore.ResolvedSendFacts{}
	for part := range slices.Chunk(slices.Concat(ids, old), rowChunk) {
		m, err := e.pub.ProblemSendFacts(ctx, part, since)
		if err != nil {
			return fmt.Errorf("gönderilmiş bildirimler: %w", err)
		}
		for id, f := range m {
			facts[id] = f
		}
	}
	saved := map[string]chstore.Problem{}
	for part := range slices.Chunk(ids, rowChunk) {
		rows, err := e.pub.EngineProblemRows(ctx, part)
		if err != nil {
			return fmt.Errorf("pm: satırları: %w", err)
		}
		for _, p := range rows {
			saved[p.ID] = p
		}
	}
	past, err := e.pub.ListProblems(ctx, chstore.ProblemFilter{RuleIDPrefix: chstore.EngineProblemPrefix, Status: "resolved",
		ResolvedSinceNs: now.Add(-historyFor).UnixNano(), Limit: historyRows})
	if err != nil {
		return fmt.Errorf("pm: geçmişi: %w", err)
	}

	for _, id := range old {
		if facts[id].OK > 0 {
			l.told[id] = true
		}
	}
	t.prio, t.sends = map[string]string{}, nil
	for _, p := range t.st.Problems() {
		f, row := facts[p.ID], saved[p.ID]
		if unmuted { // "gönderilirdi" kaydı gönderim değildir
			p.Notified, p.PreNotified = f.OK > 0, f.OK == 0 && p.Status == "open"
		}
		if p.Status != "open" && p.Status != "analysis" {
			continue
		}
		p.Notified = p.Notified || f.OK > 0
		if p.Notified || p.PreNotified {
			t.prio[p.ID] = sentPriority(f, row)
		}
		switch {
		case row.ID == "":
		case row.Status != "resolved":
			l.rows[p.ID] = row
		case !chstore.EngineQuietClosed(row):
			l.dismissed[p.ID] = true
		}
	}
	t.hist = map[string][]pc.Episode{}
	wait := int64(e.cfg.CloseWaitMin) * int64(time.Minute)
	slices.SortStableFunc(past, func(a, b chstore.Problem) int { return cmp.Compare(a.StartedAt, b.StartedAt) })
	for _, p := range past {
		root := chstore.EngineRowEntity(p)
		if root == "" || p.ResolvedAt == nil || chstore.EngineQuietClosed(p) {
			continue
		}
		sig := pc.Signature(&pc.Problem{Root: pc.Root{Entity: root}, Class: classOf(p.RuleID)})
		ep := pc.Episode{StartNs: p.StartedAt, EndNs: max(p.StartedAt, *p.ResolvedAt-wait), Priority: chstore.EngineRowPriority(p)}
		if p.Threshold > 0 {
			ep.Magnitude = p.Value / p.Threshold
		}
		h := append(t.hist[sig], ep)
		t.hist[sig] = h[max(0, len(h)-maxEpisodes):]
	}
	was := t.mark
	t.mark = mark
	if unmuted { // yeni lider de bilsin: yoksa açılışı bir daha "yeni açıldı" sayar
		if _, err := e.writeIndex(ctx, t, true, now); err != nil {
			t.mark = was
			return err
		}
	}
	t.live = l
	return nil
}

// sentPriority — SAF: bildirilmiş Problemin son bildirilen önceliği. Kanala
// düşmemişse (kanal yok, bakım tutuyor) satırdaki öncelik.
func sentPriority(f chstore.ResolvedSendFacts, row chstore.Problem) string {
	switch {
	case f.P1 > 0:
		return "P1"
	case f.P2 > 0:
		return "P2"
	case f.P3 > 0:
		return "P3"
	case row.ID != "":
		return chstore.EngineRowPriority(row)
	}
	return "" // due o anki önceliği alır
}

// publish — `on` kipinin çıktısı. Dönen sayı due ile aynı.
func (e *Engine) publish(ctx context.Context, t *term, in input, ops []pc.Op, cur []*pc.Problem, now time.Time) (int, error) {
	l := t.live
	l.failures, l.waiting = 0, 0
	l.sync(in)
	for _, op := range ops {
		l.notes[op.ProblemID] = op.Note
	}
	pre := coveredBy(cur, in.old)
	state := t.byID()
	for id, pid := range pre {
		if p := state[pid]; l.told[id] && p != nil && p.StartNs <= l.loud {
			p.PreNotified = true // eski motor bildirmişti; yalnız yükseliş gider
		}
	}

	oldRow := map[string]chstore.Problem{}
	for _, p := range in.old {
		oldRow[p.ID] = p
	}
	type change struct {
		p   *pc.Problem
		row chstore.Problem
	}
	var changes []change
	opening := false
	for _, p := range t.st.Problems() {
		if p.Status != "open" || l.dismissed[p.ID] {
			continue
		}
		have, ok := l.rows[p.ID]
		row, known := t.row(p, have, oldRow)
		if !known || ok && !due(have, row, now.Sub(l.wrote[p.ID])) {
			continue
		}
		opening = opening || !ok
		changes = append(changes, change{p, row})
	}
	slices.SortStableFunc(changes, func(a, b change) int { return byPriority(a.p, b.p) })

	// 1. Dizin: satırı olan her Problem dizinde de olsun.
	if opening {
		if _, err := e.writeIndex(ctx, t, true, now); err != nil {
			return 0, err
		}
	}
	// 2. Satırlar.
	var failed error
	broken := map[string]bool{}
	for _, c := range changes {
		if !e.leader.IsLeader() {
			return 0, errLostLeader
		}
		if err := e.pub.UpsertProblem(ctx, c.row); err != nil {
			l.failures++
			broken[c.p.ID] = true
			failed = fmt.Errorf("pm: satırı yazılamadı: %w", err)
			continue
		}
		if _, ok := l.rows[c.p.ID]; !ok {
			log.Printf("[problem-engine] PROBLEM OPENED %s · %s · %s", c.p.Priority, c.p.ID, c.p.Title)
		}
		l.rows[c.p.ID], l.wrote[c.p.ID] = c.row, now
	}
	// 3. Bildirim: yalnız satırı yazılmış Problem.
	dueNow, suppressed := t.due(now)
	slices.SortStableFunc(dueNow, byPriority)
	began, sent := time.Now(), false
	for _, p := range dueNow {
		row, ok := l.rows[p.ID]
		if l.dismissed[p.ID] {
			continue
		}
		if !ok || broken[p.ID] || time.Since(began) > sendBudget {
			l.waiting++
			continue
		}
		if !e.leader.IsLeader() {
			return suppressed, errLostLeader
		}
		e.deliver(ctx, row, p.Notified || p.PreNotified)
		t.sent(p, now)
		sent = true
	}
	// 4. Biten Problemlerin satırı.
	for _, id := range slices.Sorted(mapKeys(l.rows)) {
		p := state[id]
		if p != nil && p.Status == "open" {
			continue
		}
		if !e.leader.IsLeader() {
			return suppressed, errLostLeader
		}
		last := l.rows[id]
		if p != nil && p.Status == "closed" { // arızanın sonu ve son sayılar
			if row, ok := t.row(p, last, oldRow); ok {
				last = row
			}
		}
		if err := e.closeRow(ctx, last, closeReason(p, l.notes[id]), now); err != nil {
			l.failures++
			failed = err
			continue
		}
		delete(l.rows, id)
		delete(l.wrote, id)
	}
	for id := range l.dismissed {
		if p := state[id]; p == nil || p.Status != "open" && p.Status != "analysis" {
			delete(l.dismissed, id)
		}
	}
	// 5. Açılmadan biten ağır arızalar: kapalı tek satır, bildirim yok.
	for _, op := range ops {
		if p := state[op.ProblemID]; op.Kind == "closed" && op.Note == pc.ReasonBrief && p != nil {
			if row, ok := t.row(p, chstore.Problem{}, oldRow); ok {
				l.briefs = append(l.briefs, briefRow(row, p.EndNs))
			}
		}
	}
	for len(l.briefs) > 0 {
		if !e.leader.IsLeader() {
			return suppressed, errLostLeader
		}
		if err := e.pub.UpsertProblem(ctx, l.briefs[0]); err != nil {
			l.failures++
			failed = errors.Join(failed, fmt.Errorf("pm: kısa arıza yazılamadı: %w", err))
			break // sonraki tikte yeniden denenir
		}
		l.briefs = l.briefs[1:]
	}
	clear(l.notes)
	t.episodes(ops, now)
	if sent { // devralan motor aynı bildirimi yinelemesin
		if _, err := e.writeIndex(ctx, t, true, now); err != nil {
			failed = errors.Join(failed, err)
		}
	}
	if l.loud > 0 { // kapalıyken düşen açılışları handBack geri verir
		if err := e.settleDropped(ctx, t, in, coveredBy(cur, in.old), now); err != nil {
			failed = errors.Join(failed, err)
		}
	}
	return suppressed, failed
}

// sync — operatörün satırdaki işlemleri: üstlenme, atama, AI özeti ve elle kapatma.
func (l *published) sync(in input) {
	for _, p := range in.pm {
		have, ok := l.rows[p.ID]
		if !ok {
			l.rows[p.ID] = p // önceki liderin geç yazdığı satır
			continue
		}
		have.Status, have.Assignee, have.AISummary, have.AISummaryAt = p.Status, p.Assignee, p.AISummary, p.AISummaryAt
		l.rows[p.ID] = have
	}
	for _, p := range in.pmClosed {
		if have, ok := l.rows[p.ID]; ok && !chstore.EngineQuietClosed(p) && p.ResolvedAt != nil && *p.ResolvedAt >= have.StartedAt {
			delete(l.rows, p.ID)
			l.dismissed[p.ID] = true
		}
	}
}

// deliver — tek gönderim; kanal yanıt vermezse arka planda sürer, motor beklemez.
func (e *Engine) deliver(ctx context.Context, p chstore.Problem, refire bool) {
	if e.send == nil {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.send(context.WithoutCancel(ctx), p, refire)
	}()
	select {
	case <-done:
	case <-time.After(sendTimeout):
		log.Printf("[problem-engine] bildirim %s içinde bitmedi, arka planda sürüyor: %s", sendTimeout, p.ID)
	}
}

// closed — SAF: satırın kapanmış hâli.
func closed(p chstore.Problem, reason string, at int64) chstore.Problem {
	chstore.MarkResolved(&p, at)
	p.RuleName = pc.PastTitle(p.RuleName)
	p.Description = chstore.EngineCloseDescription(p.Description, pc.PastTitle, reason)
	return p
}

// briefRow — açılmadan biten arızanın satırı; kapanışı arızanın bittiği andır.
func briefRow(p chstore.Problem, end int64) chstore.Problem {
	return closed(p, chstore.EngineClosedBrief, max(end, p.StartedAt))
}

func (e *Engine) closeRow(ctx context.Context, p chstore.Problem, reason string, now time.Time) error {
	p = closed(p, reason, now.UnixNano())
	if err := e.pub.UpsertProblem(ctx, p); err != nil {
		return fmt.Errorf("pm: satırı kapatılamadı: %w", err)
	}
	log.Printf("[problem-engine] PROBLEM RESOLVED %s · %s (%s)", p.ID, p.RuleName, reason)
	return nil
}

func closeReason(p *pc.Problem, note string) string {
	switch {
	case p == nil:
		return chstore.EngineClosedDropped
	case p.Status == "merged":
		return chstore.EngineClosedMerged
	case note != "":
		return note
	}
	return "normale döndü"
}

// settleDropped — bildirimi düşen eski açılışlardan geri dönüşte gerekmeyecekler
// silinir: kapananlar ve bildirilmiş bir v2 Probleminin karşıladıkları.
func (e *Engine) settleDropped(ctx context.Context, t *term, in input, by map[string]string, now time.Time) error {
	ds, err := e.pub.ListEngineDropped(ctx)
	if err != nil {
		return fmt.Errorf("düşen açılışlar: %w", err)
	}
	open := map[string]bool{}
	for _, p := range in.old {
		open[p.ID] = true
	}
	state := t.byID()
	var done []chstore.EngineDropped
	for _, d := range ds {
		p := state[by[d.ProblemID]]
		told := p != nil && (p.Notified || p.PreNotified)
		if told || !open[d.ProblemID] && now.UnixNano()-d.At > int64(dropLag) {
			done = append(done, d)
		}
	}
	t.live.dropped = len(ds) - len(done)
	if len(done) == 0 {
		return nil
	}
	if !e.leader.IsLeader() {
		return errLostLeader
	}
	if err := e.pub.ClearEngineDropped(ctx, done); err != nil {
		return fmt.Errorf("düşen açılışlar silinemedi: %w", err)
	}
	return nil
}

func byPriority(a, b *pc.Problem) int {
	return cmp.Or(cmp.Compare(prioKey(a.Priority), prioKey(b.Priority)), cmp.Compare(a.StartNs, b.StartNs), strings.Compare(a.ID, b.ID))
}
