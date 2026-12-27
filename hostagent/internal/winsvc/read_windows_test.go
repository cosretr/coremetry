//go:build windows

package winsvc

import (
	"testing"

	"golang.org/x/sys/windows"
)

// The handles must not be able to do anything to a service.
func TestReadOnly(t *testing.T) {
	const change = windows.SERVICE_CHANGE_CONFIG | windows.SERVICE_START | windows.SERVICE_STOP | windows.SERVICE_PAUSE_CONTINUE |
		windows.SERVICE_USER_DEFINED_CONTROL | windows.DELETE | windows.WRITE_DAC | windows.WRITE_OWNER
	if serviceAccess&change != 0 || managerAccess&(windows.SC_MANAGER_CREATE_SERVICE|windows.SC_MANAGER_LOCK|windows.SC_MANAGER_MODIFY_BOOT_CONFIG) != 0 {
		t.Error("the reader asks for more than reading")
	}
}

func TestReadThisMachine(t *testing.T) {
	r, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	r.buf = make([]byte, 64) // has to grow
	all, err := r.Read()
	if err != nil {
		t.Fatal(err)
	}
	again, err := r.Read()
	if err != nil || len(again) == 0 {
		t.Fatalf("second reading: %d, %v", len(again), err)
	}
	by := map[string]Service{}
	for _, s := range all {
		by[s.Name] = s
	}
	// Always there and always running: the event log starts with Windows.
	if s := by["EventLog"]; s.State != StateRunning || s.Config != (Config{Start: StartAuto, Windows: true}) || s.Display == "" {
		t.Errorf("EventLog: %+v", s)
	}
	// Started by triggers on every Windows since 8.
	if s := by["W32Time"]; !s.Config.Trigger {
		t.Errorf("W32Time: %+v", s)
	}
	sent, _ := Watched(all)
	running := 0
	for _, s := range sent {
		if s.State == StateRunning {
			running++
		}
		if s.Failed() {
			t.Logf("failed: %s (%d)", s.Name, s.ExitCode)
		}
	}
	t.Logf("%d services, %d are sent, %d of them run", len(all), len(sent), running)
	if len(sent) < 10 || len(sent) >= len(all) {
		t.Errorf("%d of %d services are sent", len(sent), len(all))
	}
}
