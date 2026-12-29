package tracing

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/control"
	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
	"github.com/cilcenk/coremetry/hostagent/internal/platform"
)

// stateFile remembers what the agent wrote into applicationHost.config and
// how to take it back (state_dir: Administrators + SYSTEM only; a pool's text
// may hold secrets of the application).
const stateFile = "iis-tracing.json"

// record is what is known about one pool.
type record struct {
	Pool string `json:"pool"`
	// Change is in the file now: the variables, or, once they are taken back,
	// only the recycle setting that goes last. nil = nothing.
	Change *iispool.Change `json:"change,omitempty"`
	// Written — time of the last write to the pool, or of a later one to
	// another pool, as long as IIS may not have read this one (rewritten).
	Written time.Time `json:"written,omitzero"`
	// Counting — crashes after it count, when that is not Written: a write
	// to another pool does not make this one's crashes undone. See counts.
	Counting time.Time `json:"counting,omitzero"`
	// Replaced — the pool had other variables of ours just before.
	Replaced bool `json:"replaced,omitempty"`
	// AutoName — nobody chose the service name; it stays what it was when
	// written, also when the pool gets a second site.
	AutoName bool `json:"auto_name,omitempty"`
	// Old — processes that ran when the variables were written.
	Old []uint32 `json:"old_pids,omitempty"`
	// Halt — nothing is written until the pool is selected again.
	Halt *Reason `json:"halt,omitempty"`
	// Unsaid — the variables are to go because of Halt, IIS refused that, and
	// the Windows event log has not heard of it.
	Unsaid bool `json:"unsaid,omitempty"`
	// Foreign — another tracing tool, seen in the pool's last process. A pool
	// that is idle now would hide it.
	Foreign string `json:"foreign,omitempty"`
	// Unsure — the pool has the recycle setting, and the books that knew
	// whether it is ours are lost. It stays, and TakeBackAll names it.
	Unsure bool `json:"unsure,omitempty"`
}

type records map[string]*record // by iispool.Key

// written — are the variables in the file?
func (r *record) written() bool { return r != nil && r.Change != nil && len(r.Change.Vars) > 0 }

// guarded — is the recycle setting in the file ours?
func (r *record) guarded() bool { return r != nil && r.Change != nil && r.Change.Keep }

// counts — the time after which a crash of the pool is held against tracing.
func (r *record) counts() time.Time {
	if r.Counting.IsZero() {
		return r.Written
	}
	return r.Counting
}

// wrote — the pool itself was written at t; its crashes count anew.
func (r *record) wrote(t time.Time) { r.Written, r.Counting = t, time.Time{} }

func (r *record) empty() bool {
	return r.Change == nil && r.Halt == nil && r.Foreign == "" && !r.Unsure
}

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

func (rs records) clone() records {
	out := make(records, len(rs))
	for k, r := range rs {
		c := *r
		out[k] = &c // Change, Halt and Old are replaced, never changed in place
	}
	return out
}

// at returns the pool's record, a new one when there is none.
func (rs records) at(pool string) *record {
	k := iispool.Key(pool)
	if rs[k] == nil {
		rs[k] = &record{Pool: pool}
	}
	return rs[k]
}

func (rs records) tidy() records {
	maps.DeleteFunc(rs, func(_ string, r *record) bool { return r.empty() })
	return rs
}

type saved struct {
	HostID  string  `json:"host_id,omitempty"`
	Machine string  `json:"machine,omitempty"`
	Pools   records `json:"pools"`
	// Next is the state after the write to applicationHost.config that was
	// about to happen. Still here at the next round = the agent died in it.
	Next records `json:"next,omitzero"`
	// Unread — time of the last write to applicationHost.config, until it is
	// clear that IIS has read it.
	Unread time.Time `json:"unread,omitzero"`
}

// rewritten — what IIS has not read counts as written at t: a process that
// started before has the old environment. The crashes of a pool written before
// others, that is in an earlier pass, go on counting from where they did; the
// zero time is for a write that IIS has missed, nobody had its variables.
func (s *saved) rewritten(t, others time.Time) {
	for _, rs := range []records{s.Pools, s.Next} {
		for _, r := range rs {
			if r.Change != nil && !r.Written.Before(s.Unread) {
				if r.Written.Before(others) {
					r.Counting = r.counts()
				}
				r.Written = t
			}
		}
	}
	s.Unread = t
}

// load reads the state. A damaged file is put aside: what is ours is found
// in applicationHost.config itself (adopt). moved says so.
func load(dir, hostID, machine string) (s saved, moved, err error) {
	file := filepath.Join(dir, stateFile)
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return saved{Pools: records{}}, nil, nil
	}
	if err != nil {
		return s, nil, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		if rerr := control.Replace(file, file+".damaged"); rerr != nil {
			return s, nil, fmt.Errorf("%s: %w; not put aside: %w", stateFile, err, rerr)
		}
		return saved{Pools: records{}}, fmt.Errorf("%s was damaged and is now %s.damaged: %w", stateFile, stateFile, err), nil
	}
	for _, rs := range []records{s.Pools, s.Next} {
		maps.DeleteFunc(rs, func(_ string, r *record) bool { return r == nil })
	}
	if s.Pools == nil {
		s.Pools = records{}
	}
	if !platform.SameHost(s.HostID, hostID) || !platform.SameHost(s.Machine, machine) {
		// A server made from an image of another one has its
		// applicationHost.config too, so the changes are real and stay on the
		// books. What happened to the pools over there says nothing here.
		s.Unread = time.Time{}
		for _, rs := range []records{s.Pools, s.Next} {
			for _, r := range rs {
				r.Halt, r.Foreign, r.Old = nil, "", nil
			}
		}
	}
	s.HostID, s.Machine = hostID, machine
	return s, nil, nil
}

// save writes the state; without anything to remember there is no file.
func save(dir string, s saved) error {
	if len(s.Pools) == 0 && s.Next == nil && s.Unread.IsZero() {
		if err := os.Remove(filepath.Join(dir, stateFile)); !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	file := filepath.Join(dir, stateFile)
	if old, err := os.ReadFile(file); err == nil && bytes.Equal(old, b) {
		return nil
	}
	return control.WriteAtomic(file, b, 0o600)
}

// haltGone — our variables left the file without us.
const haltGone = "elle-silindi"

func gone() *Reason {
	return &Reason{haltGone, "izleme değişkenleri havuzdan elle silinmiş; yeniden seçilince yazılır"}
}

// settleState makes the books match the file: the file wins. It covers an
// agent that died in the middle, a renamed or deleted pool, variables removed
// by hand, and ours without a record.
func settleState(src []byte, pools []iispool.Pool, s saved, now time.Time) records {
	byKey := map[string]*iispool.Pool{}
	for i := range pools {
		byKey[iispool.Key(pools[i].Name)] = &pools[i]
	}
	out := records{}
	for k := range s.Pools {
		out[k] = s.Pools[k]
	}
	if s.Next != nil {
		out = records{}
		for _, k := range append(slices.Collect(maps.Keys(s.Pools)), slices.Collect(maps.Keys(s.Next))...) {
			text := ""
			if p := byKey[k]; p != nil {
				text = iispool.Element(src, p.Name)
			}
			if r := happened(s.Pools[k], s.Next[k], byKey[k], text); r != nil {
				out[k] = r
			}
		}
	}
	out = out.clone()

	for k, r := range out {
		if byKey[k] != nil {
			continue
		}
		delete(out, k) // deleted: nothing of ours is left
		if attr := r.value(varResource); attr != "" {
			for i := range pools { // or renamed, and our entries went along
				if p := &pools[i]; env(*p, varResource) == attr && !out[iispool.Key(p.Name)].written() {
					c := *r.Change
					c.Pool, r.Change, r.Pool = p.Name, &c, p.Name
					out[iispool.Key(p.Name)] = r
					break
				}
			}
		}
	}
	for _, p := range pools {
		k := iispool.Key(p.Name)
		r := out[k]
		if r != nil && !p.KeepOnChange {
			r.Unsure = false // it is gone
		}
		switch {
		case r.written() && removed(r, p):
			// By hand, or from a backup, all of them or only the one that
			// switches the profiler on. Somebody wanted it so: the rest goes.
			r.Halt, r.Unsaid = gone(), false
			c := *r.Change
			switch c.Vars = matching(r, p); {
			case len(c.Vars) > 0:
				r.Change = &c
			case r.guarded() && p.KeepOnChange:
				r.Change = &iispool.Change{Pool: p.Name, Before: c.Before, Keep: true}
			default:
				r.Change = nil
			}
		case r != nil && r.Change != nil && !r.written() && !p.KeepOnChange:
			r.Change = nil
		case !r.written():
			if c := adopt(p); c != nil {
				a := out.at(p.Name)
				c.Keep = a.guarded()
				a.Unsure = p.KeepOnChange && !c.Keep
				a.Change, a.AutoName = c, true
				a.wrote(now)
				if !complete(c.Vars) {
					a.Halt = gone()
				} else if a.Halt != nil && a.Halt.Code == haltGone {
					a.Halt = nil
				}
			}
		}
	}
	return out.tidy()
}

// happened — which of the two states of a pool does the file show? old is
// from before the write that was interrupted, next from after it.
func happened(old, next *record, p *iispool.Pool, text string) *record {
	change := func(r *record) *iispool.Change {
		if r == nil {
			return nil
		}
		return r.Change
	}
	o, n := change(old), change(next)
	switch {
	case p == nil: // gone: whatever knows the variables finds a renamed one
		if next.written() {
			return next
		}
		return old
	case n != nil && n.After == text, n == nil && o != nil && o.Before == text:
		return next
	case o != nil && o.After == text, o == nil && n != nil && n.Before == text:
		return old
	}
	// Edited since, by somebody else.
	switch a, b := len(matching(old, *p)), len(matching(next, *p)); {
	case a > b:
		return old
	case b > a:
		return next
	case a > 0:
		if next.guarded() == p.KeepOnChange {
			return next
		}
		return old
	case old.written():
		return next
	}
	return old
}

func env(p iispool.Pool, name string) string {
	v, _ := lookup(p, name)
	return v
}

func lookup(p iispool.Pool, name string) (string, bool) {
	for k, v := range p.Env {
		if strings.EqualFold(k, name) {
			return v, true
		}
	}
	return "", false
}

// matching — those of our variables that the pool has as we wrote them.
func matching(r *record, p iispool.Pool) []iispool.Var {
	var out []iispool.Var
	if r.written() {
		for _, v := range r.Change.Vars {
			if env(p, v.Name) == v.Value {
				out = append(out, v)
			}
		}
	}
	return out
}

// removed — is one of our variables gone, or none as we wrote it? One with
// another value is somebody else's business: it is never overwritten.
func removed(r *record, p iispool.Pool) bool {
	return len(matching(r, p)) == 0 || slices.ContainsFunc(r.Change.Vars, func(v iispool.Var) bool {
		_, there := lookup(p, v.Name)
		return !there
	})
}

// adopt makes a change out of variables that are ours without a record: the
// state file got lost, or the pool was copied. nil = nothing of ours. Whose
// the recycle setting is cannot be told, so it stays (record.Unsure).
func adopt(p iispool.Pool) *iispool.Change {
	if !strings.EqualFold(env(p, varProfiler), profilerCLSID) || !strings.HasPrefix(env(p, varResource), poolAttr) {
		return nil
	}
	c := &iispool.Change{Pool: p.Name}
	for _, v := range variables("", "", "", 0) {
		got := env(p, v.Name)
		if got == "" || v.Name == varSQLText && got != sqlTextOn { // the latter is somebody else's
			continue
		}
		c.Vars = append(c.Vars, iispool.Var{Name: v.Name, Value: got})
	}
	return c
}

// complete — is none of our variables missing? Agents up to v0.10.2735 did not
// write varSQLText, and not every pool gets it.
func complete(vs []iispool.Var) bool {
	return !slices.ContainsFunc(variables("", "", "", 0), func(v iispool.Var) bool {
		return v.Name != varSQLText && !slices.ContainsFunc(vs, func(x iispool.Var) bool { return x.Name == v.Name })
	})
}
