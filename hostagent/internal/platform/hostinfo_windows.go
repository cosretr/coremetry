//go:build windows

package platform

import (
	"fmt"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// HostID — MachineGuid, the value the Collector's resourcedetection (system)
// reports as host.id, so the agent and its telemetry name the same host.
func HostID() (string, error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Cryptography`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return "", fmt.Errorf("MachineGuid: %w", err)
	}
	defer k.Close()
	v, _, err := k.GetStringValue("MachineGuid")
	if err != nil {
		return "", fmt.Errorf("MachineGuid: %w", err)
	}
	return strings.TrimSpace(v), nil
}

// OSDescription — e.g. "Windows Server 2022 Standard 21H2 (build 20348.2340)".
// Missing values are left out.
func OSDescription() string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return "windows"
	}
	defer k.Close()
	str := func(name string) string { v, _, _ := k.GetStringValue(name); return strings.TrimSpace(v) }
	ubr, _, uerr := k.GetIntegerValue("UBR")
	return FormatWindows(str("ProductName"), str("DisplayVersion"), str("CurrentBuildNumber"), ubr, uerr == nil)
}
