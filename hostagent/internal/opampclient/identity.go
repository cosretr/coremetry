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
)

// uidFile — under state_dir; one UID per host installation (contract S1).
const uidFile = "opamp-instance-uid"

// Package and attribute names of the contract (S2, S6).
const (
	serviceName  = "coremetry-windows-agent"
	agentKind    = "windows-agent"
	pkgAgent     = "coremetry-windows-agent"
	pkgCollector = "otelcol"
)

// Host is what the agent knows about the machine it runs on.
type Host struct {
	Name          string // host.name, same value the Collector sends
	ID            string // host.id (MachineGuid)
	Machine       string // OS hostname, also when host_name overrides Name
	OSType        string
	OSDescription string
	Arch          string
}

// loadUID returns the persisted instance UID, or creates and stores a
// UUIDv7. Next to the UID the file names the machine it was created on: a
// server built from an image that already ran the agent gets its own UID,
// because Coremetry can tell two agents with one UID apart only when both
// are on WebSocket and reach the same pod. A UID that cannot be stored is
// still usable for this run; the error says so.
func loadUID(dir string, h Host) (uuid.UUID, error) {
	b, err := os.ReadFile(filepath.Join(dir, uidFile))
	if err == nil {
		f := strings.Split(strings.ReplaceAll(string(b), "\r", ""), "\n")
		f = append(f, "", "")
		if u, perr := uuid.Parse(strings.TrimSpace(f[0])); perr == nil && u != uuid.Nil && sameHost(f[1], h.ID) && sameHost(f[2], h.Machine) {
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
	return u, saveUID(dir, u, h)
}

// sameHost — unknown on either side is no evidence of a different machine.
func sameHost(stored, now string) bool {
	stored, now = strings.TrimSpace(stored), strings.TrimSpace(now)
	return stored == "" || now == "" || strings.EqualFold(stored, now)
}

func saveUID(dir string, u uuid.UUID, h Host) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("instance uid: %w", err)
	}
	p := filepath.Join(dir, uidFile)
	tmp := p + ".new"
	if err := os.WriteFile(tmp, []byte(u.String()+"\n"+h.ID+"\n"+h.Machine+"\n"), 0o600); err != nil {
		return fmt.Errorf("instance uid: %w", err)
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("instance uid: %w", err)
	}
	return nil
}

var semverRE = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+`)

// describe — SAF: the AgentDescription of contract S2.
func describe(uid uuid.UUID, version, env, fleet, collectorVersion string, h Host) *protobufs.AgentDescription {
	version = strings.TrimPrefix(version, "v")
	d := &protobufs.AgentDescription{
		IdentifyingAttributes: []*protobufs.KeyValue{
			kv("service.name", serviceName),
			kv("service.version", version),
			kv("service.instance.id", uid.String()),
		},
		NonIdentifyingAttributes: []*protobufs.KeyValue{
			kv("os.type", h.OSType),
			kv("os.description", h.OSDescription),
			kv("host.arch", h.Arch),
			kv("host.name", h.Name),
			kv("deployment.environment.name", env),
			kv("coremetry.agent.kind", agentKind),
		},
	}
	add := func(k, v string) {
		if v != "" {
			d.NonIdentifyingAttributes = append(d.NonIdentifyingAttributes, kv(k, v))
		}
	}
	add("host.id", h.ID)
	add("coremetry.fleet", fleet)
	if semverRE.MatchString(version) { // a "dev" build is not a package version (S6)
		add("coremetry.package."+pkgAgent+".version", version)
	}
	add("coremetry.package."+pkgCollector+".version", collectorVersion)
	return d
}

func kv(k, v string) *protobufs.KeyValue {
	return &protobufs.KeyValue{Key: k, Value: &protobufs.AnyValue{Value: &protobufs.AnyValue_StringValue{StringValue: v}}}
}
