package opampclient

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/google/uuid"
	"github.com/open-telemetry/opamp-go/protobufs"

	"github.com/cilcenk/coremetry/hostagent/internal/control"
)

// uidFile — S1: the instance UID lives in the agent's state dir.
const uidFile = "instance_uid"

// loadUID returns the stored UID or creates a UUIDv7. A UID that cannot be
// stored is still usable for this run; the error says so.
func loadUID(dir string) (uuid.UUID, error) {
	p := filepath.Join(dir, uidFile)
	b, err := os.ReadFile(p)
	if err == nil {
		if u, perr := uuid.Parse(strings.TrimSpace(string(b))); perr == nil && u != uuid.Nil {
			return u, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		u, uerr := uuid.NewV7()
		return u, errors.Join(err, uerr)
	}
	u, err := uuid.NewV7()
	if err != nil {
		return u, err
	}
	return u, saveUID(dir, u)
}

func saveUID(dir string, u uuid.UUID) error {
	return control.WriteAtomic(filepath.Join(dir, uidFile), []byte(u.String()+"\n"), 0o600)
}

// S2 constants of the "Coremetry ajanı" class.
const (
	ServiceName = "coremetry-windows-agent"
	AgentKind   = "windows-agent"

	PackageAgent     = "coremetry-windows-agent" // S6
	PackageCollector = "otelcol"                 // S6
)

// Identity is what S2 asks for, apart from the instance UID.
type Identity struct {
	Version       string // agent version, no "v"
	Environment   string
	Fleet         string // optional
	HostName      string
	HostID        string // Windows: MachineGuid
	OSDescription string
	Packages      map[string]string // S6 name → version
}

// describe builds the AgentDescription. Empty values are left out: the
// server lists a missing required attribute, an empty one hides it.
func describe(uid uuid.UUID, id Identity) *protobufs.AgentDescription {
	kv := func(k, v string) *protobufs.KeyValue {
		return &protobufs.KeyValue{Key: k, Value: &protobufs.AnyValue{Value: &protobufs.AnyValue_StringValue{StringValue: v}}}
	}
	d := &protobufs.AgentDescription{IdentifyingAttributes: []*protobufs.KeyValue{
		kv("service.name", ServiceName),
		kv("service.version", id.Version),
		kv("service.instance.id", uid.String()),
	}}
	add := func(k, v string) {
		if v != "" {
			d.NonIdentifyingAttributes = append(d.NonIdentifyingAttributes, kv(k, v))
		}
	}
	add("os.type", runtime.GOOS)
	add("os.description", id.OSDescription)
	add("host.arch", runtime.GOARCH)
	add("host.name", id.HostName)
	add("host.id", id.HostID)
	add("deployment.environment.name", id.Environment)
	add("coremetry.agent.kind", AgentKind)
	add("coremetry.fleet", id.Fleet)
	for _, name := range []string{PackageAgent, PackageCollector} { // fixed order: equal content, equal message
		add("coremetry.package."+name+".version", id.Packages[name])
	}
	return d
}
