//go:build windows

package winsvc

import (
	"testing"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The handles must not be able to do anything to a service.
func TestReadOnly(t *testing.T) {
	const change = windows.SERVICE_CHANGE_CONFIG | windows.SERVICE_START | windows.SERVICE_STOP | windows.SERVICE_PAUSE_CONTINUE |
		windows.SERVICE_USER_DEFINED_CONTROL | windows.DELETE | windows.WRITE_DAC | windows.WRITE_OWNER
	if serviceAccess&change != 0 || managerAccess&(windows.SC_MANAGER_CREATE_SERVICE|windows.SC_MANAGER_LOCK|windows.SC_MANAGER_MODIFY_BOOT_CONFIG) != 0 {
		t.Error("the reader asks for more than reading")
	}
}

func hasTriggers(service string) bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+service+`\TriggerInfo`, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return false
	}
	defer func() { _ = k.Close() }()
	names, _ := k.ReadSubKeyNames(1)
	return len(names) > 0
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
	// Which services have triggers differs between images; the registry says it
	// independently of the call the reader uses.
	triggered := 0
	for _, s := range all {
		want := hasTriggers(s.Name)
		if want != s.Config.Trigger {
			t.Errorf("%s: trigger %v, registry says %v", s.Name, s.Config.Trigger, want)
		}
		if want {
			triggered++
		}
	}
	if triggered == 0 {
		t.Error("no service with a trigger on this machine: nothing was compared")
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
	t.Logf("%d services, %d start by a trigger, %d are sent, %d of them run", len(all), triggered, len(sent), running)
	if len(sent) < 10 || len(sent) >= len(all) {
		t.Errorf("%d of %d services are sent", len(sent), len(all))
	}
}
