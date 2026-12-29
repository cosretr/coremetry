package config

import (
	"errors"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
)

// ServiceTracing says which Windows services of this server are traced
// (package svctrace; Java and .NET Framework). Without the block none is, and there is no
// "all": every service is named. Coremetry can only take services away from
// this choice or rename them, never add one.
type ServiceTracing struct {
	Services     []string          `yaml:"services"`      // names as in "sc query", not the display names
	ServiceNames map[string]string `yaml:"service_names"` // service → service.name; optional
}

// UnmarshalYAML wants the names as text: an unquoted 2024 would come out changed.
func (t *ServiceTracing) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return errors.New("service_tracing: want services: [names]")
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		switch k.Value {
		case "services":
			if v.Kind != yaml.SequenceNode {
				return errors.New("service_tracing.services: want a list of service names")
			}
			for _, e := range v.Content {
				if e.Kind != yaml.ScalarNode || e.ShortTag() != "!!str" {
					return errors.New("service_tracing.services: every entry must be text; quote names like \"2024\"")
				}
				t.Services = append(t.Services, e.Value)
			}
		case "service_names":
			if err := v.Decode(&t.ServiceNames); err != nil {
				return err
			}
		default:
			return errors.New("service_tracing: unknown key " + k.Value)
		}
	}
	return nil
}

// Any — is any service chosen at all?
func (t *ServiceTracing) Any() bool { return t != nil && len(t.Services) > 0 }

// Selects — was this service chosen on this server?
func (t *ServiceTracing) Selects(service string) bool {
	if t != nil {
		for _, n := range t.Services {
			if iispool.Key(n) == iispool.Key(service) {
				return true
			}
		}
	}
	return false
}

// ServiceName — the name given to the service in this file, "" = none.
func (t *ServiceTracing) ServiceName(service string) string {
	if t != nil {
		for k, v := range t.ServiceNames {
			if iispool.Key(k) == iispool.Key(service) {
				return v
			}
		}
	}
	return ""
}

func (t *ServiceTracing) validate(add func(string, ...any)) {
	valid := func(n string) bool { return validPoolName(n) && !strings.ContainsAny(n, `/\*`) }
	seen := map[string]bool{}
	for _, n := range t.Services {
		switch k := iispool.Key(n); {
		case !valid(n):
			add("service_tracing.services: %q is not a service name", n)
		case seen[k]:
			add("service_tracing.services: %q is listed twice (case does not matter)", n)
		default:
			seen[k] = true
		}
	}
	seen = map[string]bool{}
	for n, v := range t.ServiceNames {
		k := iispool.Key(n)
		if !valid(n) {
			add("service_tracing.service_names: %q is not a service name", n)
		}
		if seen[k] {
			add("service_tracing.service_names: %q is listed twice (case does not matter)", n)
		}
		seen[k] = true
		if !ValidServiceName(v) {
			add("service_tracing.service_names.%s: %q (want [A-Za-z0-9._-], ≤128 chars, first one a letter or digit)", n, v)
		}
	}
}
