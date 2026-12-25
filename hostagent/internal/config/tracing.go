package config

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
)

// Tracing says which IIS application pools of this server are traced
// (docs/agent/iis-tracing-plan.md). Without the block none is. Coremetry can
// only take pools away from this choice or rename them, never add one.
type Tracing struct {
	Pools        PoolChoice        `yaml:"iis_pools"`     // list of pool names, or: all
	ServiceNames map[string]string `yaml:"service_names"` // pool name → service.name; optional
}

// PoolChoice is a list of pool names, or every pool ("all", which includes
// the ones created later).
type PoolChoice struct {
	All   bool
	Names []string
}

const allPools = "all"

// UnmarshalYAML takes "all" or a list of text; nothing else.
func (p *PoolChoice) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode && n.Value == allPools {
		*p = PoolChoice{All: true}
		return nil
	}
	if n.Kind != yaml.SequenceNode {
		return errors.New("tracing.iis_pools: want a list of pool names, or: all")
	}
	*p = PoolChoice{Names: []string{}}
	for _, e := range n.Content {
		// An unquoted 2024 or true is not text: the name would come out changed.
		if e.Kind != yaml.ScalarNode || e.ShortTag() != "!!str" {
			return errors.New("tracing.iis_pools: every entry must be text; quote names like \"2024\"")
		}
		p.Names = append(p.Names, e.Value)
	}
	return nil
}

// MarshalYAML writes the form UnmarshalYAML reads.
func (p PoolChoice) MarshalYAML() (any, error) {
	if p.All {
		return allPools, nil
	}
	return append([]string{}, p.Names...), nil
}

// Selects — was this pool chosen on this server?
func (t *Tracing) Selects(pool string) bool {
	if t == nil {
		return false
	}
	for _, n := range t.Pools.Names {
		if iispool.Key(n) == iispool.Key(pool) {
			return true
		}
	}
	return t.Pools.All
}

// Any — is any pool chosen at all?
func (t *Tracing) Any() bool { return t != nil && (t.Pools.All || len(t.Pools.Names) > 0) }

// ServiceName — the name given to the pool in this file, "" = none.
func (t *Tracing) ServiceName(pool string) string {
	if t != nil {
		for k, v := range t.ServiceNames {
			if iispool.Key(k) == iispool.Key(pool) {
				return v
			}
		}
	}
	return ""
}

// serviceNameRE — the rule remote names follow too (package intent).
var serviceNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// ValidServiceName — may this be a pool's service.name?
func ValidServiceName(s string) bool { return serviceNameRE.MatchString(s) }

func validPoolName(s string) bool {
	return s != "" && utf8.RuneCountInString(s) <= 256 && strings.TrimSpace(s) == s && !strings.ContainsFunc(s, unicode.IsControl)
}

func (t *Tracing) validate(add func(string, ...any)) {
	seen := map[string]bool{}
	for _, n := range t.Pools.Names {
		switch k := iispool.Key(n); {
		case !validPoolName(n):
			add("tracing.iis_pools: %q is not a pool name", n)
		case seen[k]:
			add("tracing.iis_pools: %q is listed twice (case does not matter)", n)
		default:
			seen[k] = true
		}
	}
	seen = map[string]bool{}
	for n, v := range t.ServiceNames {
		k := iispool.Key(n)
		if !validPoolName(n) {
			add("tracing.service_names: %q is not a pool name", n)
		}
		if seen[k] {
			add("tracing.service_names: %q is listed twice (case does not matter)", n)
		}
		seen[k] = true
		if !ValidServiceName(v) {
			add("tracing.service_names.%s: %q (want [A-Za-z0-9._-], ≤128 chars, first one a letter or digit)", n, v)
		}
	}
}
