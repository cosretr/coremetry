//go:build windows

package platform

import (
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// HostID — MachineGuid, the same value the Collector's resourcedetection
// reports as host.id. "" when it cannot be read.
func HostID() string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Cryptography`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return ""
	}
	defer func() { _ = k.Close() }()
	s, _, err := k.GetStringValue("MachineGuid")
	if err != nil {
		return ""
	}
	return s
}

// OSDescription — e.g. "Windows Server 2022 Standard 21H2 (10.0.20348.2340)".
func OSDescription() string {
	v := windows.RtlGetVersion()
	o := WindowsVersion{Major: v.MajorVersion, Minor: v.MinorVersion, Build: v.BuildNumber}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE|registry.WOW64_64KEY); err == nil {
		defer func() { _ = k.Close() }()
		o.Product, _, _ = k.GetStringValue("ProductName")
		o.Display, _, _ = k.GetStringValue("DisplayVersion")
		o.Patch, _, _ = k.GetIntegerValue("UBR")
	}
	return o.String()
}
