// Package intent is the agent's side of the remote configuration contract
// (docs/agent/opamp-server-design.md §S4 "Coremetry ajanı"): Coremetry never
// sends Collector YAML, only an allow-listed intent document in ordered
// layers. This package parses and merges them; it is pure. Export endpoint,
// proxy, CA and the OpAMP connection have no field here, so no intent can
// change them. One unknown key or wrong type rejects the whole set.
package intent

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
)

// ContentType of every layer body.
const ContentType = "application/vnd.coremetry.intent+yaml"

// Limits of the contract table.
const (
	MaxDocBytes     = 64 << 10
	maxChannels     = 32
	maxProcessKeys  = 500
	minIntervalSecs = 10
	maxIntervalSecs = 3600
)

// Switch values.
const (
	On   = "on"
	Off  = "off"
	Auto = "auto"
)

// Intent — merged layers. An empty string (or a false …Set / nil map)
// means "not given": the local configuration decides.
type Intent struct {
	Agent              string // on | off
	Instrumentation    string // auto | off
	CollectionInterval string // hostmetrics, windowsperfcounters, iis
	Receivers          Receivers
	Exclude            []string          // process_key; nil = not given
	ServiceNames       map[string]string // process_key → service.name
}

// Receivers — the receiver switches.
type Receivers struct {
	HostMetrics  string // on | off
	PerfCounters string // on | off
	IIS          string // on | off
	EventLogSet  bool   // EventLog was given ([] = no channel)
	EventLog     []string
}

// AgentOff — the intent asks for the Collector to be stopped.
func (in Intent) AgentOff() bool { return in.Agent == Off }

// Inactive names the accepted fields this agent version does not act on
// yet: only IIS application pools and Windows services are traced, no other
// processes.
func (in Intent) Inactive() []string {
	other := func(key string) bool { return strings.HasPrefix(key, "proc:") }
	var out []string
	if slices.ContainsFunc(in.Exclude, other) {
		out = append(out, "exclude (proc:)")
	}
	if slices.ContainsFunc(slices.Collect(maps.Keys(in.ServiceNames)), other) {
		out = append(out, "service_names (proc:)")
	}
	return out
}

// The process_key of an IIS application pool is iis:<name>, that of a Windows
// service svc:<name>.
const (
	poolPrefix = "iis:"
	svcPrefix  = "svc:"
)

// PoolOff — does Coremetry keep this application pool from being traced? An
// intent can only take pools away: "auto" does not choose any. Without the
// Collector (agent: off) nobody takes what a traced pool sends.
func (in Intent) PoolOff(pool string) bool { return in.off(poolPrefix, pool) }

// ServiceOff is PoolOff for a Windows service.
func (in Intent) ServiceOff(service string) bool { return in.off(svcPrefix, service) }

func (in Intent) off(prefix, name string) bool {
	if in.Instrumentation == Off || in.AgentOff() {
		return true
	}
	return slices.ContainsFunc(in.Exclude, func(k string) bool {
		k, ok := strings.CutPrefix(k, prefix)
		if !ok {
			return false
		}
		want, open := strings.CutSuffix(iispool.Key(k), "*")
		name := iispool.Key(name)
		return name == want || open && strings.HasPrefix(name, want)
	})
}

// Narrowed is in with all that next keeps from being traced as well; nothing
// else of next counts.
func (in Intent) Narrowed(next Intent) Intent {
	if next.Instrumentation == Off || next.AgentOff() {
		in.Instrumentation = Off
	}
	in.Exclude = slices.Concat(in.Exclude, next.Exclude)
	return in
}

// PoolServiceName — the service.name Coremetry gives the pool, "" = none.
// Of two keys that differ only in case the exact one wins, then the first.
func (in Intent) PoolServiceName(pool string) string { return in.nameOf(poolPrefix, pool) }

// ServiceServiceName is PoolServiceName for a Windows service.
func (in Intent) ServiceServiceName(service string) string { return in.nameOf(svcPrefix, service) }

func (in Intent) nameOf(prefix, name string) string {
	if v := in.ServiceNames[prefix+name]; v != "" {
		return v
	}
	for _, k := range slices.Sorted(maps.Keys(in.ServiceNames)) {
		if n, ok := strings.CutPrefix(k, prefix); ok && iispool.Key(n) == iispool.Key(name) {
			return in.ServiceNames[k]
		}
	}
	return ""
}

var (
	intervalRE    = regexp.MustCompile(`^([1-9][0-9]{0,3})(s|m|h)$`)
	channelRE     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._/()-]{0,254}$`)
	excludeRE     = regexp.MustCompile(`^(iis|svc|proc):[^*[:cntrl:]]{1,256}\*?$`)
	processKeyRE  = regexp.MustCompile(`^(iis|svc|proc):[^*[:cntrl:]]{1,256}$`)
	serviceNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
)

// Parse decodes one document strictly.
func Parse(body []byte) (Intent, error) {
	var in Intent
	if len(body) > MaxDocBytes {
		return in, fmt.Errorf("document is %d bytes (max %d)", len(body), MaxDocBytes)
	}
	if !utf8.Valid(body) {
		return in, errors.New("document is not UTF-8")
	}
	dec := yaml.NewDecoder(bytes.NewReader(body))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return in, errors.New("document is empty")
		}
		return in, err
	}
	var second yaml.Node
	if err := dec.Decode(&second); !errors.Is(err, io.EOF) {
		return in, errors.New("more than one YAML document")
	}
	if len(doc.Content) != 1 {
		return in, errors.New("document is empty")
	}
	n := 0
	err := eachField(doc.Content[0], "document", func(key string, v *yaml.Node) (err error) {
		n++
		switch key {
		case "agent":
			in.Agent, err = enum(v, key, On, Off)
		case "instrumentation":
			in.Instrumentation, err = enum(v, key, Auto, Off)
		case "collection_interval":
			in.CollectionInterval, err = interval(v, key)
		case "receivers":
			in.Receivers, err = receivers(v)
		case "exclude":
			in.Exclude, err = list(v, key, maxProcessKeys, excludeRE)
		case "service_names":
			in.ServiceNames, err = serviceNames(v)
		default:
			err = fmt.Errorf("unknown key %q", key)
		}
		return err
	})
	if err != nil {
		return Intent{}, err
	}
	if n == 0 {
		return Intent{}, errors.New("document has no field")
	}
	return in, nil
}

func receivers(v *yaml.Node) (Receivers, error) {
	var r Receivers
	err := eachField(v, "receivers", func(key string, v *yaml.Node) (err error) {
		path := "receivers." + key
		switch key {
		case "hostmetrics":
			r.HostMetrics, err = enum(v, path, On, Off)
		case "windowsperfcounters":
			r.PerfCounters, err = enum(v, path, On, Off)
		case "iis":
			r.IIS, err = enum(v, path, On, Off)
		case "windowseventlog":
			r.EventLogSet = true
			r.EventLog, err = list(v, path, maxChannels, channelRE)
			if err == nil {
				err = noRepeat(path, r.EventLog)
			}
		default:
			err = fmt.Errorf("unknown key %q", path)
		}
		return err
	})
	return r, err
}

func serviceNames(v *yaml.Node) (map[string]string, error) {
	out := map[string]string{}
	err := eachField(v, "service_names", func(key string, v *yaml.Node) error {
		if !processKeyRE.MatchString(key) {
			return fmt.Errorf("service_names: key %q is not a process_key (iis:|svc:|proc:, no *)", key)
		}
		s, err := text(v, "service_names."+key)
		if err != nil {
			return err
		}
		if !serviceNameRE.MatchString(s) {
			return fmt.Errorf("service_names.%s: %q is not a valid service.name", key, s)
		}
		out[key] = s
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(out) > maxProcessKeys {
		return nil, fmt.Errorf("service_names: %d entries (max %d)", len(out), maxProcessKeys)
	}
	return out, nil
}

// eachField walks a mapping; keys must be plain strings and unique.
func eachField(v *yaml.Node, path string, f func(string, *yaml.Node) error) error {
	if v.Kind != yaml.MappingNode || v.ShortTag() != "!!map" || v.Anchor != "" {
		return fmt.Errorf("%s: want a map", path)
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(v.Content); i += 2 {
		k, err := text(v.Content[i], path+" key")
		if err != nil {
			return err
		}
		if seen[k] {
			return fmt.Errorf("%s: duplicate key %q", path, k)
		}
		seen[k] = true
		if err := f(k, v.Content[i+1]); err != nil {
			return err
		}
	}
	return nil
}

// text — a string scalar; true, 1, null, dates, aliases and anchors are not.
func text(v *yaml.Node, path string) (string, error) {
	if v.Kind != yaml.ScalarNode || v.ShortTag() != "!!str" || v.Anchor != "" {
		return "", fmt.Errorf("%s: want text (no anchor, alias, number, bool or null)", path)
	}
	return v.Value, nil
}

func enum(v *yaml.Node, path string, allowed ...string) (string, error) {
	s, err := text(v, path)
	if err != nil {
		return "", err
	}
	for _, a := range allowed {
		if s == a {
			return s, nil
		}
	}
	return "", fmt.Errorf("%s: %q (want %s)", path, s, strings.Join(allowed, " or "))
}

func interval(v *yaml.Node, path string) (string, error) {
	s, err := text(v, path)
	if err != nil {
		return "", err
	}
	m := intervalRE.FindStringSubmatch(s)
	if m == nil {
		return "", fmt.Errorf("%s: %q (e.g. 30s, 1m)", path, s)
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	unit := map[string]time.Duration{"s": time.Second, "m": time.Minute, "h": time.Hour}[m[2]]
	if secs := int(time.Duration(n) * unit / time.Second); secs < minIntervalSecs || secs > maxIntervalSecs {
		return "", fmt.Errorf("%s: %q (10s to 1h)", path, s)
	}
	return s, nil
}

func list(v *yaml.Node, path string, limit int, re *regexp.Regexp) ([]string, error) {
	if v.Kind != yaml.SequenceNode || v.ShortTag() != "!!seq" || v.Anchor != "" {
		return nil, fmt.Errorf("%s: want a list", path)
	}
	if len(v.Content) > limit {
		return nil, fmt.Errorf("%s: %d entries (max %d)", path, len(v.Content), limit)
	}
	out := make([]string, 0, len(v.Content))
	for _, e := range v.Content {
		s, err := text(e, path)
		if err != nil {
			return nil, err
		}
		if !re.MatchString(s) {
			return nil, fmt.Errorf("%s: %q is not allowed", path, s)
		}
		out = append(out, s)
	}
	return out, nil
}

func noRepeat(path string, vals []string) error {
	seen := map[string]bool{}
	for _, s := range vals {
		k := strings.ToLower(s)
		if seen[k] {
			return fmt.Errorf("%s: %q is listed twice", path, s)
		}
		seen[k] = true
	}
	return nil
}

// merge — over wins field by field; maps deep, lists replaced.
func merge(base, over Intent) Intent {
	pick := func(dst *string, v string) {
		if v != "" {
			*dst = v
		}
	}
	pick(&base.Agent, over.Agent)
	pick(&base.Instrumentation, over.Instrumentation)
	pick(&base.CollectionInterval, over.CollectionInterval)
	pick(&base.Receivers.HostMetrics, over.Receivers.HostMetrics)
	pick(&base.Receivers.PerfCounters, over.Receivers.PerfCounters)
	pick(&base.Receivers.IIS, over.Receivers.IIS)
	if over.Receivers.EventLogSet {
		base.Receivers.EventLogSet, base.Receivers.EventLog = true, over.Receivers.EventLog
	}
	if over.Exclude != nil {
		base.Exclude = over.Exclude
	}
	if len(over.ServiceNames) > 0 {
		m := make(map[string]string, len(base.ServiceNames)+len(over.ServiceNames))
		for k, v := range base.ServiceNames {
			m[k] = v
		}
		for k, v := range over.ServiceNames {
			m[k] = v
		}
		base.ServiceNames = m
	}
	return base
}

// keyRE — NN-<scope>-<name>.yaml. The scope is not interpreted here: the
// agent only sorts (S4).
var keyRE = regexp.MustCompile(`^[0-9]{2}-[A-Za-z0-9][A-Za-z0-9._-]{0,250}\.yaml$`)

// ParseMap validates every layer, then merges them in key order.
func ParseMap(files map[string]File) (Intent, error) {
	if len(files) == 0 {
		return Intent{}, errors.New("empty config map (switching off is agent: off)")
	}
	var out Intent
	for _, k := range sortedKeys(files) {
		if !keyRE.MatchString(k) {
			return Intent{}, fmt.Errorf("config key %q (want NN-<scope>-<name>.yaml)", k)
		}
		f := files[k]
		if f.ContentType != ContentType {
			return Intent{}, fmt.Errorf("%s: content_type %q (want %s)", k, f.ContentType, ContentType)
		}
		in, err := Parse(f.Body)
		if err != nil {
			return Intent{}, fmt.Errorf("%s: %w", k, err)
		}
		out = merge(out, in)
	}
	return out, nil
}

func sortedKeys(files map[string]File) []string {
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
