package main

import (
	"strings"
	"testing"
)

// 2026-12-15 — default service account is the virtual account; install
// grants the two read groups by SID and Modify on the data dir only.
func TestGrantSteps(t *testing.T) {
	for _, a := range []string{"", "LocalSystem", `NT AUTHORITY\SYSTEM`, " localsystem "} {
		if got := grantSteps(a, `C:\ProgramData\Coremetry\Agent`); got != nil {
			t.Fatalf("%q: LocalSystem needs no grants, got %v", a, got)
		}
	}
	steps := grantSteps(VirtualAccount, `C:\ProgramData\Coremetry\Agent`, `E:\Logs\Coremetry\Agent`)
	if len(steps) != 4 {
		t.Fatalf("want 4 steps, got %d", len(steps))
	}
	if steps[3].args[0] != `E:\Logs\Coremetry\Agent` || steps[3].args[2] != `NT SERVICE\coremetry-agent:(OI)(CI)M` {
		t.Fatalf("log dir grant: %v", steps[3].args)
	}
	if !strings.Contains(steps[0].args[3], sidPerfMonitorUsers) || !strings.Contains(steps[1].args[3], sidEventLogReaders) {
		t.Fatalf("groups must be by SID: %v / %v", steps[0].args, steps[1].args)
	}
	for _, s := range steps[:2] {
		if !strings.Contains(s.args[3], `'NT SERVICE\coremetry-agent'`) || !strings.Contains(s.args[3], "MemberExistsException") {
			t.Fatalf("member / idempotency: %s", s.args[3])
		}
	}
	ic := steps[2]
	if ic.name != "icacls.exe" || ic.args[0] != `C:\ProgramData\Coremetry\Agent` || ic.args[2] != `NT SERVICE\coremetry-agent:(OI)(CI)M` {
		t.Fatalf("icacls: %v", ic.args)
	}
	if DefaultAccount != "LocalSystem" || !isLocalSystem(DefaultAccount) {
		t.Fatalf("default account: %s (operator 2026-12-15: same as OneAgent)", DefaultAccount)
	}
	if VirtualAccount != `NT SERVICE\coremetry-agent` {
		t.Fatalf("virtual account: %s", VirtualAccount)
	}
	if len(grantSteps(DefaultAccount, `C:\x`)) != 0 {
		t.Fatal("LocalSystem must get no grants")
	}
	if q := psQuote("a'b"); q != "a''b" {
		t.Fatalf("psQuote: %s", q)
	}
}
