package app

import (
	"context"
	"log"
	"maps"
	"slices"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/control"
	"github.com/cilcenk/coremetry/hostagent/internal/delivery"
	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
)

// receiversOf — the receivers of the built-in Collector that do not run, for
// the health report; a separately installed one notes none.
func receiversOf(cfg *config.Config) func() (control.Component, bool) {
	if !cfg.Collector.Embedded() {
		return nil
	}
	path := delivery.Path(cfg.StateDir)
	return func() (control.Component, bool) {
		r, _ := delivery.Read(path)
		return r.Down()
	}
}

// receiversTick — how often watchReceivers looks.
const receiversTick = 10 * time.Second

// watchReceivers writes to agent.log and the Event Log when a receiver of the
// built-in Collector does not run, and when it does again. The Collector goes
// on without it, so nothing else on this server would say so.
func watchReceivers(ctx context.Context, cfg *config.Config, logger *log.Logger, events *evlog.Log, every time.Duration) {
	if !cfg.Collector.Embedded() {
		return
	}
	path, begun := delivery.Path(cfg.StateDir), time.Now()
	told := map[string]string{}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		r, ok := delivery.Read(path)
		// Not the note of an earlier Collector, nor of one that has only just
		// started and does not know yet.
		if !ok || r.Started.Before(begun) || time.Since(r.Started) < every {
			continue
		}
		for _, id := range slices.Sorted(maps.Keys(r.Receivers)) {
			if why := r.Receivers[id]; told[id] != why {
				told[id] = why
				logger.Printf("warning: receiver %s does not run, its data is missing; it is tried again: %s", id, why)
				events.Warning("receiver-"+id, evlog.IDWarning, "coremetry-agent: the receiver "+id+
					" does not run, its data is missing. The other data is sent. It is tried again until it runs.\r\n"+why)
			}
		}
		for _, id := range slices.Sorted(maps.Keys(told)) {
			if _, down := r.Receivers[id]; !down {
				delete(told, id)
				logger.Printf("receiver %s runs again", id)
			}
		}
	}
}
