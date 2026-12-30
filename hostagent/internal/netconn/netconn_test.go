package netconn

import (
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func addr(s string) netip.AddrPort { return netip.MustParseAddrPort(s) }

func listening(at string, pid uint32) Conn {
	return Conn{Local: addr(at), Remote: addr("0.0.0.0:0"), State: stateListen, PID: pid}
}

func conn(local, remote string, pid uint32) Conn {
	return Conn{Local: addr(local), Remote: addr(remote), State: stateEstablished, PID: pid}
}

// raw writes rows as Windows does.
func raw(f row, rows ...Conn) []byte {
	b := binary.LittleEndian.AppendUint32(nil, uint32(len(rows)))
	for _, c := range rows {
		r := make([]byte, f.size)
		put := func(at netip.AddrPort, ip, port int) {
			if f.addr == 4 {
				a := at.Addr().As4()
				copy(r[ip:], a[:])
			} else {
				a := at.Addr().As16()
				copy(r[ip:], a[:])
			}
			binary.BigEndian.PutUint16(r[port:], at.Port())
		}
		put(c.Local, f.local, f.localPort)
		put(c.Remote, f.remote, f.remotePort)
		binary.LittleEndian.PutUint32(r[f.state:], c.State)
		binary.LittleEndian.PutUint32(r[f.pid:], c.PID)
		b = append(b, r...)
	}
	return b
}

func TestParse(t *testing.T) {
	four := conn("10.0.0.7:50123", "10.0.0.12:1521", 77)
	six := conn("[fd00::7]:443", "[fd00::40]:50000", 4)
	got, err := parse(nil, append(raw(row4, four), 0xff, 0xff), row4) // the buffer is larger than the table
	if err != nil || !slices.Equal(got, []Conn{four}) {
		t.Errorf("IPv4: %v %v", got, err)
	}
	b := raw(row6, six, conn("[::ffff:10.0.0.7]:80", "[::ffff:10.0.0.9]:50001", 5), conn("[fe80::7]:80", "[fe80::9]:50002", 6))
	binary.LittleEndian.PutUint32(b[4+2*56+40:], 12) // the scope of the last remote address
	got, err = parse(got, b, row6)
	want := []Conn{four, six, conn("10.0.0.7:80", "10.0.0.9:50001", 5), conn("[fe80::7]:80", "[fe80::9]:50002", 6)}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("IPv6: %v %v", got, err)
	}
	// As documented, byte by byte: 10.0.0.7:80 LISTEN, PID 4.
	b = []byte{1, 0, 0, 0, 2, 0, 0, 0, 10, 0, 0, 7, 0, 80, 0xAA, 0xBB, 0, 0, 0, 0, 0, 0, 0, 0, 4, 0, 0, 0}
	got, err = parse(nil, b, row4)
	if err != nil || !slices.Equal(got, []Conn{listening("10.0.0.7:80", 4)}) {
		t.Errorf("bytes: %v %v", got, err)
	}
	if got, err := parse(nil, make([]byte, 4), row6); err != nil || len(got) != 0 {
		t.Errorf("no rows: %v %v", got, err)
	}
}

func TestParseBrokenTable(t *testing.T) {
	whole := raw(row6, conn("[fd00::7]:443", "[fd00::40]:50000", 4), conn("[fd00::7]:443", "[fd00::41]:50000", 4))
	had := []Conn{listening("0.0.0.0:80", 4)}
	for n := range len(whole) {
		if got, err := parse(had, whole[:n], row6); err == nil || !slices.Equal(got, had) {
			t.Fatalf("cut to %d bytes: %v %v", n, got, err)
		}
	}
	for _, f := range []row{row4, row6} {
		garbage := make([]byte, 4096)
		for i := range garbage {
			garbage[i] = byte(i*7 + 255)
		}
		if _, err := parse(nil, garbage, f); err == nil {
			t.Error("a count of billions was believed")
		}
		binary.LittleEndian.PutUint32(garbage, 50) // a count that fits: any content is a row
		if got, err := parse(nil, garbage, f); err != nil || len(got) != 50 {
			t.Errorf("%d rows, %v", len(got), err)
		} else {
			targetsOf(Reading{Conns: got, Names: map[uint32]string{got[0].PID: "proc:x"}})
		}
	}
}

// show: "direction process peer port" → count.
func show(m map[Target]int64) map[string]int64 {
	out := map[string]int64{}
	for t, n := range m {
		out[fmt.Sprintf("%s %s %s %s", t.direction(), t.Process, t.peer(), t.port())] = n
	}
	return out
}

// targetsOf folds a reading that has none before it.
func targetsOf(r Reading) map[Target]int64 {
	m, _ := fold(r, nil)
	return m
}

func TestFold(t *testing.T) {
	names := map[uint32]string{4: procSystem, 10: "iis:orders", 11: "iis:orders", 20: "svc:Queue", 30: "proc:app.exe", 31: "proc:other.exe", 90: "proc:coremetry-agent.exe", 91: "proc:coremetry-agent.exe"}
	state := func(c Conn, s uint32) Conn { c.State = s; return c }
	for name, c := range map[string]struct {
		conns []Conn
		want  map[string]int64
	}{
		"out: the local port does not count, two processes of one pool are one": {
			[]Conn{conn("10.0.0.7:50001", "10.0.0.12:1521", 10), conn("10.0.0.7:50002", "10.0.0.12:1521", 10), conn("10.0.0.7:50003", "10.0.0.12:1521", 11)},
			map[string]int64{"out iis:orders 10.0.0.12 1521": 3}},
		"in: the port of the client does not count": {
			[]Conn{listening("0.0.0.0:5672", 20), conn("10.0.0.7:5672", "10.0.0.40:50001", 20), conn("10.0.0.7:5672", "10.0.0.40:50002", 20)},
			map[string]int64{"in svc:Queue 10.0.0.40 5672": 2}},
		"dynamic ports of the peer are one": {
			[]Conn{conn("10.0.0.7:50001", "10.0.0.12:49152", 30), conn("10.0.0.7:50002", "10.0.0.12:65535", 30), conn("10.0.0.7:50003", "10.0.0.12:49151", 30)},
			map[string]int64{"out proc:app.exe 10.0.0.12 dynamic": 2, "out proc:app.exe 10.0.0.12 49151": 1}},
		"only connections that exist": {
			[]Conn{state(conn("10.0.0.7:50001", "10.0.0.12:80", 30), 3), state(conn("10.0.0.7:50002", "10.0.0.12:80", 30), 6), state(conn("10.0.0.7:50003", "10.0.0.12:80", 0), 11),
				conn("10.0.0.7:50004", "10.0.0.12:80", 0), state(conn("10.0.0.7:50005", "10.0.0.12:80", 30), stateCloseWait)},
			map[string]int64{"out proc:app.exe 10.0.0.12 80": 1}},
		"the server with itself": {
			[]Conn{listening("0.0.0.0:80", 30), conn("127.0.0.1:50001", "127.0.0.1:80", 31), conn("[::1]:50001", "[::1]:80", 31), conn("10.0.0.7:50001", "10.0.0.8:80", 31),
				conn("10.0.0.8:80", "10.0.0.7:50001", 30)},
			map[string]int64{"in proc:app.exe  80": 0}},
		"the agent and its Collector": {
			[]Conn{listening("0.0.0.0:4317", 91), conn("10.0.0.7:4317", "10.0.0.40:50001", 91), conn("10.0.0.7:50001", "10.0.0.12:4317", 90), conn("10.0.0.7:50002", "10.0.0.12:4317", 91)},
			map[string]int64{}},
		"IIS is behind HTTP.sys, SMB is not IIS": {
			[]Conn{listening("0.0.0.0:80", 4), listening("[::]:80", 4), listening("0.0.0.0:445", 4), listening("10.0.0.7:139", 4), conn("10.0.0.7:80", "10.0.0.40:50001", 4),
				conn("10.0.0.7:445", "10.0.0.41:50001", 4), conn("10.0.0.7:50001", "10.0.0.13:445", 4)},
			map[string]int64{"in sys:http.sys 10.0.0.40 80": 1, "in proc:system 10.0.0.41 445": 1, "in proc:system  139": 0, "out proc:system 10.0.0.13 445": 1}},
		"a listener on one address is not one on all": {
			[]Conn{listening("10.0.0.7:8080", 30), conn("10.0.0.7:8080", "10.0.0.40:50001", 30), conn("10.0.0.8:8080", "10.0.0.12:1433", 31)},
			map[string]int64{"in proc:app.exe 10.0.0.40 8080": 1, "out proc:other.exe 10.0.0.12 1433": 1}},
		"one address before all addresses": {
			[]Conn{listening("0.0.0.0:8080", 30), listening("10.0.0.7:8080", 31), conn("10.0.0.7:8080", "10.0.0.40:50001", 99), conn("10.0.0.8:8080", "10.0.0.40:50001", 99)},
			map[string]int64{"in proc:other.exe 10.0.0.40 8080": 1, "in proc:app.exe 10.0.0.40 8080": 1}},
		"IPv4 on a socket for all IPv6 addresses": {
			[]Conn{listening("[::]:8080", 30), conn("10.0.0.7:8080", "10.0.0.40:50001", 30)},
			map[string]int64{"in proc:app.exe 10.0.0.40 8080": 1}},
		"IPv6 not on one for IPv4": {
			[]Conn{listening("0.0.0.0:8080", 30), conn("[fd00::7]:8080", "[fd00::40]:389", 31)},
			map[string]int64{"in proc:app.exe  8080": 0, "out proc:other.exe fd00::40 389": 1}},
		"accepted by a listener nobody saw: the port of a client is no port": {
			[]Conn{conn("10.0.0.7:5001", "10.0.0.40:33000", 30), conn("10.0.0.7:5002", "10.0.0.40:33001", 30), conn("10.0.0.7:50001", "10.0.0.12:33060", 30), conn("10.0.0.7:5003", "10.0.0.12:32767", 30)},
			map[string]int64{"out proc:app.exe 10.0.0.40 dynamic": 2, "out proc:app.exe 10.0.0.12 33060": 1, "out proc:app.exe 10.0.0.12 32767": 1}},
		"only this server can connect to a loopback listener": {
			[]Conn{listening("127.0.0.1:9000", 30), listening("[::1]:9000", 30)}, map[string]int64{}},
		"a process that is gone": {
			[]Conn{listening("0.0.0.0:81", 99), conn("10.0.0.7:81", "10.0.0.40:50001", 99), conn("10.0.0.7:50001", "10.0.0.12:80", 99)}, map[string]int64{}},
	} {
		t.Run(name, func(t *testing.T) {
			for range 3 { // the order of the rows and of the maps says nothing
				if got := show(targetsOf(Reading{Conns: c.conns, Names: names, Own: map[uint32]bool{90: true, 91: true}})); !maps.Equal(got, c.want) {
					t.Errorf("%v\nwant %v", got, c.want)
				}
				slices.Reverse(c.conns)
			}
		})
	}
}

// A connection that was accepted stays incoming when nobody listens any more.
func TestFoldAfterTheListener(t *testing.T) {
	names := map[uint32]string{10: "svc:Queue", 11: "proc:worker.exe"}
	c := conn("10.0.0.7:50010", "10.0.0.40:33000", 11)
	_, was := fold(Reading{Conns: []Conn{listening("0.0.0.0:50010", 10), c}, Names: names}, nil)
	want := map[string]int64{"in svc:Queue 10.0.0.40 50010": 1}
	for range 3 { // the process that listened is gone, the worker has the connection
		var got map[Target]int64
		got, was = fold(Reading{Conns: []Conn{c}, Names: map[uint32]string{11: "proc:worker.exe"}}, was)
		if !maps.Equal(show(got), want) || len(was) != 1 {
			t.Fatalf("%v, remembered %v", show(got), was)
		}
	}
	// Closed. The port is given out again, for a connection of this server.
	_, was = fold(Reading{Names: names}, was)
	got, _ := fold(Reading{Conns: []Conn{conn("10.0.0.7:50010", "10.0.0.12:1521", 11)}, Names: names}, was)
	if want := map[string]int64{"out proc:worker.exe 10.0.0.12 1521": 1}; len(was) != 0 || !maps.Equal(show(got), want) {
		t.Errorf("%v, remembered %v", show(got), was)
	}
}

func TestServicesOfFailedReading(t *testing.T) {
	procs := map[uint32]Proc{1: {Exe: "a.exe"}, 2: {Exe: "b.exe"}, 3: {Exe: "c.exe"}}
	failed := errors.New("access denied")
	var h hosted
	for i := range waitForLists {
		if _, ok := h.take(nil, failed, procs); ok {
			t.Fatalf("failure %d: a reading without names was used", i+1)
		}
	}
	if by, ok := h.take(nil, failed, procs); !ok || len(by) != 0 {
		t.Errorf("no list ever: %v %v", by, ok)
	}
	h = hosted{}
	all := map[uint32][]string{1: {"A"}, 2: {"B"}, 3: {"C"}}
	if by, ok := h.take(maps.Clone(all), nil, procs); !ok || !reflect.DeepEqual(by, all) {
		t.Errorf("read: %v %v", by, ok)
	}
	later := map[uint32]Proc{1: {Exe: "a.exe"}, 2: {Exe: "other.exe"}} // 3 ended
	want := map[uint32][]string{1: {"A"}}
	for _, now := range []map[uint32]Proc{later, procs} { // the numbers come back: not those processes
		if by, ok := h.take(nil, failed, now); !ok || !reflect.DeepEqual(by, want) {
			t.Errorf("failed: %v %v", by, ok)
		}
	}
	if by, ok := h.take(map[uint32][]string{}, nil, procs); !ok || len(by) != 0 {
		t.Errorf("read again: %v %v", by, ok)
	}
}

// A failed IPv6 table must not turn the clients of a port into peers.
func TestTableOfFailedReading(t *testing.T) {
	names, failed := map[uint32]string{10: "svc:web"}, errors.New("no memory")
	v4 := []Conn{conn("10.0.0.7:443", "10.0.0.40:50001", 10)}
	v6 := []Conn{{Local: addr("[::]:443"), Remote: addr("[::]:0"), State: stateListen, PID: 10}, conn("[fd00::7]:443", "[fd00::9]:50001", 10)}
	var h heard
	for i := range waitForLists {
		if _, ok := h.take(nil, failed); ok {
			t.Fatalf("failure %d: half a reading was used", i+1)
		}
	}
	if got, ok := h.take(nil, failed); !ok || len(got) != 0 {
		t.Errorf("no table ever: %v %v", got, ok)
	}
	if got, ok := h.take(v6, nil); !ok || !reflect.DeepEqual(got, v6) {
		t.Errorf("read: %v %v", got, ok)
	}
	for range 2 * waitForLists {
		got, ok := h.take(nil, failed)
		if !ok || !reflect.DeepEqual(got, v6[:1]) {
			t.Fatalf("failed: %v %v", got, ok)
		}
		cur, _ := fold(Reading{Conns: append(slices.Clone(v4), got...), Names: names}, nil)
		want := map[Target]int64{{In: true, Process: "svc:web", Peer: netip.MustParseAddr("10.0.0.40"), Port: 443}: 1}
		if !reflect.DeepEqual(cur, want) {
			t.Fatalf("targets %v", show(cur))
		}
	}
	if got, ok := h.take(nil, nil); !ok || len(got) != 0 {
		t.Errorf("nobody listens any more: %v %v", got, ok)
	}
	if got, _ := h.take(nil, failed); len(got) != 0 {
		t.Errorf("an older table came back: %v", got)
	}
}

func TestReused(t *testing.T) {
	const table, now = 1000, 1010
	for name, c := range map[string]struct {
		started, now int64
		want         bool
	}{
		"before the table":                       {900, now, false},
		"after the table":                        {1005, now, true},
		"just now":                               {now, now, true},
		"clock set back since the start":         {5000, now, false},
		"clock set back while the table is read": {1005, 500, false},
	} {
		if got := reused(c.started, table, c.now); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestNames(t *testing.T) {
	procs := map[uint32]Proc{4: {Exe: "System"}, 5: {Exe: "w3wp.exe"}, 6: {Exe: "W3WP.EXE"}, 7: {Exe: "w3wp.exe"}, 8: {Exe: "svchost.exe"}, 9: {Exe: "Queue.exe"}, 10: {Exe: "svchost.exe"}, 11: {Exe: "Java.EXE"}}
	services := map[uint32][]string{8: {"Dnscache"}, 9: {"Queue", "QueueAdmin"}, 10: {""}}
	var conns []Conn
	for pid := range uint32(13) {
		conns = append(conns, Conn{PID: pid}, Conn{PID: pid})
	}
	got := nameAll(conns, procs, services, func(pid uint32) (string, bool) {
		return map[uint32]string{5: "Payments Api"}[pid], pid != 7
	})
	maps.DeleteFunc(got, func(_ uint32, n string) bool { return n == "" })
	want := map[uint32]string{4: "proc:system", 5: "iis:Payments Api", 6: "proc:w3wp.exe", 8: "svc:Dnscache", 9: "proc:queue.exe", 10: "proc:svchost.exe", 11: "proc:java.exe"}
	if !maps.Equal(got, want) {
		t.Errorf("%v\nwant %v", got, want)
	}
}

func TestOwnPIDs(t *testing.T) {
	procs := map[uint32]Proc{1: {Exe: "services.exe"}, 2: {Exe: "coremetry-agent.exe", Parent: 1}, 3: {Exe: "Coremetry-Agent.exe", Parent: 2}, 5: {Exe: "coremetry-agent.exe", Parent: 77}}
	for self, want := range map[uint32]map[uint32]bool{3: {3: true, 2: true}, 2: {2: true}, 5: {5: true}, 9: {9: true}} {
		if got := ownPIDs(procs, self); !maps.Equal(got, want) {
			t.Errorf("%d: %v", self, got)
		}
	}
}

func TestPoolsOfReusedPID(t *testing.T) {
	c, reads := pools{}, 0
	ask := func(started int64, pool string, err error) string {
		return c.of(7, started, func() (string, error) { reads++; return pool, err })
	}
	if a, b := ask(1, "orders", nil), ask(1, "never read", nil); a != "orders" || b != "orders" || reads != 1 {
		t.Errorf("%q %q after %d reads", a, b, reads)
	}
	if got := ask(2, "payments", nil); got != "payments" {
		t.Errorf("another process with the number: %q", got)
	}
	if got := ask(3, "", errors.New("access denied")); got != "" || len(c) != 0 {
		t.Errorf("unreadable: %q, kept %v", got, c)
	}
	if got := ask(3, "stock", nil); got != "stock" {
		t.Errorf("readable again: %q", got)
	}
	c.forget(map[uint32]Proc{8: {}})
	if len(c) != 0 {
		t.Errorf("ended, still there: %v", c)
	}
}

func out(process string, peer int, port uint16) Target {
	return Target{Process: process, Peer: netip.AddrFrom4([4]byte{10, 1, byte(peer >> 8), byte(peer)}), Port: port}
}

func client(process string, peer int, port uint16) Target {
	t := out(process, peer, port)
	t.In = true
	return t
}

var t0 = time.Unix(1_800_000_000, 0)

func (b book) targets() []Target { return slices.SortedFunc(maps.Keys(b), Target.compare) }

func TestLimitsPerPort(t *testing.T) {
	b, cur := book{}, map[Target]int64{}
	for i := range 60 {
		cur[out("proc:a", i, 443)] = int64(100 - i)
	}
	for i := range 23 {
		cur[client("proc:a", i, 80)] = 1
	}
	cur[out("proc:a", 1, 444)] = 1 // another port, a limit of its own
	if l := b.note(cur, t0); l != (left{}) {
		t.Errorf("left out %+v", l)
	}
	rest, clients := out("proc:a", 0, 443).other(), client("proc:a", 0, 80).other()
	if len(b) != 50+1+1+20+1 || b[rest] == nil || b[rest].max != 50+49+48+47+46+45+44+43+42+41 || b[clients] == nil || b[clients].max != 3 {
		t.Errorf("%d series, other %+v, clients %+v", len(b), b[rest], b[clients])
	}
	// The counts turn around: who has a place keeps it.
	before := b.targets()
	for i := range 60 {
		cur[out("proc:a", i, 443)] = int64(i + 1)
	}
	b.note(cur, t0.Add(time.Minute))
	if !slices.Equal(before, b.targets()) {
		t.Error("other series than before")
	}
	// A place is free when its target was not seen for an hour, not before.
	delete(cur, out("proc:a", 0, 443))
	b.note(cur, t0.Add(60*time.Minute))
	if !slices.Equal(before, b.targets()) {
		t.Error("a place was given away after 59 minutes")
	}
	b.note(cur, t0.Add(61*time.Minute))
	if b[out("proc:a", 0, 443)] != nil || b[out("proc:a", 59, 443)] == nil {
		t.Error("the free place did not go to the peer with the most connections")
	}
}

func TestLimitsPerServer(t *testing.T) {
	cur := map[Target]int64{}
	for p := range 40 {
		for i := range 5 {
			cur[out(fmt.Sprintf("proc:%02d", p), i, 443)] = 1
			cur[client(fmt.Sprintf("proc:%02d", p), i, 80)] = 1
		}
	}
	for i := range 55 { // needs a place for its "other" too
		cur[out("proc:big", i, 443)] = 9
	}
	first := book{}
	l := first.note(cur, t0)
	if len(first) != maxOut+maxIn || l != (left{out: 200 + 51 - maxOut, in: 200 - maxIn}) || first[out("proc:big", 0, 443).other()] == nil {
		t.Errorf("%d series, left out %+v", len(first), l)
	}
	for range 5 {
		b := book{}
		if b.note(cur, t0); !slices.Equal(b.targets(), first.targets()) {
			t.Fatal("the choice is another one each time")
		}
	}
	// Hours of ever new targets: never more than the limit.
	for m := range 300 {
		now := map[Target]int64{}
		for i := range 400 {
			now[out(fmt.Sprintf("proc:%d", m%7), m*400+i, uint16(1+i%9))] = int64(i)
			now[client("proc:x", m*400+i, uint16(1+i%90))] = 1
		}
		first.note(now, t0.Add(time.Duration(m)*time.Minute))
		used := left{}
		for t := range first {
			*used.of(t)++
		}
		if used.out > maxOut || used.in > maxIn {
			t.Fatalf("minute %d: %+v", m, used)
		}
	}
}

// Without a place of its own a peer goes to the "other" of its port when there is one.
func TestFullServerUsesOther(t *testing.T) {
	b, cur := book{}, map[Target]int64{}
	for i := range 52 {
		cur[out("proc:a", i, 443)] = 5
	}
	for i := range maxOut - 51 {
		cur[out(fmt.Sprintf("proc:%03d", i), 1, 443)] = 1
	}
	if l := b.note(cur, t0); len(b) != maxOut || l != (left{}) {
		t.Fatalf("%d series, left out %+v", len(b), l)
	}
	b.note(cur, t0.Add(time.Minute))
	delete(b, out("proc:a", 0, 443)) // 49 peers, and the free place goes to somebody larger
	cur[out("proc:new", 1, 443)] = 9
	if l := b.note(cur, t0.Add(2*time.Minute)); l != (left{}) || b[out("proc:new", 1, 443)] == nil || b[out("proc:a", 0, 443)] != nil {
		t.Errorf("left out %+v", l)
	}
}

// Ports nobody is connected to give their places to clients.
func TestIdlePortsMakeRoom(t *testing.T) {
	b, cur := book{}, map[Target]int64{}
	for i := range maxIn {
		cur[client("proc:idle", 0, uint16(1000+i)).group()] = 0
	}
	if l := b.note(cur, t0); l != (left{}) || len(b) != maxIn {
		t.Fatalf("%d series, left out %+v", len(b), l)
	}
	delete(cur, client("proc:idle", 0, 1000).group()) // closed: the first to go
	for i := range 25 {
		cur[client("proc:web", i, 443)] = 100
	}
	// 20 clients and their "other" need 21 places; 20 of those ports are still open.
	for m := 1; m < 5; m++ {
		l := b.note(cur, t0.Add(time.Duration(m)*time.Minute))
		if l != (left{idle: 20}) || len(b) != maxIn || b[client("proc:web", 0, 443).other()] == nil || b[client("proc:web", 19, 443)] == nil ||
			b[client("proc:idle", 0, 1000).group()] != nil || b[client("proc:idle", 0, 1001).group()] == nil {
			t.Fatalf("minute %d: %d series, left out %+v", m, len(b), l)
		}
	}
	// A client is no reason for another client to go.
	for i := range 60 {
		cur[client(fmt.Sprintf("proc:%02d", i), 1, 80)] = 1000
	}
	if b.note(cur, t0.Add(5*time.Minute)); b[client("proc:web", 0, 443)] == nil || len(b) != maxIn {
		t.Errorf("%d series, the first client is gone", len(b))
	}
}

// "Nobody" is not said about a port that has a client.
func TestIdlePortGetsClient(t *testing.T) {
	b, z := book{}, client("proc:a", 1, 80)
	for m := range 30 {
		cur := map[Target]int64{z.group(): 0}
		if m >= 4 {
			cur = map[Target]int64{z: 3}
		}
		now := t0.Add(time.Duration(m) * time.Minute)
		b.note(cur, now)
		due := b.due(now, 30*time.Second)
		if m > 0 && slices.Contains(due, z.group()) || m >= 4 && len(b) != 1 {
			t.Errorf("minute %d: sent %+v, %d series", m, due, len(b))
		}
		b.done(due, now)
	}
}

func TestSendingTimes(t *testing.T) {
	b, now := book{}, t0
	a, z := out("proc:a", 1, 443), client("proc:a", 1, 80)
	tick := func(cur map[Target]int64, taken bool) map[string]int64 {
		b.note(cur, now)
		due := b.due(now, 30*time.Second)
		got := map[Target]int64{}
		for _, t := range due {
			got[t] = b[t].max
		}
		if taken {
			b.done(due, now)
		}
		now = now.Add(time.Minute)
		return show(got)
	}
	check := func(what string, got, want map[string]int64) {
		t.Helper()
		if !maps.Equal(got, want) {
			t.Errorf("%s: %v, want %v", what, got, want)
		}
	}
	const as, zs, none = "out proc:a 10.1.0.1 443", "in proc:a 10.1.0.1 80", "in proc:a  80"
	check("new", tick(map[Target]int64{a: 2}, true), map[string]int64{as: 2})
	check("known", tick(map[Target]int64{a: 9}, true), nil)
	check("another new", tick(map[Target]int64{a: 1, z: 1}, true), map[string]int64{zs: 1})
	check("known", tick(map[Target]int64{a: 1, z: 1}, true), nil)
	check("known", tick(map[Target]int64{a: 1, z: 1}, true), nil)
	check("refused", tick(map[Target]int64{a: 1, z: 1}, false), map[string]int64{as: 9})
	check("again, the largest", tick(map[Target]int64{a: 1, z: 1}, true), map[string]int64{as: 9})
	check("the client left, the port waits", tick(map[Target]int64{a: 1, z.group(): 0}, true), map[string]int64{zs: 1})
	for range 3 {
		check("the client was just there", tick(map[Target]int64{z.group(): 0}, true), nil)
	}
	check("nobody for five minutes, and the last a had to tell", tick(map[Target]int64{z.group(): 0}, true), map[string]int64{none: 0, as: 1})
	for range 20 {
		check("all gone", tick(nil, true), nil)
	}
	check("a is back, on its place", tick(map[Target]int64{a: 4}, true), map[string]int64{as: 4})
}

// The acceptance of slice 1 without Windows' own call: 10,000 rows with
// 10,000 different peers, from the bytes to the book. The table that comes from
// Windows is in read_windows_test.go.
func TestTenThousandRows(t *testing.T) {
	var rows []Conn
	names := map[uint32]string{}
	for i := range 10_000 {
		pid := uint32(100 + i%40)
		names[pid] = fmt.Sprintf("proc:%d.exe", pid)
		rows = append(rows, Conn{Local: addr("[fd00::7]:50000"), Remote: netip.AddrPortFrom(netip.AddrFrom16([16]byte{0xfd, 1, 14: byte(i >> 8), 15: byte(i)}), 443), State: stateEstablished, PID: pid})
	}
	table := raw(row6, rows...)
	for _, c := range []struct {
		in     []Conn
		series int
	}{{nil, maxOut}, {[]Conn{listening("[::]:50000", 100)}, maxClients + 1}} { // outgoing; clients of one port
		b, was := book{}, accepted(nil)
		measure(t, func() {
			conns, err := parse(slices.Clone(c.in), table, row6)
			if err != nil {
				t.Fatal(err)
			}
			var cur map[Target]int64
			cur, was = fold(Reading{Conns: conns, Names: names}, was)
			if b.note(cur, t0); len(cur) != 10_000 || len(b) != c.series {
				t.Fatalf("%d targets, %d series", len(cur), len(b))
			}
		})
	}
}

// measure holds a reading to the limits of the design: 200 ms and 20 MB. All
// that is allocated counts, freed or not, so the real peak is lower. The best
// of five: other tests run on the machine. The race detector makes it several
// times slower, so the 200 ms are checked without it (its own step in ci.yml).
func measure(t *testing.T, read func()) {
	t.Helper()
	best, most := time.Hour, uint64(0)
	for range 5 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		read()
		best = min(best, time.Since(start))
		runtime.ReadMemStats(&after)
		most = max(most, after.TotalAlloc-before.TotalAlloc)
	}
	t.Logf("one reading: %v, %.1f MB allocated", best, float64(most)/1e6)
	if best > mostTime || most > 20e6 {
		t.Errorf("one reading: %v, %d bytes", best, most)
	}
}

func TestTargetText(t *testing.T) {
	got := []string{}
	for _, x := range []Target{out("p", 1, 0), out("p", 1, 80).other(), client("p", 1, 80).group()} {
		got = append(got, strings.Join([]string{x.direction(), x.peer(), x.port()}, "|"))
	}
	if want := []string{"out|10.1.0.1|dynamic", "out|other|80", "in||80"}; !reflect.DeepEqual(got, want) {
		t.Errorf("%q", got)
	}
}
