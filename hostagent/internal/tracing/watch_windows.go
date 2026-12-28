//go:build windows

package tracing

import (
	"context"
	"errors"
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	wevtapi          = windows.NewLazySystemDLL("wevtapi.dll")
	procEvtSubscribe = wevtapi.NewProc("EvtSubscribe")
	procEvtNext      = wevtapi.NewProc("EvtNext")
	procEvtRender    = wevtapi.NewProc("EvtRender")
	procEvtClose     = wevtapi.NewProc("EvtClose")
)

const (
	evtSubscribeToFutureEvents = 1
	evtRenderEventXML          = 1
)

// WatchCrashes subscribes to the System log: Windows wakes it up, nothing is
// polled and no tool is started.
func (s *server) WatchCrashes(ctx context.Context, seen func(Event)) error {
	return watchLog(ctx, "System", eventQuery("Microsoft-Windows-WAS", time.Unix(0, 0), evDisabled, evDied, evFatal), func(x string) {
		// One that cannot be read says nothing; the rounds see it too.
		if ev, err := parseEvent(x); err == nil && ev.ID != 0 {
			seen(ev)
		}
	})
}

// watchLog calls seen with the XML of every new entry of the log that fits the
// query.
func watchLog(ctx context.Context, channel, query string, seen func(string)) error {
	ch, err1 := windows.UTF16PtrFromString(channel)
	q, err2 := windows.UTF16PtrFromString(query)
	if err := errors.Join(err1, err2); err != nil {
		return err
	}
	signal, err := windows.CreateEvent(nil, 1, 1, nil)
	if err != nil {
		return fmt.Errorf("CreateEvent: %w", err)
	}
	defer func() { _ = windows.CloseHandle(signal) }()
	ended, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return fmt.Errorf("CreateEvent: %w", err)
	}
	told := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { _ = windows.SetEvent(ended); close(told) })
	defer func() {
		if !stop() {
			<-told // it uses the handle
		}
		_ = windows.CloseHandle(ended)
	}()
	sub, _, e := procEvtSubscribe.Call(0, uintptr(signal), uintptr(unsafe.Pointer(ch)), uintptr(unsafe.Pointer(q)), 0, 0, 0, evtSubscribeToFutureEvents)
	if sub == 0 {
		return fmt.Errorf("EvtSubscribe: %w", e)
	}
	defer evtClose(sub)
	for {
		if _, err := windows.WaitForMultipleObjects([]windows.Handle{ended, signal}, false, windows.INFINITE); err != nil {
			return fmt.Errorf("WaitForMultipleObjects: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		// Before reading: what comes in from here on sets it again.
		if err := windows.ResetEvent(signal); err != nil {
			return fmt.Errorf("ResetEvent: %w", err)
		}
		if err := drain(sub, seen); err != nil {
			return err
		}
	}
}

// drain reads what the subscription holds now.
func drain(sub uintptr, seen func(string)) error {
	for {
		var batch [16]uintptr
		var n uint32
		r, _, e := procEvtNext.Call(sub, uintptr(len(batch)), uintptr(unsafe.Pointer(&batch[0])), 0, 0, uintptr(unsafe.Pointer(&n)))
		if r == 0 {
			// ERROR_INVALID_OPERATION is what Windows says instead of "no more"
			// when it has said that already (seen on Windows Server 2022): the
			// last read took what this signal was for.
			if errors.Is(e, windows.ERROR_NO_MORE_ITEMS) || errors.Is(e, windows.ERROR_TIMEOUT) || errors.Is(e, windows.ERROR_INVALID_OPERATION) {
				return nil
			}
			return fmt.Errorf("EvtNext: %w", e)
		}
		for _, h := range batch[:n] {
			x, err := renderXML(h)
			evtClose(h)
			if err != nil {
				return err
			}
			seen(x)
		}
	}
}

func renderXML(event uintptr) (string, error) {
	buf := make([]uint16, 4096)
	for {
		var used, props uint32 // used in bytes
		r, _, e := procEvtRender.Call(0, event, evtRenderEventXML, uintptr(2*len(buf)), uintptr(unsafe.Pointer(&buf[0])),
			uintptr(unsafe.Pointer(&used)), uintptr(unsafe.Pointer(&props)))
		if r != 0 {
			return windows.UTF16ToString(buf), nil
		}
		if !errors.Is(e, windows.ERROR_INSUFFICIENT_BUFFER) || int(used) <= 2*len(buf) {
			return "", fmt.Errorf("EvtRender: %w", e)
		}
		buf = make([]uint16, used/2+1)
	}
}

func evtClose(h uintptr) { _, _, _ = procEvtClose.Call(h) }
