package app

import (
	"bytes"
	"context"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/collectorcfg"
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

// eventsOf — does the central Collector refuse the Windows events?
func eventsOf(cfg *config.Config) func() (control.Component, bool) {
	if !cfg.Collector.Embedded() {
		return nil
	}
	path := delivery.Path(cfg.StateDir)
	return func() (control.Component, bool) {
		r, _ := delivery.Read(path)
		return r.Events()
	}
}

// DescribeEvents — are the selected Windows events (receivers.events) sent? For
// the check command, in one sentence; "" with a separately installed Collector,
// which does not read them. The rendered config decides, because Coremetry can
// change what the file says; before the first start there is only the file.
func DescribeEvents(cfg *config.Config) string {
	if !cfg.Collector.Embedded() {
		return ""
	}
	on, whole := cfg.Receivers.Events == config.EventsOn, cfg.Receivers.Logs == config.LogsOn
	if b, err := os.ReadFile(filepath.Join(cfg.StateDir, CollectorConfigName)); err == nil {
		on = bytes.Contains(b, []byte(collectorcfg.EventsReceiver+":"))
		whole = !on && bytes.Contains(b, []byte("windowseventlog/"))
	}
	r, _ := delivery.Read(delivery.Path(cfg.StateDir))
	switch why := r.Receivers[collectorcfg.EventsReceiver]; {
	case whole:
		return "olay günlükleri bütün olarak gönderiliyor, ayrıca seçilmiyor."
	case !on:
		return "kapalı."
	case why != "":
		return "okunamıyor, ajan yeniden dener. Diğer veriler gidiyor. Neden: " + why
	case r.NoLogs != "":
		return "gönderilemiyor, merkezi Collector log kabul etmiyor. Diğer veriler bundan etkilenmez. Cevap: " + r.NoLogs
	}
	return "açık."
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
	told, noLogs := map[string]string{}, ""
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
		if r.NoLogs != noLogs && r.NoLogs != "" { // agent.log only: nothing is broken on this server
			logger.Printf("the central Collector does not take logs, so the Windows events are not sent; everything else is: %s", r.NoLogs)
		} else if r.NoLogs != noLogs {
			logger.Printf("the central Collector takes the Windows events now")
		}
		noLogs = r.NoLogs
	}
}
