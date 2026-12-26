package opampclient

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
)

// TokenSource returns the reader of the agent token. A token file is read
// again for every connection, so rotation needs no restart. A token from an
// environment variable is taken out of the process environment here: call
// this before any child process starts, the Collector must not inherit it.
func TokenSource(o *config.OpAMP) func() (string, error) {
	if name := o.TokenEnv; name != "" {
		v := os.Getenv(name)
		_ = os.Unsetenv(name)
		return func() (string, error) { return checkToken(v, "environment variable "+name) }
	}
	return func() (string, error) { return ReadToken(o.TokenFile) }
}

// ReadToken reads and checks a token file; the error never quotes it.
func ReadToken(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("token file: %w", err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 4096))
	if err != nil {
		return "", fmt.Errorf("token file: %w", err)
	}
	return checkToken(string(b), "token file "+path)
}

// checkToken never quotes the value.
func checkToken(v, where string) (string, error) {
	v = strings.TrimSpace(strings.TrimPrefix(v, "\ufeff")) // Notepad / PowerShell BOM
	if v == "" {
		return "", fmt.Errorf("%s is empty", where)
	}
	if !strings.HasPrefix(v, "cma_") || strings.ContainsFunc(v, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return "", fmt.Errorf("%s does not hold a single cma_ agent token (plain ASCII or UTF-8 text)", where)
	}
	return v, nil
}

// Check reads what the connection needs from disk (token, CA file) without
// connecting; for "coremetry-agent check".
func Check(o *config.OpAMP) error {
	var err error
	if o.TokenEnv != "" {
		_, err = checkToken(os.Getenv(o.TokenEnv), "environment variable "+o.TokenEnv)
	} else {
		_, err = ReadToken(o.TokenFile)
	}
	_, cerr := tlsConfig(o)
	return errors.Join(err, cerr)
}
