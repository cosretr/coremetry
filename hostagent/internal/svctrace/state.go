package svctrace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/control"
	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
	"github.com/cilcenk/coremetry/hostagent/internal/platform"
)

// stateFile remembers what the agent wrote into the services and what was
// there before (state_dir: Administrators + SYSTEM only; variables of a
// service may hold its secrets).
const stateFile = "service-tracing.json"

// process — a PID alone is used again by Windows.
type process struct {
	PID     uint32    `json:"pid"`
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended,omitzero"` // seen by the agent; zero = not known
}

func (p *process) is(s Service) bool {
	return p != nil && s.PID == p.PID && s.Started.Equal(p.Started)
}

// record is what is known about one service.
type record struct {
	Name string `json:"name"`
	// Change is in the registry now; nil = nothing.
	Change *Change `json:"change,omitempty"`
	// Next is what was about to be written; still here at the next round =
	// the agent died in it. A Next without an Option takes everything back.
	Next    *Change   `json:"next,omitempty"`
	Written time.Time `json:"written,omitzero"`
	// AutoName — nobody chose the service.name.
	AutoName bool `json:"auto_name,omitempty"`
	// Old — the process of the service when the variables were written.
	Old *process `json:"old,omitempty"`
	// Proven — it has run well with them, see proofTime.
	Proven bool `json:"proven,omitempty"`
	// Halt — nothing is written until the service is selected again.
	Halt *Reason `json:"halt,omitempty"`
}

func (r *record) written() bool { return r != nil && r.Change != nil }

func (r *record) value(name string) string {
	if r.written() {
		for _, v := range r.Change.Vars {
			if v.Name == name {
				return v.Value
			}
		}
	}
	return ""
}

type records map[string]*record // by iispool.Key

func (rs records) at(name string) *record {
	k := iispool.Key(name)
	if rs[k] == nil {
		rs[k] = &record{Name: name}
	}
	return rs[k]
}

func (rs records) tidy() {
	maps.DeleteFunc(rs, func(_ string, r *record) bool { return r == nil || r.Change == nil && r.Next == nil && r.Halt == nil })
}

type saved struct {
	HostID   string  `json:"host_id,omitempty"`
	Machine  string  `json:"machine,omitempty"`
	Services records `json:"services"`
}

// load reads the state. A damaged file is put aside: what is ours is found in
// the registry itself (adopt). moved says so.
func load(dir, hostID, machine string) (s saved, moved, err error) {
	s = saved{HostID: hostID, Machine: machine, Services: records{}}
	file := filepath.Join(dir, stateFile)
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil, nil
	}
	if err != nil {
		return s, nil, err
	}
	var got saved
	if err := json.Unmarshal(b, &got); err != nil {
		if rerr := control.Replace(file, file+".damaged"); rerr != nil {
			return s, nil, fmt.Errorf("%s: %w; not put aside: %w", stateFile, err, rerr)
		}
		return s, fmt.Errorf("%s was damaged and is now %s.damaged: %w", stateFile, stateFile, err), nil
	}
	if got.Services != nil {
		s.Services = got.Services
	}
	s.Services.tidy()
	if !platform.SameHost(got.HostID, hostID) || !platform.SameHost(got.Machine, machine) {
		// A server made from an image of another one has its registry too: the
		// changes are real. What happened over there says nothing here.
		for _, r := range s.Services {
			r.Halt, r.Old, r.Proven = nil, nil, false
		}
	}
	return s, nil, nil
}

// save writes the state; without anything to remember there is no file.
func save(dir string, s saved) error {
	s.Services.tidy()
	file := filepath.Join(dir, stateFile)
	if len(s.Services) == 0 {
		if err := os.Remove(file); !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if old, err := os.ReadFile(file); err == nil && bytes.Equal(old, b) {
		return nil
	}
	return control.WriteAtomic(file, b, 0o600)
}

func gone() *Reason {
	return &Reason{Code: "elle-silindi", Text: "izleme ayarı servisten elle silinmiş; yeniden istenince yazılır"}
}

// settle makes the record match the registry: the registry wins. root holds
// the Java agents this program has put there, machine is the server's own
// JAVA_TOOL_OPTIONS.
func (r *record) settle(now Value, root, machine string, at time.Time) {
	if n := r.Next; n != nil { // the agent died around a write
		r.Next = nil
		switch {
		case n.Option == "" && now.equal(n.After):
			r.Change = nil // taken back
		case n.Option != "" && (r.Change == nil || !now.equal(r.Change.After)) && holds(now, n.Option):
			r.Change = n
		}
	}
	es, err := now.entries()
	if err != nil {
		return // somebody else's form; remove will say so
	}
	if r.Change == nil {
		if c := adopt(es, root, machine); c != nil {
			r.Change, r.Written, r.AutoName, r.Old, r.Proven = c, at, true, nil, false
		}
		return
	}
	if !holds(now, r.Change.Option) {
		// By hand, or from a backup. Somebody wanted it so: the rest goes.
		r.Halt = gone()
		if left, err := remove(now, *r.Change); err != nil || left.equal(now) {
			r.Change = nil
		}
	}
}

func holds(v Value, option string) bool {
	es, err := v.entries()
	if err != nil {
		return false
	}
	j, _ := find(es, varJava)
	return option != "" && strings.Contains(j, option)
}

// adopt makes a change out of what is ours without a record: the state file
// got lost, or the service was copied. nil = nothing of ours.
func adopt(es []string, root, machine string) *Change {
	j, _ := find(es, varJava)
	opt := ourOption(j, root)
	if opt == "" {
		return nil
	}
	rest, _ := without(j, opt)
	c := &Change{Option: opt, Own: rest != "" && rest != machine, Base: machine}
	if !c.Own {
		c.Base = rest
	}
	if v, _ := find(es, varResource); !strings.HasPrefix(v, serviceAttr) {
		return c // nothing else can be told from the service's own
	}
	for _, e := range es {
		n, v := split(e)
		switch {
		case n == varService, n == varResource,
			n == varEndpoint && strings.HasPrefix(v, "http://127.0.0.1:"),
			n == varProtocol && v == protocol, n == varLogs && v == "none":
			c.Vars = append(c.Vars, Var{n, v})
		}
	}
	return c
}
