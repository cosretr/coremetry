package platform

import "testing"

func TestParseVersion(t *testing.T) {
	for in, want := range map[string]string{
		"otelcol-contrib version 0.167.0\n": "0.167.0",
		"otelcol version v1.2.3-rc.1":       "1.2.3-rc.1",
		"unknown":                           "",
		"":                                  "",
	} {
		if got := ParseVersion(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func TestWindowsVersion(t *testing.T) {
	v := WindowsVersion{Product: "Windows Server 2022 Standard", Display: "21H2", Major: 10, Build: 20348, Patch: 2340}
	if got := v.String(); got != "Windows Server 2022 Standard 21H2 (10.0.20348.2340)" {
		t.Fatal(got)
	}
	if got := (WindowsVersion{Major: 10, Build: 14393}).String(); got != "Windows (10.0.14393.0)" {
		t.Fatal(got)
	}
	if OSDescription() == "" {
		t.Fatal("no os.description on this host")
	}
}
