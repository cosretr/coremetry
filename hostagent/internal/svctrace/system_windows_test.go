//go:build windows

package svctrace

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"

	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

// These run on any Windows and change no service of it.

func TestWindowsFacts(t *testing.T) {
	s := NewSystem()
	f, err := s.Facts()
	if err != nil || f.Host == "" || f.Boot.IsZero() || f.Boot.After(time.Now()) {
		t.Fatalf("%+v %v", f, err)
	}
	if !f.Admin {
		t.Skip("the rest needs an administrator")
	}
	if _, err := s.Events(context.Background(), time.Now().Add(-24*time.Hour)); err != nil {
		t.Errorf("events: %v", err)
	}
	if _, err := s.Marked("no such text"); err != nil {
		t.Errorf("marked: %v", err)
	}
	svcs, err := s.Services(context.Background(), []string{"EventLog", "no such service", "Schedule"}, true)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(svcs, func(x Service) bool { return x.Name == "EventLog" })
	if i < 0 || svcs[i].State != Running || svcs[i].PID == 0 || svcs[i].Display == "" || slices.ContainsFunc(svcs, func(x Service) bool { return x.Name == "no such service" }) {
		t.Errorf("%+v", svcs)
	}
}

// The variables of another process, 64 and 32 bit.
func TestWindowsEnvironmentOfProcess(t *testing.T) {
	for _, dir := range []string{"System32", "SysWOW64"} {
		c := exec.Command(filepath.Join(os.Getenv("windir"), dir, "cmd.exe"), "/c", "set /p x=")
		c.Env = append(os.Environ(), "CMA_TEST=değer "+dir, `JAVA_TOOL_OPTIONS="-Dx=a b"`)
		in, err := c.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(500 * time.Millisecond)
		env, err := environment(uint32(c.Process.Pid))
		p, perr := tracing.ReadProcess(uint32(c.Process.Pid))
		s := NewSystem()
		if at := s.Ended(uint32(c.Process.Pid), p.Started); !at.IsZero() {
			t.Errorf("%s: ended at %s", dir, at)
		}
		_ = in.Close()
		_ = c.Wait()
		if v, _ := find(env, "CMA_TEST"); v != "değer "+dir || err != nil {
			t.Errorf("%s: %q %v", dir, v, err)
		}
		if v, _ := find(env, varJava); v != `"-Dx=a b"` {
			t.Errorf("%s: %q", dir, v)
		}
		if at := s.Ended(uint32(c.Process.Pid), p.Started); at.IsZero() || time.Since(at) > time.Minute || perr != nil {
			t.Errorf("%s: end %s %v", dir, at, perr)
		}
	}
}

// Every JDK of the CI runner is recognised.
func TestWindowsJavaVersions(t *testing.T) {
	for _, v := range []string{"8", "11", "17", "21"} {
		home := os.Getenv("JAVA_HOME_" + v + "_X64")
		if home == "" {
			t.Logf("no Java %s here", v)
			continue
		}
		dll := filepath.Join(home, "bin", "server", "jvm.dll")
		if v == "8" {
			dll = filepath.Join(home, "jre", "bin", "server", "jvm.dll")
		}
		got, raw := javaVersion(dll), fileVersion(dll)
		t.Logf("Java %s: %q, file %q", v, got, raw)
		if major(got) != map[string]int{"8": 8, "11": 11, "17": 17, "21": 21}[v] || major(raw) != major(got) {
			t.Errorf("Java %s: %q, file %q", v, got, raw)
		}
	}
}

// The .NET of real processes: Framework, the one of the server, and one that a
// program brings along.
func TestWindowsNetRuntimes(t *testing.T) {
	release, err := tracing.NetRelease()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		exe  string
		args []string
		want Runtime
	}{
		{filepath.Join(os.Getenv("windir"), `System32\WindowsPowerShell\v1.0\powershell.exe`), []string{"-NoProfile", "-Command", "Start-Sleep 90"}, NetFramework},
		{filepath.Join(os.Getenv("windir"), `SysWOW64\WindowsPowerShell\v1.0\powershell.exe`), []string{"-NoProfile", "-Command", "Start-Sleep 90"}, NetFramework},
		{"pwsh.exe", []string{"-NoProfile", "-Command", "Start-Sleep 90"}, NetBundled},
		{"dotnet.exe", []string{"fsi", "--nologo"}, NetCore},
	} {
		exe, err := exec.LookPath(c.exe)
		if err != nil {
			t.Logf("no %s here", c.exe)
			continue
		}
		cmd := exec.Command(exe, c.args...)
		in, err := cmd.StdinPipe() // dotnet fsi waits for it
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		var x Service
		for end := time.Now().Add(time.Minute); len(x.Net) == 0 && time.Now().Before(end); time.Sleep(500 * time.Millisecond) {
			procs, err := snapshot()
			if err != nil {
				t.Fatal(err)
			}
			x = Service{PID: uint32(cmd.Process.Pid)}
			x.look(procs, release)
		}
		_ = cmd.Process.Kill()
		_ = in.Close()
		_ = cmd.Wait()
		if len(x.Net) == 0 {
			t.Errorf("%s: no .NET seen, %q", exe, x.Err)
			continue
		}
		p := x.Net[0]
		t.Logf("%s: %s, %q, %d variables", exe, p, p.Assembly, len(p.Env))
		if p.Runtime != c.want || p.Version == "" || !strings.EqualFold(p.Exe, exe) && c.want != NetBundled {
			t.Errorf("%s: %s %q %q", exe, p.Runtime, p.Version, p.Exe)
		}
	}
}

// What is read is written back the same, whatever is in it.
func TestWindowsRegistryBytes(t *testing.T) {
	const name = "CoremetryAgentTestKey"
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, servicesKey+`\`+name, registry.ALL_ACCESS)
	if err != nil {
		t.Skipf("needs an administrator: %v", err)
	}
	defer func() {
		_ = k.Close()
		_ = registry.DeleteKey(registry.LOCAL_MACHINE, servicesKey+`\`+name)
	}()
	s := NewSystem()
	short := encode([]string{"A=1"})
	short.Data = short.Data[:len(short.Data)-2]
	last := Value{}
	values := []Value{encode([]string{"A=1", "Ünlü=ğ"}), short, {Exists: true, Type: regMultiSZ, Data: nil}}
	// Without a NUL at the end it came back with one, now and then.
	for n := 1; n < 40; n++ {
		values = append(values, Value{Exists: true, Type: regMultiSZ, Data: bytes.Repeat([]byte{65, 0}, n)})
	}
	for _, v := range append(values, Value{Exists: true, Type: regMultiSZ, Data: bytes.Repeat([]byte{65, 0}, 9000)}, Value{}) {
		if err := s.WriteEnv(name, last, v); err != nil {
			t.Fatalf("%d bytes: %v", len(v.Data), err)
		}
		got, err := readEnv(name)
		if err != nil || !got.equal(v) {
			t.Fatalf("%d bytes came back as %+v %v", len(v.Data), got, err)
		}
		last = v
	}
	if err := s.WriteEnv(name, encode([]string{"B=2"}), Value{}); err != ErrChanged {
		t.Errorf("%v", err)
	}
	if err := s.WriteEnv(name, Value{}, encode([]string{`JAVA_TOOL_OPTIONS="-javaagent:X:\y\1\a.jar"`})); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Marked(`"-javaagent:x:\Y\`); err != nil || !slices.Equal(got, []string{name}) {
		t.Errorf("%q %v", got, err)
	}
}
