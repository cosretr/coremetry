// Package javaauto brings the OpenTelemetry Java agent to the server: it
// carries the upstream release inside coremetry-agent (build tag javaauto) and
// puts the file next to it. It changes no application and no setting.
package javaauto

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/cilcenk/coremetry/hostagent/internal/hardening"
)

// The one release this agent carries. Keep in step with
// scripts/fetch-java-auto.sh (TestFetchScript).
const (
	Version = "2.34.0"
	SHA256  = "da44154cea128257779c8a782b9651fd7c0c6aa177cd3810f9a867ac8509555d"
	Asset   = "opentelemetry-javaagent.jar"
)

// ErrNotIncluded — this agent was built without the file.
var ErrNotIncluded = errors.New("this build of coremetry-agent has no Java instrumentation")

// Included — was this agent built with it?
func Included() bool { return len(archive) > 0 }

// Package is the Java agent below one install folder.
type Package struct {
	install string
	jar     []byte
	sum     string // of jar, hex
	system  system
}

// system — the Windows part, replaced in tests.
type system struct {
	// trusted fails when somebody other than an administrator could change
	// path: services of every account load what is there.
	trusted func(path string) error
	// protect: administrators own and write dir, users read.
	protect func(dir string) error
	// own makes the administrators the owner of path.
	own func(path string) error
}

// New — installDir is the folder of the installed agent. Nothing is touched.
func New(installDir string) *Package {
	return &Package{install: installDir, jar: archive, sum: SHA256, system: system{
		trusted: hardening.OnlyAdmins, own: hardening.Own,
		protect: func(dir string) error { return hardening.Apply(dir, hardening.InstallDirACEs()) },
	}}
}

// Root holds one folder per version.
func (p *Package) Root() string { return filepath.Join(p.install, "java") }

// Jar is the file of this version, "" when it is not included.
func (p *Package) Jar() string {
	if len(p.jar) == 0 {
		return ""
	}
	return filepath.Join(p.Root(), Version, Asset)
}

// Ensure puts the file in place unless it is there, whole and safe. Versions
// have folders of their own, so a file in use is never written: a service that
// runs with an older one keeps it. Files are not removed either. A service
// whose settings name a missing file does not start.
func (p *Package) Ensure() error {
	if len(p.jar) == 0 {
		return ErrNotIncluded
	}
	if sum := sha256.Sum256(p.jar); hex.EncodeToString(sum[:]) != p.sum {
		return fmt.Errorf("the file in this build is not %s %s", Asset, Version)
	}
	if err := p.system.trusted(p.install); err != nil {
		return err
	}
	jar := p.Jar()
	dir := filepath.Dir(jar)
	if p.whole(dir, jar) == nil {
		return nil
	}
	if err := os.MkdirAll(p.Root(), 0o755); err != nil {
		return err
	}
	if err := p.system.protect(p.Root()); err != nil { // and all that is in it
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	fresh := jar + ".new"
	if err := os.Remove(fresh); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	defer func() { _ = os.Remove(fresh) }()
	if err := write(fresh, p.jar); err != nil {
		return err
	}
	// Whom a new file belongs to depends on a policy of the server.
	if err := errors.Join(p.system.own(dir), p.system.own(fresh)); err != nil {
		return err
	}
	if err := os.Rename(fresh, jar); err != nil {
		return fmt.Errorf("%s is damaged and cannot be replaced: %w", jar, err)
	}
	return p.whole(dir, jar)
}

// whole — our file, byte for byte, and nobody else can change it?
func (p *Package) whole(dir, jar string) error {
	for _, at := range []string{p.Root(), dir, jar} {
		if err := p.system.trusted(at); err != nil {
			return err
		}
	}
	sum, err := hardening.FileSHA256(jar)
	if err == nil && sum != p.sum {
		err = fmt.Errorf("%s has another content", jar)
	}
	return err
}

func write(to string, b []byte) error {
	w, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = w.Write(b)
	return errors.Join(err, w.Sync(), w.Close())
}
