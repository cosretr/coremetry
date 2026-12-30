package netconn

import (
	"context"
	"errors"
	"sync"
	"time"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/receiver"
	"go.uber.org/zap"

	"github.com/cilcenk/coremetry/hostagent/internal/collectorcfg"
)

// The metrics. The second exists only while a limit is reached.
const (
	metricConnections = "host.process.connections"
	metricLeftOut     = "host.process.connections.left_out"
)

const (
	defaultInterval = time.Minute
	// repeatEvery — a target that is known is sent this often, with the largest
	// count since the last time; a new one goes out with the reading that finds it.
	repeatEvery = 5 * time.Minute
	// logEvery — one line with what a reading costs and finds.
	logEvery = time.Hour
)

// ReceiverConfig is what collectorcfg renders.
type ReceiverConfig struct {
	CollectionInterval time.Duration `mapstructure:"collection_interval"`
}

// Validate implements xconfmap.Validator.
func (c *ReceiverConfig) Validate() error {
	if c.CollectionInterval < time.Minute {
		return errors.New("a collection_interval of at least 1m is required")
	}
	return nil
}

type reader interface {
	Read() (Reading, error)
	Close() error
}

// NewFactory — the receiver, a component of the built-in Collector.
func NewFactory() receiver.Factory {
	return newFactory(func() (reader, error) { return Open() })
}

func newFactory(open func() (reader, error)) receiver.Factory {
	return receiver.NewFactory(component.MustNewType(collectorcfg.ConnectionsReceiver),
		func() component.Config { return &ReceiverConfig{CollectionInterval: defaultInterval} },
		receiver.WithMetrics(func(_ context.Context, set receiver.Settings, cfg component.Config, next consumer.Metrics) (receiver.Metrics, error) {
			return &recv{cfg: *cfg.(*ReceiverConfig), log: set.Logger, next: next, open: open, now: time.Now, book: book{}, stop: func() {}}, nil
		}, component.StabilityLevelStable))
}

type recv struct {
	cfg  ReceiverConfig
	log  *zap.Logger
	next consumer.Metrics
	open func() (reader, error)
	now  func() time.Time

	src     reader
	in      accepted // of the last reading
	stop    context.CancelFunc
	done    sync.WaitGroup
	book    book
	told    left   // the left_out sent last
	missing string // the last Reading.Missing
	logged  time.Time
	since   tally // since logged
}

// tally is what the hourly line says about all readings since the last one: a
// limit that was reached between two lines must not go unseen.
type tally struct {
	slowest time.Duration
	targets int             // the most in one reading
	left    left            // the most in one reading, each number by itself
	fresh   map[Target]bool // sent for the first time, or again after their place was given away
}

// Start fails when the table cannot be asked for; embedcol.patient tries again.
func (r *recv) Start(ctx context.Context, _ component.Host) error {
	src, err := r.open()
	if err != nil {
		return err
	}
	r.src = src
	ctx, r.stop = context.WithCancel(context.WithoutCancel(ctx)) // ctx is the one of the start
	r.done.Go(func() {
		t := time.NewTicker(r.cfg.CollectionInterval)
		defer t.Stop()
		for {
			r.tick(ctx)
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	})
	return nil
}

// Shutdown implements component.Component.
func (r *recv) Shutdown(context.Context) error {
	r.stop()
	r.done.Wait()
	if r.src == nil {
		return nil
	}
	src := r.src
	r.src = nil
	return src.Close()
}

func (r *recv) tick(ctx context.Context) {
	start := r.now()
	got, err := r.src.Read()
	if err != nil {
		r.log.Warn("the connections could not be read", zap.Error(err))
		return
	}
	missing := ""
	if got.Missing != nil {
		missing = got.Missing.Error()
	}
	if missing != r.missing {
		if r.missing = missing; missing != "" {
			r.log.Warn("a part of the connections could not be read, the rest is sent", zap.Error(got.Missing))
		}
	}
	var targets map[Target]int64
	targets, r.in = fold(got, r.in)
	now := r.now()
	l := r.book.note(targets, now)
	due := r.book.due(now, r.cfg.CollectionInterval/2)
	r.report(len(got.Conns), len(targets), l, due, now, now.Sub(start))

	md := r.build(due, l, now)
	if md.MetricCount() == 0 {
		return
	}
	if err := r.next.ConsumeMetrics(ctx, md); err != nil {
		r.log.Warn("the connections were not taken, they are sent again", zap.Error(err))
		return
	}
	r.book.done(due, now)
	r.told = l
}

// report writes numbers only: no address and no name goes into the log.
func (r *recv) report(rows, targets int, l left, due []Target, now time.Time, took time.Duration) {
	s := &r.since
	s.slowest, s.targets = max(s.slowest, took), max(s.targets, targets)
	s.left = left{out: max(s.left.out, l.out), in: max(s.left.in, l.in), idle: max(s.left.idle, l.idle)}
	for _, t := range due {
		if r.book[t].sent.IsZero() {
			if s.fresh == nil {
				s.fresh = map[Target]bool{}
			}
			s.fresh[t] = true
		}
	}
	if !r.logged.IsZero() && now.Sub(r.logged) < logEvery {
		return
	}
	r.log.Info("connections read", zap.Int("rows", rows), zap.Int("targets", s.targets), zap.Int("series", len(r.book)),
		zap.Int("new_series", len(s.fresh)), zap.Int("left_out_out", s.left.out), zap.Int("left_out_in", s.left.in), zap.Int("left_out_idle", s.left.idle),
		zap.Int64("read_ms", took.Milliseconds()), zap.Int64("slowest_read_ms", s.slowest.Milliseconds()))
	r.logged, r.since = now, tally{}
}

func (r *recv) build(due []Target, l left, now time.Time) pmetric.Metrics {
	md, ts := pmetric.NewMetrics(), pcommon.NewTimestampFromTime(now)
	sm := md.ResourceMetrics().AppendEmpty().ScopeMetrics().AppendEmpty()
	sm.Scope().SetName("coremetry-agent/connections")
	gauge := func(name, desc, unit string) pmetric.NumberDataPointSlice {
		m := sm.Metrics().AppendEmpty()
		m.SetName(name)
		m.SetDescription(desc)
		m.SetUnit(unit)
		return m.SetEmptyGauge().DataPoints()
	}
	point := func(to pmetric.NumberDataPointSlice, direction string, v int64) pcommon.Map {
		p := to.AppendEmpty()
		p.SetTimestamp(ts)
		p.SetIntValue(v)
		p.Attributes().PutStr("direction", direction)
		return p.Attributes()
	}
	if len(due) > 0 {
		to := gauge(metricConnections, "Most TCP connections at one time since the last point, by process and peer.", "{connections}")
		for _, t := range due {
			a := point(to, t.direction(), r.book[t].max)
			a.PutStr("process", t.Process)
			a.PutStr("peer", t.peer())
			a.PutStr("port", t.port())
		}
	}
	// While a limit is reached, and once more when it is not any longer.
	var to pmetric.NumberDataPointSlice
	first := true
	for _, d := range []struct {
		in        bool
		now, told int
	}{{false, l.out, r.told.out}, {true, l.in + l.idle, r.told.in + r.told.idle}} {
		if d.now == 0 && d.told == 0 {
			continue
		}
		if first {
			to, first = gauge(metricLeftOut, "Targets that are not sent because the server has reached its limit.", "{targets}"), false
		}
		point(to, Target{In: d.in}.direction(), int64(d.now))
	}
	return md
}
