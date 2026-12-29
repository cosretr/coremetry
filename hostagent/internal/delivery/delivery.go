// Package delivery answers one question the Collector itself does not: does
// the data arrive? The built-in Collector notes every answer of the central
// Collector in a small file (extension.go); the agent and "install" read it.
// The receivers that do not start (embedcol.patient) are noted there too.
package delivery

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/collectorcfg"
	"github.com/cilcenk/coremetry/hostagent/internal/control"
)

// Patience — failures shorter than this (a restart of the central Collector)
// are not a problem yet: the exporter tries again and keeps the data.
const Patience = 2 * time.Minute

// saveEvery bounds the writes while nothing changes.
const saveEvery = 30 * time.Second

// Record is the file.
type Record struct {
	Started time.Time `json:"started"`         // of the Collector process
	OK      time.Time `json:"ok,omitzero"`     // last request the central Collector accepted
	Since   time.Time `json:"since,omitzero"`  // first failure after OK; zero = delivering
	Error   string    `json:"error,omitempty"` // of the last failure

	// Receivers that do not run, and why; they are tried again.
	Receivers map[string]string `json:"receivers,omitempty"`

	// NoLogs — why the central Collector does not take the Windows events,
	// empty = nothing says it does not. Only with Config.LogsOptional: nobody
	// asked for logs then, so it is no failure and OK, Since, Error ignore it.
	NoLogs string `json:"no_logs,omitempty"`
}

// Path of the record under state_dir.
func Path(stateDir string) string { return filepath.Join(stateDir, collectorcfg.DeliveryFile) }

// Read returns the record; false = none (yet).
func Read(path string) (Record, bool) {
	var r Record
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &r) != nil || r.Started.IsZero() {
		return Record{}, false
	}
	return r, true
}

// Component is the record as an entry of the health report; Start is the
// process start, or the first failure while failing. The texts change
// only with the state, so an unchanged state is not sent again.
func (r Record) Component(now time.Time) control.Component {
	c := control.Component{Healthy: true, Status: control.DeliveryWaiting, Start: r.Started}
	if !r.OK.IsZero() {
		c.Status = control.DeliveryOK
	}
	if !r.Since.IsZero() && now.Sub(r.Since) >= Patience {
		c.Healthy, c.Status, c.LastError, c.Start = false, control.DeliveryFailing, r.Error, r.Since
	}
	return c
}

// Down is the receivers that do not run as an entry of the health report;
// false = all of them run.
func (r Record) Down() (control.Component, bool) {
	if len(r.Receivers) == 0 {
		return control.Component{}, false
	}
	ids := slices.Sorted(maps.Keys(r.Receivers))
	why := make([]string, len(ids))
	for i, id := range ids {
		why[i] = id + ": " + r.Receivers[id]
	}
	return control.Component{Status: control.ReceiversDown + strings.Join(ids, ", "), LastError: strings.Join(why, "; ")}, true
}

// Events is a refusal of the Windows events as an entry of the health report;
// false = none is known. Healthy: everything the server was set up for is
// sent, and an address that takes no logs is a choice made elsewhere.
func (r Record) Events() (control.Component, bool) {
	if r.NoLogs == "" {
		return control.Component{}, false
	}
	return control.Component{Healthy: true, Status: control.EventsRefused + r.NoLogs, Start: r.Started}, true
}

// recorder keeps the record of one Collector process.
type recorder struct {
	path string
	now  func() time.Time

	mu    sync.Mutex
	r     Record
	saved time.Time
}

func (d *recorder) start() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.r = Record{Started: d.now()}
	return d.save()
}

// note one answer; err nil = accepted.
func (d *recorder) note(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	changed := false
	if err == nil {
		changed = d.r.OK.IsZero() || !d.r.Since.IsZero()
		d.r.OK, d.r.Since, d.r.Error = now, time.Time{}, ""
	} else {
		if d.r.Since.IsZero() {
			d.r.Since, changed = now, true
		}
		if msg := err.Error(); msg != d.r.Error {
			d.r.Error, changed = msg, true
		}
	}
	if changed || now.Sub(d.saved) >= saveEvery {
		_ = d.save() // the next answer tries again
	}
}

// logs notes whether the Windows events are taken; "" = they are.
func (d *recorder) logs(why string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.r.NoLogs != why {
		d.r.NoLogs = why
		_ = d.save() // the next answer tries again
	}
}

// receiver — err nil = it runs.
func (d *recorder) receiver(id string, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	was, down := d.r.Receivers[id]
	switch {
	case err == nil && !down, err != nil && down && was == err.Error():
		return
	case err == nil:
		delete(d.r.Receivers, id)
	default:
		if d.r.Receivers == nil {
			d.r.Receivers = map[string]string{}
		}
		d.r.Receivers[id] = err.Error()
	}
	_ = d.save() // the next answer tries again
}

func (d *recorder) save() error {
	b, err := json.Marshal(d.r)
	if err == nil {
		err = control.WriteAtomic(d.path, b, 0o640)
	}
	if err == nil {
		d.saved = d.now()
	}
	return err
}
