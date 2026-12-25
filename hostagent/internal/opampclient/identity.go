package opampclient

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/open-telemetry/opamp-go/protobufs"

	"github.com/cilcenk/coremetry/hostagent/internal/control"
	"github.com/cilcenk/coremetry/hostagent/internal/platform"
)

// uidFile — under state_dir; one UID per host installation (contract S1).
// Name and format are published (v0.10.2698): an upgraded host keeps its UID.
const uidFile = "opamp-instance-uid"

// Package and attribute names of the contract (S2, S6).
const (
	serviceName  = "coremetry-windows-agent"
	agentKind    = "windows-agent"
	pkgAgent     = "coremetry-windows-agent"
	pkgCollector = "otelcol"
)

// Identity is what S2 asks for, apart from the instance UID.
type Identity struct {
	Version          string // agent version
	Environment      string
	Fleet            string // optional
	HostName         string // same value the Collector sends
	HostID           string // Windows: MachineGuid
	Machine          string // OS hostname, also when host_name overrides HostName; not sent
	OSType           string
	OSDescription    string
	Arch             string
	CollectorVersion string // "" = not known
}

// loadUID returns the persisted instance UID, or creates and stores a
// UUIDv7. Next to the UID the file names the machine it was created on: a
// server built from an image that already ran the agent gets its own UID,
// because Coremetry can tell two agents with one UID apart only when both
// are connected at the same time. A UID that cannot be stored is still
// usable for this run; the error says so.
func loadUID(dir string, id Identity) (uuid.UUID, error) {
	b, err := os.ReadFile(filepath.Join(dir, uidFile))
	if err == nil {
		f := strings.Split(strings.ReplaceAll(string(b), "\r", ""), "\n")
		f = append(f, "", "")
		if u, perr := uuid.Parse(strings.TrimSpace(f[0])); perr == nil && u != uuid.Nil &&
			platform.SameHost(f[1], id.HostID) && platform.SameHost(f[2], id.Machine) {
			return u, nil
		}
	}
	u, gerr := uuid.NewV7()
	if gerr != nil {
		return uuid.Nil, gerr
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		// Unreadable is not "missing": do not replace a UID we cannot see.
		return u, fmt.Errorf("instance uid: %w", err)
	}
	return u, saveUID(dir, u, id)
}

func saveUID(dir string, u uuid.UUID, id Identity) error {
	b := []byte(u.String() + "\n" + id.HostID + "\n" + id.Machine + "\n")
	if err := control.WriteAtomic(filepath.Join(dir, uidFile), b, 0o600); err != nil {
		return fmt.Errorf("instance uid: %w", err)
	}
	return nil
}

var semverRE = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+`)

// describe — SAF: the AgentDescription of contract S2.
func describe(uid uuid.UUID, id Identity) *protobufs.AgentDescription {
	version := strings.TrimPrefix(id.Version, "v")
	d := &protobufs.AgentDescription{
		IdentifyingAttributes: []*protobufs.KeyValue{
			kv("service.name", serviceName),
			kv("service.version", version),
			kv("service.instance.id", uid.String()),
		},
		NonIdentifyingAttributes: []*protobufs.KeyValue{
			kv("os.type", id.OSType),
			kv("os.description", id.OSDescription),
			kv("host.arch", id.Arch),
			kv("host.name", id.HostName),
			kv("deployment.environment.name", id.Environment),
			kv("coremetry.agent.kind", agentKind),
		},
	}
	add := func(k, v string) {
		if v != "" {
			d.NonIdentifyingAttributes = append(d.NonIdentifyingAttributes, kv(k, v))
		}
	}
	add("host.id", id.HostID)
	add("coremetry.fleet", id.Fleet)
	if semverRE.MatchString(version) { // a "dev" build is not a package version (S6)
		add("coremetry.package."+pkgAgent+".version", version)
	}
	add("coremetry.package."+pkgCollector+".version", id.CollectorVersion)
	return d
}

func kv(k, v string) *protobufs.KeyValue {
	return &protobufs.KeyValue{Key: k, Value: &protobufs.AnyValue{Value: &protobufs.AnyValue_StringValue{StringValue: v}}}
}
