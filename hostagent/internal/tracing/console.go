package tracing

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
)

// This file holds what only a person at the console may start.

// Left is a pool that could not be brought back to what it was.
type Left struct {
	Pool   string
	Reason string
	// Restart — the variables are gone; only the recycle setting stays, until
	// the pool has restarted and TakeBackAll runs again.
	Restart bool
	// Variables — not even they are gone: the pool is still set up for tracing.
	Variables bool
	// Hand — the variables are gone; the recycle setting may be the
	// operator's own, so only the operator can remove it.
	Hand bool
}

// TakeBackAll undoes everything in applicationHost.config, without
// restarting a pool: a running process keeps sending until its own next
// restart. It needs no agent.yaml. Stop the agent service first, or its next
// round writes the pools that are still selected again.
//
// The variables go at once. The setting that keeps IIS from recycling the
// pools may go only when a pool has no process or has restarted since, and
// guardHold has passed. For pools that lack only the time, waiting is told
// until when, then TakeBackAll sleeps and removes it; with waiting nil it
// does not sleep. What stays is in left, and in the state file: a later
// TakeBackAll goes on from there.
func (e *Engine) TakeBackAll(ctx context.Context, waiting func(until time.Time, pools []string)) (done []string, left []Left, err error) {
	seen := map[string]bool{}
	var patience time.Time // for pools that are restarting right now
	for {
		var b back
		err := e.o.System.Locked(ctx, func() (err error) {
			for range 3 {
				if b, err = e.takeBack(ctx); !errors.Is(err, ErrChanged) {
					return err
				}
			}
			return err
		})
		for _, p := range b.done {
			if !seen[p] {
				seen[p] = true
				done = append(done, p)
			}
		}
		switch {
		case errors.Is(err, ErrNoIIS), errors.Is(err, ErrUnsupported):
			return done, nil, nil
		case err != nil:
			return done, b.left, err
		}
		if b.restarting && waiting != nil {
			now := e.o.Now()
			if patience.IsZero() {
				patience = now.Add(overlapWait)
			}
			if now.Before(patience) && e.o.Sleep(ctx, 3*time.Second) == nil {
				continue
			}
		}
		if len(b.soon) == 0 {
			return done, b.left, nil
		}
		if waiting != nil {
			waiting(b.until, b.soon)
			if err = e.o.Sleep(ctx, b.until.Sub(e.o.Now())); err == nil {
				continue
			}
		}
		for _, p := range b.soon {
			b.left = append(b.left, Left{Pool: p, Reason: "izleme geri alındı; disallowRotationOnConfigChange=\"true\" ayarı birkaç dakika daha durmalı"})
		}
		return done, b.left, err
	}
}

// unsure — see record.Unsure.
var unsure = Reason{"koruma-kimin", "izleme geri alındı; havuzda disallowRotationOnConfigChange=\"true\" ayarı duruyor. Ajanın kaydı kaybolduğu için kimin yazdığı bilinmiyor: siz yazmadıysanız IIS'ten kaldırın, yoksa havuz ayar değişikliklerinde kendiliğinden yeniden başlamaz"}

// back is one pass of TakeBackAll.
type back struct {
	done  []string
	left  []Left
	soon  []string // these lack only the time
	until time.Time
	// restarting — in one of left the new process runs already and the old one
	// has not ended yet.
	restarting bool
}

// overlapWait — IIS starts the new process of a pool first and then gives the
// old one 90 seconds (shutdownTimeLimit) to end.
const overlapWait = 100 * time.Second

func (e *Engine) takeBack(ctx context.Context) (b back, err error) {
	s, err := e.scene(ctx, nil, false)
	if err != nil {
		return b, err
	}
	if s.done() {
		for _, r := range s.w.records {
			if r.Change != nil {
				b.left = append(b.left, Left{Pool: r.Pool, Reason: s.rep.Server.Text, Variables: r.written()})
			}
		}
		if b.left == nil && !e.used() {
			return b, nil
		}
		return b, errors.New(s.rep.Server.Text)
	}
	var ds []decision
	for _, p := range s.pools {
		r := s.w.records[iispool.Key(p.Name)]
		d := decision{pool: p}
		switch {
		case r.written():
			d.step = takeBack
		case s.w.releasable(r, of(s.w.workers, p.Name)):
			d.step = release
		}
		if d.step != leave {
			ds = append(ds, d)
		}
	}
	out, next, failed := s.w.apply(s.src, ds)
	if err := e.write(ctx, s, out, next, ds); err != nil {
		return back{}, err
	}
	// The write took a while: the old process of a pool that was just
	// restarted is gone by now.
	if ws, err := e.o.System.Workers(); err == nil && !s.w.hidden {
		s.w.workers = ws
	}
	for _, d := range ds {
		if why, bad := failed[iispool.Key(d.pool.Name)]; bad {
			b.left = append(b.left, Left{Pool: d.pool.Name, Reason: why.Text, Variables: s.w.records[iispool.Key(d.pool.Name)].written()})
		} else {
			b.done = append(b.done, d.pool.Name)
		}
	}
	for _, p := range s.pools {
		k := iispool.Key(p.Name)
		r := next[k]
		_, bad := failed[k]
		if !bad && r != nil && r.Unsure && !r.written() {
			b.left = append(b.left, Left{Pool: p.Name, Reason: unsure.Text, Hand: true})
		}
		if bad || !r.guarded() || r.written() {
			continue
		}
		then := s.w
		then.now = r.Written.Add(guardHold)
		if then.releasable(r, of(s.w.workers, p.Name)) {
			b.soon = append(b.soon, p.Name)
			if then.now.After(b.until) {
				b.until = then.now
			}
			continue
		}
		l := Left{Pool: p.Name, Restart: true, Reason: "izleme geri alındı; disallowRotationOnConfigChange=\"true\" ayarı havuz yeniden başlayana kadar duruyor"}
		switch {
		case s.w.unread:
			l.Restart, l.Reason = false, "izleme geri alındı; IIS'in bunu okuduğu doğrulanamadığı için disallowRotationOnConfigChange=\"true\" ayarı duruyor"
		case s.w.hidden:
			l.Restart, l.Reason = false, "izleme geri alındı; havuzun süreçleri okunamadığı için disallowRotationOnConfigChange=\"true\" ayarı duruyor"
		}
		if l.Restart && slices.ContainsFunc(of(s.w.workers, p.Name), func(x Worker) bool { return fresh(x, r.Written) }) {
			b.restarting = true
		}
		b.left = append(b.left, l)
	}
	return b, nil
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// ErrNotNeeded — the pool has nothing to restart for.
var ErrNotNeeded = errors.New("yeniden başlatma gerekmiyor")

const (
	// recycleWait — how long Recycle waits for the new process of a pool.
	recycleWait = 60 * time.Second
	// proofWait — and then for the instrumentation in it. It comes with the
	// first request, so a quiet pool cannot show it.
	proofWait = 20 * time.Second
)

// Recycle restarts the given pools one after the other so that tracing
// starts, or ends, now. Only a person may ask for it; the agent itself never
// does. It takes only pools with PoolStatus.Restart, and only after IIS has
// read the last change; if that is not sure it restarts nothing and returns
// an error. each hears the outcome per pool: an error (ErrNotNeeded, or what
// went wrong), or the state after the restart as its modules show it. Waiting
// then means that nobody has called the application yet.
func (e *Engine) Recycle(ctx context.Context, pools []string, each func(PoolStatus, error)) error {
	err := e.o.System.Locked(ctx, func() error {
		s, err := e.scene(ctx, nil, false)
		switch {
		case err != nil:
			return err
		case s.done():
			return errors.New(s.rep.Server.Text)
		case s.w.unread:
			return errors.New("IIS'in son ayar değişikliğini okuduğu doğrulanamadı; hiçbir havuz yeniden başlatılmadı")
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, name := range pools {
		rep, err := e.Look(ctx)
		if err != nil {
			return err
		}
		p, ok := rep.Pool(name)
		switch {
		case !ok:
			each(PoolStatus{Name: name}, iispool.ErrNoPool)
			continue
		case !p.Restart || p.Run == Stopped:
			each(p, ErrNotNeeded)
			continue
		case rep.Unread: // written meanwhile, by the service
			return errors.New("ayar az önce yeniden yazıldı; kalan havuzlar yeniden başlatılmadı")
		}
		if err := e.o.Sleep(ctx, p.WrittenAt.Add(settle).Sub(e.o.Now())); err != nil {
			return err
		}
		if err := e.o.System.RecyclePool(ctx, p.Name); err != nil {
			each(p, err)
			continue
		}
		p, err = e.renewed(ctx, p)
		each(p, err)
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	return nil
}

// renewed waits until the processes of the pool are new ones, or gone, and
// then for what they show.
func (e *Engine) renewed(ctx context.Context, p PoolStatus) (PoolStatus, error) {
	var since time.Time // the new process is there
	for end := e.o.Now().Add(recycleWait); ; {
		ws, err := e.o.System.Workers()
		if err != nil {
			return p, err
		}
		ws = of(ws, p.Name)
		p.Workers = len(ws)
		now := e.o.Now()
		if len(ws) == 0 || restarted(ws, p.WrittenAt) {
			if since.IsZero() {
				since = now
			}
			p.Restart = false
			if p.State, p.Reason = NotTraced, (Reason{}); !p.Written {
				return p, nil
			}
			p.State, p.Reason = evidence(ws, p.WrittenAt, true, now)
			if p.State == Active || !now.Before(since.Add(proofWait)) {
				return p, nil
			}
		} else if !now.Before(end) {
			return p, fmt.Errorf("eski süreç %s sonra hâlâ çalışıyor", recycleWait)
		}
		if err := e.o.Sleep(ctx, time.Second); err != nil {
			return p, err
		}
	}
}
