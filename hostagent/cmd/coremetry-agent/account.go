package main

import "strings"

// Service account model (operator decision 2026-12-15, revised the same
// day): the service runs as LocalSystem by default — the same account as
// Dynatrace OneAgent on Windows. Faz 3 injection (IIS applicationHost.config,
// service registry environment, reading other processes' loaded modules)
// needs it. The least-privilege virtual account stays available with
// `-account "NT SERVICE\coremetry-agent"`; install then grants it
// Performance Monitor Users, Event Log Readers and Modify on the data dir.

// DefaultAccount — LocalSystem, like OneAgent.
const DefaultAccount = "LocalSystem"

// VirtualAccount — the opt-in least-privilege account (name = ServiceName).
const VirtualAccount = `NT SERVICE\` + ServiceName

// Well-known group SIDs: locale-independent (group NAMES are translated
// on a Turkish Windows, the SIDs are not).
const (
	sidPerfMonitorUsers = "S-1-5-32-558"
	sidEventLogReaders  = "S-1-5-32-573"
)

// isLocalSystem — the accounts for which install grants nothing.
func isLocalSystem(account string) bool {
	a := strings.ToLower(strings.TrimSpace(account))
	return a == "" || a == "localsystem" || a == `nt authority\system` || a == `.\localsystem`
}

// grantStep — one install-time grant, run as an exec'd command.
type grantStep struct {
	what string
	name string
	args []string
}

// grantSteps — SAF: the commands install runs for a non-LocalSystem
// account. Group membership by SID through PowerShell (Server 2016+,
// Microsoft.PowerShell.LocalAccounts); an already-member error is
// tolerated by -ErrorAction (re-install is idempotent). Modify right with
// inheritance on each writable dir (data dir, and the log / state dirs
// when they live elsewhere, e.g. E:\Logs).
func grantSteps(account string, dirs ...string) []grantStep {
	if isLocalSystem(account) {
		return nil
	}
	ps := func(sid string) []string {
		cmd := "try { Add-LocalGroupMember -SID '" + sid + "' -Member '" + psQuote(account) + "' -ErrorAction Stop } " +
			"catch [Microsoft.PowerShell.Commands.MemberExistsException] { }"
		return []string{"-NoProfile", "-NonInteractive", "-Command", cmd}
	}
	steps := []grantStep{
		{"group Performance Monitor Users", "powershell.exe", ps(sidPerfMonitorUsers)},
		{"group Event Log Readers", "powershell.exe", ps(sidEventLogReaders)},
	}
	for _, d := range dirs {
		steps = append(steps, grantStep{"modify on " + d, "icacls.exe", []string{d, "/grant", account + ":(OI)(CI)M", "/T", "/Q"}})
	}
	return steps
}

// psQuote — escape for a single-quoted PowerShell string.
func psQuote(s string) string { return strings.ReplaceAll(s, "'", "''") }
