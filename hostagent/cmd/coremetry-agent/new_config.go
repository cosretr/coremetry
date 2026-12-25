package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
)

// NewConfig — the install flags that go into a config file that does not
// exist yet (operator 2026-12-25: install creates the folder and the file).
type NewConfig struct {
	Endpoint, Environment, ServiceName, CAFile string
}

func (n NewConfig) empty() bool { return n == NewConfig{} }

// errFillIn — a starter file was written; nothing is installed yet.
var errFillIn = errors.New("fill in the config file and run install again")

const starterConfig = `# coremetry-agent configuration. Fill in endpoint, then run "coremetry-agent install" again.
gateway:
  # address of the central Collector. gRPC: host:4317, HTTP: https://host:4318 with protocol: http
  endpoint: ""
  # protocol: grpc
  # ca_file: %s
environment: prep           # prep | prod | test
# service_name: orders-web  # default: this computer's name
`

// createConfig makes sure path exists. undo removes what this call created,
// for an install that fails afterwards.
func createConfig(path string, n NewConfig) (undo func(), err error) {
	undo = func() {}
	if _, err := os.Stat(path); err == nil {
		if !n.empty() {
			return undo, fmt.Errorf("%s already exists: change it there and run install without -endpoint, -env, -service-name and -ca-file", path)
		}
		return undo, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return undo, err
	}
	dir := filepath.Dir(path)
	ca := filepath.Join(dir, "ca.pem")
	if n.empty() {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return undo, err
		}
		if err := writeNew(path, []byte(fmt.Sprintf(starterConfig, ca))); err != nil {
			return undo, err
		}
		return undo, errFillIn
	}
	if n.Endpoint == "" || n.Environment == "" {
		return undo, errors.New("a new config file needs both -endpoint and -env")
	}
	gw := map[string]string{"endpoint": n.Endpoint}
	if strings.Contains(n.Endpoint, "://") {
		gw["protocol"] = config.ProtocolHTTP
	}
	var pem []byte
	if n.CAFile != "" {
		if pem, err = os.ReadFile(n.CAFile); err != nil {
			return undo, fmt.Errorf("-ca-file: %w", err)
		}
		gw["ca_file"] = ca
	}
	doc := struct {
		Gateway     map[string]string `yaml:"gateway"`
		Environment string            `yaml:"environment"`
		ServiceName string            `yaml:"service_name,omitempty"`
	}{gw, n.Environment, n.ServiceName}
	var b bytes.Buffer
	b.WriteString("# coremetry-agent configuration, written by \"coremetry-agent install\".\n")
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return undo, err
	}
	if _, err := config.Parse(b.Bytes(), dir); err != nil { // before anything is written
		return undo, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return undo, err
	}
	var made []string
	undo = func() {
		for _, f := range made {
			_ = os.Remove(f)
		}
	}
	if pem != nil && !samePath(n.CAFile, ca) {
		switch old, rerr := os.ReadFile(ca); {
		case rerr == nil && bytes.Equal(old, pem):
		case rerr == nil:
			return undo, fmt.Errorf("%s already exists and is a different certificate file", ca)
		default:
			if err := writeNew(ca, pem); err != nil {
				return undo, err
			}
			made = append(made, ca)
		}
	}
	if err := writeNew(path, b.Bytes()); err != nil {
		undo()
		return func() {}, err
	}
	made = append(made, path)
	return undo, nil
}

// writeNew never replaces a file.
func writeNew(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	return f.Close()
}
