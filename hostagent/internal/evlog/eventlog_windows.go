//go:build windows

package evlog

import "golang.org/x/sys/windows/svc/eventlog"

type winSink struct{ l *eventlog.Log }

// OpenSink opens the Application log under Source. The source must have
// been registered (Install); if it is not, Windows still writes the entry
// with a "description not found" note, so failure here is not fatal.
func OpenSink() (Sink, error) {
	l, err := eventlog.Open(Source)
	if err != nil {
		return nil, err
	}
	return winSink{l: l}, nil
}

func (w winSink) Info(id uint32, msg string) error { return w.l.Info(id, msg) }
func (w winSink) Warning(id uint32, msg string) error {
	return w.l.Warning(id, msg)
}
func (w winSink) Error(id uint32, msg string) error { return w.l.Error(id, msg) }
func (w winSink) Close() error                      { return w.l.Close() }

// Install registers Source in the Application log (admin, install time).
func Install() error {
	return eventlog.InstallAsEventCreate(Source, eventlog.Error|eventlog.Warning|eventlog.Info)
}

// Remove unregisters Source.
func Remove() error { return eventlog.Remove(Source) }
