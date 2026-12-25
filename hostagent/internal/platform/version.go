package platform

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// WindowsVersion is the raw version data; String is pure.
type WindowsVersion struct {
	Product, Display    string // registry; may be empty
	Major, Minor, Build uint32
	Patch               uint64
}

func (v WindowsVersion) String() string {
	name := v.Product
	if name == "" {
		name = "Windows"
	}
	if v.Display != "" {
		name += " " + v.Display
	}
	return fmt.Sprintf("%s (%d.%d.%d.%d)", name, v.Major, v.Minor, v.Build, v.Patch)
}

var semverRE = regexp.MustCompile(`\bv?([0-9]+\.[0-9]+\.[0-9]+(?:[-+][0-9A-Za-z.+-]+)?)\b`)

// ParseVersion finds the SemVer in "otelcol-contrib version 0.167.0"; "" =
// none. No "v" prefix (contract §S6).
func ParseVersion(out string) string {
	m := semverRE.FindStringSubmatch(out)
	if m == nil {
		return ""
	}
	return m[1]
}

// CollectorVersion runs "<path> --version". The caller has verified the
// binary first (collector.sha256).
func CollectorVersion(ctx context.Context, path string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--version").CombinedOutput()
	if err != nil {
		return "", err
	}
	if v := ParseVersion(string(out)); v != "" {
		return v, nil
	}
	return "", fmt.Errorf("no version in %q", strings.TrimSpace(string(out[:min(len(out), 200)])))
}
