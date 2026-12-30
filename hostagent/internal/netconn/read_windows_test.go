//go:build windows

package netconn

import (
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// The handle must not be able to do anything to a process.
func TestReadOnly(t *testing.T) {
	if processAccess != windows.PROCESS_QUERY_LIMITED_INFORMATION {
		t.Error("the reader asks for more than looking")
	}
}

func openReader(t *testing.T) *Reader {
	t.Helper()
	r, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

// connect opens n connections to a listener on at and keeps both ends. They
// are cut, not closed: a closed one holds its port for minutes.
// Nil when nobody can listen there (no IPv6).
func connect(t *testing.T, network, at string, n int) (clients []net.Conn) {
	t.Helper()
	l, err := net.Listen(network, at)
	if err != nil {
		t.Logf("%s: %v", at, err)
		return nil
	}
	t.Cleanup(func() { _ = l.Close() })
	to := l.Addr().(*net.TCPAddr).AddrPort()
	if to.Addr().IsUnspecified() {
		to = netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), to.Port())
	}
	cut := func(c net.Conn) {
		_ = c.(*net.TCPConn).SetLinger(0)
		_ = c.Close()
	}
	for range n {
		c, err := net.Dial("tcp", to.String())
		if err != nil {
			t.Fatalf("connection %d: %v", len(clients)+1, err)
		}
		t.Cleanup(func() { cut(c) })
		clients = append(clients, c)
		s, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cut(s) })
	}
	return clients
}

func ownAddress(t *testing.T) string {
	t.Helper()
	all, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range all {
		if ip, ok := a.(*net.IPNet); ok && ip.IP.To4() != nil && ip.IP.IsGlobalUnicast() {
			return ip.IP.String()
		}
	}
	return ""
}

func TestReadThisMachine(t *testing.T) {
	r := openReader(t)
	r.buf = make([]byte, 64) // has to grow
	self := windows.GetCurrentProcessId()
	type pair struct{ client, server netip.AddrPort }
	var want []pair
	open := func(network, at string) {
		if c := connect(t, network, at, 1); c != nil {
			want = append(want, pair{unmap(c[0].LocalAddr()), unmap(c[0].RemoteAddr())})
		}
	}
	open("tcp4", "127.0.0.1:0")
	open("tcp6", "[::1]:0")
	open("tcp", "[::]:0") // for IPv4 too: the client comes over IPv4
	if ip := ownAddress(t); ip != "" {
		open("tcp4", ip+":0")
	}
	got, err := r.Read()
	if err != nil {
		t.Fatal(err)
	}
	if got.Missing != nil {
		t.Errorf("missing: %v", got.Missing)
	}
	seen, states := map[pair]uint32{}, map[uint32]int{}
	for _, c := range got.Conns {
		states[c.State]++
		if c.State == stateEstablished {
			seen[pair{c.Local, c.Remote}] = c.PID
		}
	}
	for _, w := range want {
		if seen[w] != self || seen[pair{w.server, w.client}] != self {
			t.Errorf("%v: owned by %d and %d, want %d", w, seen[w], seen[pair{w.server, w.client}], self)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if n := got.Names[self]; n != "proc:"+strings.ToLower(filepath.Base(exe)) {
		t.Errorf("this process is %q", n)
	}
	if !got.Own[self] {
		t.Error("this process is not its own")
	}
	// The connections above are the server's own and are not counted, the
	// ports every Windows listens on are: 135 for RPC, 445 (the kernel) for SMB.
	ports := map[uint16]string{}
	got.Own = nil
	for x := range targetsOf(got) {
		if x.In {
			ports[x.Port] = x.Process
		}
		if x.Process == "proc:"+strings.ToLower(filepath.Base(exe)) && x.Peer.IsValid() {
			t.Errorf("counted: %+v", x)
		}
	}
	if ports[135] == "" {
		t.Errorf("nobody listens on 135: %v", ports)
	}
	if p, ok := ports[445]; ok && p != procSystem {
		t.Errorf("SMB is %q", p)
	}
	kinds := map[string]int{}
	for _, n := range got.Names {
		kind, _, _ := strings.Cut(n, ":")
		kinds[kind]++
	}
	if kinds["svc"] == 0 {
		t.Errorf("no process has the name of its service: %v", got.Names)
	}
	t.Logf("%d rows, by state %v, names %v, listening %v", len(got.Conns), states, kinds, ports)
}

func unmap(a net.Addr) netip.AddrPort {
	p := a.(*net.TCPAddr).AddrPort()
	return netip.AddrPortFrom(p.Addr().Unmap().WithZone(""), p.Port())
}

func TestServicesByPID(t *testing.T) {
	r := openReader(t)
	by, err := r.services()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for pid, names := range by {
		for _, n := range names {
			found = found || strings.EqualFold(n, "EventLog") && pid != 0
		}
	}
	if !found {
		t.Errorf("no process for EventLog in %d", len(by))
	}
}

// The acceptance of slice 1 with the table of Windows itself: 5,000 connections
// of this process with itself are 10,000 rows. They need 5,000 of the 16,384
// ports Windows gives out. As the server's own they are dropped early; the
// work on 10,000 different peers is TestTenThousandRows.
func TestTenThousandRowsOfWindows(t *testing.T) {
	r := openReader(t)
	connect(t, "tcp4", "127.0.0.1:0", 5000)
	b := book{}
	measure(t, func() {
		got, err := r.Read()
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Conns) < 10_000 {
			t.Fatalf("%d rows", len(got.Conns))
		}
		b.note(targetsOf(got), t0)
	})
}
