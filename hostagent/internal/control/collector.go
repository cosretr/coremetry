package control

import (
	"context"
	"io"
	"log"
	"strings"
	"sync"

	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
	"github.com/cilcenk/coremetry/hostagent/internal/supervisor"
)

// supervised is one generation: its own supervisor, so exits and backoff of
// an earlier configuration do not count against this one.
type supervised struct {
	sup    *supervisor.Supervisor
	cancel context.CancelFunc
	done   chan struct{}
	tail   *tailWriter
}

// StartSupervised runs spec in the background until Stop.
func StartSupervised(spec supervisor.Spec, logger *log.Logger, events *evlog.Log) Collector {
	c := &supervised{done: make(chan struct{}), tail: &tailWriter{w: spec.Output}}
	spec.Output = c.tail
	c.sup = supervisor.New(spec, logger, events)
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	go func() {
		defer close(c.done)
		_ = c.sup.Run(ctx)
	}()
	return c
}

func (c *supervised) Status() supervisor.Status { return c.sup.Status() }
func (c *supervised) Stop()                     { c.cancel(); <-c.done }
func (c *supervised) Tail() string              { return c.tail.String() }

// tailWriter passes the output on and remembers its end.
type tailWriter struct {
	w   io.Writer
	mu  sync.Mutex
	buf []byte
}

const tailBytes = 800

func (t *tailWriter) Write(p []byte) (int, error) {
	t.mu.Lock()
	t.buf = append(t.buf, p...)
	if n := len(t.buf) - tailBytes; n > 0 {
		t.buf = append(t.buf[:0], t.buf[n:]...)
	}
	t.mu.Unlock()
	if t.w == nil {
		return len(p), nil
	}
	return t.w.Write(p)
}

func (t *tailWriter) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(strings.ToValidUTF8(string(t.buf), ""))
}
