package winsvc

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"sync"
	"time"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/receiver"
	"go.uber.org/zap"

	"github.com/cilcenk/coremetry/hostagent/internal/collectorcfg"
	"github.com/cilcenk/coremetry/hostagent/internal/control"
)

// The metrics. The first is upstream's (windows_service receiver) with the
// display name added; the second exists only while a service is down.
const (
	metricStatus = "windows.service.status"
	metricDown   = "windows.service.down.time"
)

const (
	defaultInterval = time.Minute
	// repeatEvery — a state that did not change is sent this often only; a
	// change goes out with the next reading.
	repeatEvery = 5 * time.Minute
	// saveEvery — the file is written at once when a service fails or comes
	// back, and otherwise this often, so that "ran in the last week" stays true.
	saveEvery = time.Hour
)

// ReceiverConfig is what collectorcfg renders.
type ReceiverConfig struct {
	CollectionInterval time.Duration `mapstructure:"collection_interval"`
	File               string        `mapstructure:"file"` // see Memory
}

// Validate implements xconfmap.Validator.
func (c *ReceiverConfig) Validate() error {
	if c.File == "" || c.CollectionInterval < time.Second {
		return errors.New("file and a collection_interval of at least 1s are required")
	}
	return nil
}

type reader interface {
	Read() ([]Service, error)
	Close() error
}

// NewFactory — the receiver, a component of the built-in Collector.
func NewFactory() receiver.Factory {
	return newFactory(func() (reader, error) { return Open() })
}

func newFactory(open func() (reader, error)) receiver.Factory {
	return receiver.NewFactory(component.MustNewType(collectorcfg.ServicesReceiver),
		func() component.Config { return &ReceiverConfig{CollectionInterval: defaultInterval} },
		receiver.WithMetrics(func(_ context.Context, set receiver.Settings, cfg component.Config, next consumer.Metrics) (receiver.Metrics, error) {
			return &recv{cfg: *cfg.(*ReceiverConfig), log: set.Logger, next: next, open: open, now: time.Now, boot: bootTime, stop: func() {}}, nil
		}, component.StabilityLevelStable))
}

type sent struct {
	state uint32
	mode  string
	at    time.Time
}

type recv struct {
	cfg  ReceiverConfig
	log  *zap.Logger
	next consumer.Metrics
	open func() (reader, error)
	now  func() time.Time
	boot func() time.Time // when the server started

	src   reader
	stop  context.CancelFunc
	done  sync.WaitGroup
	mem   Memory
	saved time.Time
	sent  map[string]sent
	cut   int
}

// Start fails when the service control manager cannot be reached; embedcol.patient tries again.
func (r *recv) Start(ctx context.Context, _ component.Host) error {
	src, err := r.open()
	if err != nil {
		return err
	}
	r.src, r.mem, r.sent = src, loadMemory(r.cfg.File), map[string]sent{}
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
	all, err := r.src.Read()
	if err != nil {
		r.log.Warn("the Windows services could not be read", zap.Error(err))
		return
	}
	now := r.now()
	services, cut := Watched(all)
	if cut != r.cut {
		if r.cut = cut; cut > 0 {
			r.log.Warn("more services than are sent; those that failed are among the sent", zap.Int("left_out", cut), zap.Int("sent", len(services)))
		}
	}
	down, changed := r.mem.Note(services, now, r.boot())
	if changed || now.Sub(r.saved) >= saveEvery {
		if err := saveMemory(r.cfg.File, r.mem); err != nil {
			r.log.Warn("the note on the Windows services could not be written", zap.Error(err))
		} else {
			r.saved = now
		}
	}
	due := r.due(services, now)
	if len(due)+len(down) == 0 {
		return
	}
	if err := r.next.ConsumeMetrics(ctx, build(due, down, now)); err != nil {
		r.log.Warn("the state of the Windows services was not taken, it is sent again", zap.Error(err))
		return
	}
	for _, s := range due {
		r.sent[s.Name] = sent{s.State, s.StartupMode(), now}
	}
}

// due — new or changed since it was sent, or sent long enough ago.
func (r *recv) due(services []Service, now time.Time) (out []Service) {
	seen := make(map[string]bool, len(services))
	for _, s := range services {
		seen[s.Name] = true
		// Half an interval early rather than one late.
		if l, ok := r.sent[s.Name]; !ok || l.state != s.State || l.mode != s.StartupMode() || now.Sub(l.at)+r.cfg.CollectionInterval/2 >= repeatEvery {
			out = append(out, s)
		}
	}
	for name := range r.sent {
		if !seen[name] {
			delete(r.sent, name)
		}
	}
	return out
}

func build(services []Service, down []Down, now time.Time) pmetric.Metrics {
	md, ts := pmetric.NewMetrics(), pcommon.NewTimestampFromTime(now)
	sm := md.ResourceMetrics().AppendEmpty().ScopeMetrics().AppendEmpty()
	sm.Scope().SetName("coremetry-agent/services")
	gauge := func(name, desc, unit string) pmetric.NumberDataPointSlice {
		m := sm.Metrics().AppendEmpty()
		m.SetName(name)
		m.SetDescription(desc)
		m.SetUnit(unit)
		return m.SetEmptyGauge().DataPoints()
	}
	point := func(to pmetric.NumberDataPointSlice, s Service, v int64) pcommon.Map {
		p := to.AppendEmpty()
		p.SetTimestamp(ts)
		p.SetIntValue(v)
		a := p.Attributes()
		a.PutStr("name", s.Name)
		a.PutStr("display_name", s.Display)
		a.PutStr("startup_mode", s.StartupMode())
		return a
	}
	if len(services) > 0 {
		to := gauge(metricStatus, "State of the service: 1 stopped, 2 start pending, 3 stop pending, 4 running, 5 continue pending, 6 pause pending, 7 paused.", "{status}")
		for _, s := range services {
			point(to, s, int64(s.State))
		}
	}
	if len(down) > 0 {
		to := gauge(metricDown, "How long a service that starts with the server has been down because of an error.", "s")
		for _, d := range down {
			a := point(to, d.Service, int64(d.For/time.Second))
			a.PutStr("exit_code", strconv.FormatUint(uint64(d.ExitCode), 10))
			a.PutStr("ran_before", strconv.FormatBool(d.RanBefore))
		}
	}
	return md
}

// loadMemory — no file, or a damaged one, is an empty memory.
func loadMemory(path string) Memory {
	m := Memory{}
	if b, err := os.ReadFile(path); err != nil || json.Unmarshal(b, &m) != nil {
		return Memory{}
	}
	for name, p := range m {
		if p == nil {
			delete(m, name)
		}
	}
	return m
}

func saveMemory(path string, m Memory) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return control.WriteAtomic(path, b, 0o640)
}
