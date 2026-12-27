// Package winsvc says which Windows services of this server run, stand still or
// ended with an error (operator 2026-12-28, docs/DECISIONS.md "Windows
// servislerinin durumu"). It only reads: the handles it opens cannot start,
// stop or change a service (see the access masks in read_windows.go).
//
// This file is the decisions and has no Windows calls.
package winsvc

import (
	"slices"
	"strings"
	"time"
)

// States as the service control manager numbers them; the values of the metric.
const (
	StateStopped = 1
	StateRunning = 4
)

// Exit codes that are no failure: a clean stop, and "not started since boot".
const (
	exitOK           = 0
	exitNeverStarted = 1077
)

// Start is how Windows starts the service.
type Start uint32

// The start types that matter here (winnt.h).
const (
	StartAuto     Start = 2
	StartManual   Start = 3
	StartDisabled Start = 4
)

// Config of a service: it changes seldom and is read far less often than the state.
type Config struct {
	Start Start
	// Trigger — Windows starts it on an event, and it usually stops by itself.
	Trigger bool
	// Windows — the program is in the Windows folder: part of the system.
	Windows bool
}

// Service is one reading.
type Service struct {
	Name, Display string
	State         uint32
	ExitCode      uint32
	Config        Config
}

// shouldRun — Windows starts it with the server and keeps it.
func (s Service) shouldRun() bool { return s.Config.Start == StartAuto && !s.Config.Trigger }

// saysError — Windows kept an error. It does so for a crash, an error of the
// service's own and a dependency that failed, but NOT for a start that timed out
// or found no program: that looks like a clean stop (exit code 0; measured,
// TestWindowsServiceExitCodes). Memory.Note covers what is missing here.
func (s Service) saysError() bool { return s.ExitCode != exitOK && s.ExitCode != exitNeverStarted }

// Failed — it should run, and it ended or did not start with an error. A stop
// without one is somebody's decision, or the service's own.
func (s Service) Failed() bool { return s.shouldRun() && s.State == StateStopped && s.saysError() }

// watched — of the 200 or so services of a server: every one that should run,
// and of the others only what is not part of Windows. Windows' own manual and
// trigger-started services come and go all day and say nothing.
func (s Service) watched() bool {
	return s.Config.Start != StartDisabled && (s.shouldRun() || !s.Config.Windows)
}

// StartupMode — the value upstream's windows_service receiver uses.
func (s Service) StartupMode() string {
	if s.Config.Start == StartAuto {
		return "auto_start"
	}
	return "demand_start"
}

// maxServices bounds the series of one server; those that failed go first.
const maxServices = 300

// Watched picks what is sent, in the order of the names; cut = how many did not fit.
func Watched(all []Service) (out []Service, cut int) {
	for _, s := range all {
		if s.watched() {
			out = append(out, s)
		}
	}
	byName := func(a, b Service) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) }
	slices.SortFunc(out, byName)
	if cut = len(out) - maxServices; cut <= 0 {
		return out, 0
	}
	slices.SortStableFunc(out, func(a, b Service) int {
		switch {
		case a.Failed() == b.Failed():
			return 0
		case a.Failed():
			return -1
		}
		return 1
	})
	out = out[:maxServices]
	slices.SortFunc(out, byName)
	return out, cut
}

// steadyAfter — a service that ran this long without a break is one that is
// meant to stay up. An updater that runs for a minute and stops never is.
const steadyAfter = 10 * time.Minute

// steadyFor — how long that is remembered, across restarts of the server.
const steadyFor = 7 * 24 * time.Hour

// bootGrace — Windows starts some services minutes after the others.
const bootGrace = 10 * time.Minute

// Memory is what one reading does not tell: did the service use to run, and
// since when has it failed. Kept in a file, as a service that does not come up
// after a restart of the server is the case that matters most.
type Memory map[string]*Past

// Past of one service. Times are Unix seconds, 0 = not.
type Past struct {
	Steady int64  `json:"steady,omitempty"` // last seen running after steadyAfter
	Failed int64  `json:"failed,omitempty"` // first seen failed
	Ran    int64  `json:"ran,omitempty"`    // last seen running
	Code   uint32 `json:"code,omitempty"`   // the last error Windows kept since Failed
	since  int64  // running without a break; not saved: the time between two Collectors is not known
}

// Down — a service that should run and does not, because of an error.
type Down struct {
	Service
	For       time.Duration
	RanBefore bool // it ran steadily in the week before: something changed
}

// didNotComeUp — it ran steadily before the server started and was never seen
// running since. Not for Windows' own services: some of them run for a while
// and end by themselves.
func (p *Past) didNotComeUp(s Service, now, boot time.Time) bool {
	return s.shouldRun() && !s.Config.Windows && s.State == StateStopped &&
		p.Steady != 0 && now.Unix()-p.Steady <= int64(steadyFor/time.Second) &&
		!boot.IsZero() && p.Ran < boot.Unix() && now.Sub(boot) >= bootGrace
}

// Note takes one reading of the watched services and returns the failed ones.
// A service that failed stays failed until it runs: a further start that fails
// can leave no error. boot = when the server started, zero = not known.
// changed = the file is worth writing now, not only once in a while.
func (m Memory) Note(services []Service, now, boot time.Time) (down []Down, changed bool) {
	t, seen := now.Unix(), map[string]bool{}
	for _, s := range services {
		seen[s.Name] = true
		p := m[s.Name]
		if p == nil {
			p = &Past{}
			m[s.Name] = p
		}
		if s.State == StateRunning {
			changed = changed || p.Ran < boot.Unix()
			p.Ran = t
			if p.since == 0 || p.since > t {
				p.since = t
			}
			if t-p.since >= int64(steadyAfter/time.Second) {
				changed = changed || p.Steady == 0
				p.Steady = t
			}
		} else {
			p.since = 0
		}
		still := p.Failed != 0 && s.shouldRun() && s.State < StateRunning
		if !still && !s.Failed() && !p.didNotComeUp(s, now, boot) {
			changed = changed || p.Failed != 0
			p.Failed, p.Code = 0, 0
			continue
		}
		if s.saysError() {
			changed = changed || p.Code != s.ExitCode
			p.Code = s.ExitCode
		} else if p.Code != 0 {
			s.ExitCode = p.Code
		}
		if p.Failed == 0 || p.Failed > t {
			p.Failed, changed = t, true
		}
		down = append(down, Down{Service: s, For: time.Duration(t-p.Failed) * time.Second,
			RanBefore: p.Steady != 0 && p.Failed-p.Steady <= int64(steadyFor/time.Second)})
	}
	for name, p := range m {
		if !seen[name] || p.since == 0 && p.Failed == 0 && (p.Steady == 0 || t-p.Steady > int64(steadyFor/time.Second)) {
			changed = changed || p.Steady != 0 || p.Failed != 0
			delete(m, name)
		}
	}
	return down, changed
}

// inWindows — is the program of the service in the Windows folder? path is the
// command line as the service control manager has it.
func inWindows(path, windir string) bool {
	p := strings.ToLower(strings.TrimLeft(path, `" `))
	p = strings.TrimPrefix(p, `\??\`)
	for _, dir := range []string{`%systemroot%`, `%windir%`, `\systemroot`, strings.ToLower(strings.TrimRight(windir, `\`))} {
		if dir != "" && strings.HasPrefix(p, dir+`\`) {
			return true
		}
	}
	return false
}
