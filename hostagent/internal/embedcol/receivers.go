package embedcol

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/receiver"
	"go.uber.org/zap"

	"github.com/cilcenk/coremetry/hostagent/internal/collectorcfg"
)

// A receiver that does not start ends the whole Collector: with port 4317 or
// 4318 taken by another program, or one IIS counter missing, a server sent
// nothing at all, host metrics included. patient keeps that to the receiver
// itself: the others run, it is tried again until it starts, and the delivery
// extension notes what does not run for the agent's log and health report.
//
// Of the event log only the selected events (receivers.events), which nobody
// asked for. Its channels can come from Coremetry, and a Collector that ends is
// how a channel that cannot be opened is refused and the settings before it put
// back (internal/control).

// Between the attempts: this long at first (the port of a Collector that was
// just killed), then twice as long each time.
const (
	receiverRetryFirst = 2 * time.Second
	receiverRetryMax   = time.Minute
)

func patient(up receiver.Factory) receiver.Factory {
	return patientEvery(up, receiverRetryFirst, func(component.ID) bool { return true })
}

func patientEvents(up receiver.Factory) receiver.Factory {
	return patientEvery(up, receiverRetryFirst, isEvents)
}

// isEvents — by name: the type has two spellings (see the alias below).
func isEvents(id component.ID) bool {
	_, name, _ := strings.Cut(collectorcfg.EventsReceiver, "/")
	return id.Name() == name
}

func patientEvery(up receiver.Factory, first time.Duration, which func(component.ID) bool) receiver.Factory {
	// One config is one receiver, whatever the number of pipelines it feeds:
	// otlp opens its ports once for metrics, logs and traces.
	var mu sync.Mutex
	shared := map[component.Config]*patientReceiver{}
	add := func(set receiver.Settings, cfg component.Config, create func(context.Context) (component.Component, error)) (component.Component, error) {
		c, err := create(context.Background()) // a bad config still fails "validate"
		if err != nil {
			return nil, err
		}
		if !which(set.ID) {
			return c, nil
		}
		mu.Lock()
		defer mu.Unlock()
		r := shared[cfg]
		if r == nil {
			r = &patientReceiver{id: set.ID.String(), log: set.Logger, first: first, stop: func() {}, forget: func() {
				mu.Lock()
				defer mu.Unlock()
				delete(shared, cfg)
			}}
			shared[cfg] = r
		}
		r.create, r.parts = append(r.create, create), append(r.parts, c)
		return r, nil
	}
	f := receiver.NewFactory(up.Type(), up.CreateDefaultConfig,
		receiver.WithTraces(func(_ context.Context, set receiver.Settings, cfg component.Config, next consumer.Traces) (receiver.Traces, error) {
			return add(set, cfg, func(ctx context.Context) (component.Component, error) { return up.CreateTraces(ctx, set, cfg, next) })
		}, up.TracesStability()),
		receiver.WithMetrics(func(_ context.Context, set receiver.Settings, cfg component.Config, next consumer.Metrics) (receiver.Metrics, error) {
			return add(set, cfg, func(ctx context.Context) (component.Component, error) { return up.CreateMetrics(ctx, set, cfg, next) })
		}, up.MetricsStability()),
		receiver.WithLogs(func(_ context.Context, set receiver.Settings, cfg component.Config, next consumer.Logs) (receiver.Logs, error) {
			return add(set, cfg, func(ctx context.Context) (component.Component, error) { return up.CreateLogs(ctx, set, cfg, next) })
		}, up.LogsStability()))
	// The rendered config has some receivers under their older name.
	type aliased interface {
		DeprecatedAlias() component.Type
		SetDeprecatedAlias(component.Type)
	}
	if from, ok := up.(aliased); ok {
		f.(aliased).SetDeprecatedAlias(from.DeprecatedAlias())
	}
	return f
}

type patientReceiver struct {
	id     string
	log    *zap.Logger
	first  time.Duration
	create []func(context.Context) (component.Component, error) // one per pipeline
	forget func()
	last   string // the reason logged last

	startOnce, stopOnce sync.Once
	stop                context.CancelFunc
	retries             sync.WaitGroup
	parts               []component.Component // of the attempt that runs; none between two
}

// Start never fails, see above.
func (r *patientReceiver) Start(ctx context.Context, host component.Host) error {
	r.startOnce.Do(func() {
		err := r.start(ctx, host)
		if err == nil {
			return
		}
		r.failed(host, err)
		// ctx is the one of the start: not for the attempts after it.
		ctx, r.stop = context.WithCancel(context.WithoutCancel(ctx))
		r.retries.Go(func() { r.retry(ctx, host) })
	})
	return nil
}

func (r *patientReceiver) start(ctx context.Context, host component.Host) error {
	for _, p := range r.parts {
		if err := p.Start(ctx, host); err != nil {
			// It is not started a second time, a new one is.
			return errors.Join(err, r.shutdown(context.WithoutCancel(ctx)))
		}
	}
	return nil
}

func (r *patientReceiver) shutdown(ctx context.Context) error {
	var errs []error
	for _, p := range r.parts {
		errs = append(errs, p.Shutdown(ctx))
	}
	r.parts = nil
	return errors.Join(errs...)
}

func (r *patientReceiver) retry(ctx context.Context, host component.Host) {
	for wait := r.first; ; wait = min(2*wait, receiverRetryMax) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		err := r.again(ctx, host)
		if err == nil {
			note(host, r.id, nil)
			r.log.Info("receiver runs now")
			return
		}
		r.failed(host, err)
	}
}

func (r *patientReceiver) again(ctx context.Context, host component.Host) error {
	for _, create := range r.create {
		c, err := create(ctx)
		if err != nil {
			return errors.Join(err, r.shutdown(context.WithoutCancel(ctx)))
		}
		r.parts = append(r.parts, c)
	}
	return r.start(ctx, host)
}

func (r *patientReceiver) failed(host component.Host, err error) {
	note(host, r.id, err)
	if why := err.Error(); why != r.last { // it can go on for as long as the server runs
		r.last = why
		r.log.Warn("receiver does not start: it is tried again, the others run", zap.Error(err))
	}
}

func (r *patientReceiver) Shutdown(ctx context.Context) (err error) {
	r.stopOnce.Do(func() {
		r.stop()
		r.retries.Wait()
		err = r.shutdown(ctx)
		r.forget()
	})
	return err
}

// note tells the delivery extension; without one there is only the log.
func note(host component.Host, id string, err error) {
	for _, e := range host.GetExtensions() {
		if n, ok := e.(interface{ NoteReceiver(string, error) }); ok {
			n.NoteReceiver(id, err)
		}
	}
}
