package main

import "strings"

// Service account model (operator decision 2026-12-15): the service runs
// as its virtual account `NT SERVICE\coremetry-agent` by default — least
// privilege. Faz 1 needs no admin rights at runtime: perf counters need
// "Performance Monitor Users", Application/System event logs need
// "Event Log Readers", and the agent writes only under its own data dir.
// `install` (run as admin) grants exactly those three things.
// `-account LocalSystem` keeps the old behaviour.

// DefaultAccount — the service's virtual account (name = ServiceName).
const DefaultAccount = `NT SERVICE\` + ServiceName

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
// tolerated by -ErrorAction (re-install is idempotent). Modify right on
// the data dir (config, logs, state) with inheritance.
func grantSteps(account, baseDir string) []grantStep {
	if isLocalSystem(account) {
		return nil
	}
	ps := func(sid string) []string {
		cmd := "try { Add-LocalGroupMember -SID '" + sid + "' -Member '" + psQuote(account) + "' -ErrorAction Stop } " +
			"catch [Microsoft.PowerShell.Commands.MemberExistsException] { }"
		return []string{"-NoProfile", "-NonInteractive", "-Command", cmd}
	}
	return []grantStep{
		{"group Performance Monitor Users", "powershell.exe", ps(sidPerfMonitorUsers)},
		{"group Event Log Readers", "powershell.exe", ps(sidEventLogReaders)},
		{"modify on " + baseDir, "icacls.exe", []string{baseDir, "/grant", account + ":(OI)(CI)M", "/T", "/Q"}},
	}
}

// psQuote — escape for a single-quoted PowerShell string.
func psQuote(s string) string { return strings.ReplaceAll(s, "'", "''") }
