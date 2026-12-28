//go:build windows && integration

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/cilcenk/coremetry/hostagent/internal/winsvc"
)

// TestHelperService is the program of the services TestWindowsServiceExitCodes
// makes: this test binary, started by Windows with the way to end as argument.
func TestHelperService(t *testing.T) {
	if ok, err := svc.IsWindowsService(); err != nil || !ok {
		t.Skip("only as a service")
	}
	how := os.Args[len(os.Args)-1]
	if how == "hang" { // answers Windows too late; how long it waits is a setting of the machine
		time.Sleep(2 * time.Minute)
	}
	_ = svc.Run("", helper(how))
}

type helper string

func (h helper) Execute(_ []string, _ <-chan svc.ChangeRequest, st chan<- svc.Status) (bool, uint32) {
	st <- svc.Status{State: svc.Running}
	time.Sleep(time.Second)
	switch h {
	case "crash":
		os.Exit(3)
	case "error":
		return false, 5
	}
	return false, 0
}

// What Windows leaves behind after each way a service can end. The rule for
// "down because of an error" rests on these.
func TestWindowsServiceExitCodes(t *testing.T) {
	m, err := mgr.Connect()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m.Disconnect() }()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	whoami := filepath.Join(os.Getenv("SystemRoot"), "System32", "whoami.exe")
	helperArgs := func(how string) []string { return []string{"-test.run=^TestHelperService$", how} }
	for _, c := range []struct {
		name, exe string
		args      []string
		dependsOn []string
		code      uint32
	}{
		// A start that fails by itself keeps no error: winsvc.Memory covers these three.
		{name: "NoService", exe: whoami},
		{name: "NoFile", exe: `C:\CoremetryIT\bin\not-there.exe`},
		{name: "Hang", exe: self, args: helperArgs("hang")},
		{name: "Depends", exe: whoami, dependsOn: []string{"CmIt-NoFile"}, code: 1068},
		{name: "Crash", exe: self, args: helperArgs("crash"), code: 1067},
		{name: "Error", exe: self, args: helperArgs("error"), code: 5},
		{name: "Clean", exe: self, args: helperArgs("clean")},
	} {
		name := "CmIt-" + c.name
		s, err := m.CreateService(name, c.exe, mgr.Config{StartType: mgr.StartAutomatic, Dependencies: c.dependsOn}, c.args...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Delete(); _ = s.Close() })
		began, started := time.Now(), s.Start()
		st, err := s.Query()
		for end := time.Now().Add(20 * time.Second); err == nil && st.State != svc.Stopped && time.Now().Before(end); st, err = s.Query() {
			time.Sleep(200 * time.Millisecond)
		}
		t.Logf("%-9s start: %v (%s); then state %d, exit code %d, service code %d, %v", c.name, started, time.Since(began).Round(time.Second), st.State, st.Win32ExitCode, st.ServiceSpecificExitCode, err)
		r, err := winsvc.Open()
		if err != nil {
			t.Fatal(err)
		}
		all, err := r.Read()
		_ = r.Close()
		if err != nil {
			t.Fatal(err)
		}
		if c.name == "Hang" && started == nil {
			t.Error("Hang: Windows waited for it, nothing was tested")
		}
		found := false
		for _, got := range all {
			if got.Name != name {
				continue
			}
			found = true
			if got.ExitCode != c.code || got.Failed() != (c.code != 0) {
				t.Errorf("%s: want code %d: %+v, failed %v", c.name, c.code, got, got.Failed())
			}
		}
		if !found {
			t.Errorf("%s: not in the list", c.name)
		}
	}
}
