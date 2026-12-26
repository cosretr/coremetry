// Package setup is "coremetry-agent install" with a package from Coremetry
// (Settings → Agents → Sunucu ekle): the folder the ZIP was unpacked to holds
// everything, so the command takes no arguments. It installs, or upgrades the
// agent that is there; before it changes anything it proves that the server
// reaches both addresses. Its output is Turkish: it is read by the person at
// the server (operator 2026-12-25).
package setup

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/opampclient"
)

// The files next to the executable. Coremetry writes them
// (internal/opamp/agentpkg); testdata/ is the contract both sides test.
const (
	PackageFile = "coremetry-package.yaml"
	TokenFile   = "opamp-token"
	CAFile      = "ca.pem" // optional
	format      = 1
)

// Package is PackageFile.
type Package struct {
	Format      int       `yaml:"format"`
	Expires     time.Time `yaml:"expires"`
	Environment string    `yaml:"environment"`
	Fleet       string    `yaml:"fleet"`
	Gateway     struct {
		Endpoint       string   `yaml:"endpoint"`
		Protocol       string   `yaml:"protocol"`
		AllowedDomains []string `yaml:"allowed_domains"`
		Proxy          string   `yaml:"proxy"`
		NoProxy        string   `yaml:"no_proxy"`
	} `yaml:"gateway"`
	Coremetry struct {
		Endpoint string `yaml:"endpoint"`
	} `yaml:"coremetry"`

	dir   string
	token string
	ca    []byte
}

// Present — was the command started from an unpacked package?
func Present(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, PackageFile))
	return err == nil
}

// Load reads the package in dir.
func Load(dir string) (*Package, error) {
	b, err := os.ReadFile(filepath.Join(dir, PackageFile))
	if err != nil {
		return nil, err
	}
	p := Package{dir: dir}
	// The number first: a later format may have keys this version rejects.
	var v struct {
		Format int `yaml:"format"`
	}
	if err := yaml.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("%s okunamadı: %w", PackageFile, err)
	}
	if v.Format != format {
		return nil, errors.New("paket, bu coremetry-agent.exe ile gelmemiş; ZIP'i yeni bir klasöre açın")
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("%s okunamadı: %w", PackageFile, err)
	}
	if p.Expires.IsZero() {
		return nil, fmt.Errorf("%s eksik: expires", PackageFile)
	}
	if p.token, err = opampclient.ReadToken(filepath.Join(dir, TokenFile)); err != nil {
		return nil, fmt.Errorf("%s okunamadı; ZIP'in tamamını açtığınızdan emin olun", TokenFile)
	}
	if p.ca, err = os.ReadFile(filepath.Join(dir, CAFile)); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("%s okunamadı: %w", CAFile, err)
	}
	return &p, nil
}

// Label — "prep / web".
func (p *Package) Label() string {
	if p.Fleet == "" {
		return p.Environment
	}
	return p.Environment + " / " + p.Fleet
}

type m = map[string]any

// agentYAML is the configuration file for an install into dir; the
// certificate and the token stand next to it.
func (p *Package) agentYAML(dir string) ([]byte, error) {
	gw := m{"endpoint": p.Gateway.Endpoint, "protocol": p.Gateway.Protocol}
	if len(p.Gateway.AllowedDomains) > 0 {
		gw["allowed_domains"] = p.Gateway.AllowedDomains
	}
	if len(p.ca) > 0 {
		gw["ca_file"] = filepath.Join(dir, CAFile)
	}
	if p.Gateway.Proxy != "" {
		gw["proxy"] = p.Gateway.Proxy
	}
	if p.Gateway.NoProxy != "" {
		gw["no_proxy"] = p.Gateway.NoProxy
	}
	b, err := yaml.Marshal(m{"environment": p.Environment, "gateway": gw, "opamp": p.opamp(dir)})
	if err != nil {
		return nil, err
	}
	return append([]byte("# Written by \"coremetry-agent install\" from a Coremetry package.\n"), b...), nil
}

func (p *Package) opamp(dir string) m {
	o := m{"endpoint": p.Coremetry.Endpoint, "token_file": filepath.Join(dir, TokenFile)}
	if p.Fleet != "" {
		o["fleet"] = p.Fleet
	}
	if len(p.ca) > 0 {
		o["ca_file"] = filepath.Join(dir, CAFile)
	}
	return o
}

// config is the configuration the package gives when its files are in dir.
func (p *Package) config(dir string) (*config.Config, error) {
	b, err := p.agentYAML(dir)
	if err != nil {
		return nil, err
	}
	return config.Parse(b, dir)
}
