// Package netconn says which process of this server talks to which address and
// port (docs/agent/baglanti-haritasi-tasarim.md). It only reads: the TCP table,
// the list of processes and the list of services. A command line is looked at
// for the name of an IIS pool and never leaves this package.
//
// This file and book.go are the decisions and have no Windows calls.
package netconn

import (
	"cmp"
	"net/netip"
	"strconv"
	"strings"
)

// dynamicPort — from here on Windows gives ports out as they come (RPC): a
// number that is another one after every restart would be a new series each time.
const dynamicPort = 49152

// linuxDynamicPort — from here on Linux does.
const linuxDynamicPort = 32768

// systemPID is the Windows kernel. It listens for HTTP.sys, which serves IIS
// but also WinRM and others, and for the services below.
const systemPID = 4

const (
	procSystem = "proc:system"
	// procHTTP — the traffic IIS gets is taken by HTTP.sys and not by a pool.
	procHTTP = "sys:http.sys"
)

// kernelPorts — listeners of the kernel that are not HTTP.sys: portmapper,
// NetBIOS, SMB, PPTP, NFS.
var kernelPorts = map[uint16]bool{111: true, 139: true, 445: true, 1723: true, 2049: true}

// Reading is one look at the server.
type Reading struct {
	Conns []Conn
	Names map[uint32]string // by PID; a process that ended since has none
	Own   map[uint32]bool   // the agent and its Collector
	// Missing — what could not be read; the rest counts.
	Missing error
}

// Target is what one series is about.
type Target struct {
	In      bool
	Process string
	Peer    netip.Addr // zero: nobody is connected to the port
	Other   bool       // the peers that got no series of their own
	Port    uint16     // out: of the peer; in: of this server; 0 = dynamic
}

func (t Target) direction() string {
	if t.In {
		return "in"
	}
	return "out"
}

func (t Target) peer() string {
	switch {
	case t.Other:
		return "other"
	case t.empty():
		return ""
	}
	return t.Peer.String()
}

func (t Target) port() string {
	if t.Port == 0 {
		return "dynamic"
	}
	return strconv.Itoa(int(t.Port))
}

func (t Target) empty() bool { return !t.Other && !t.Peer.IsValid() }

// group — the target without its peer: what the limits per port count.
func (t Target) group() Target { t.Peer, t.Other = netip.Addr{}, false; return t }

func (t Target) other() Target { t.Peer, t.Other = netip.Addr{}, true; return t }

func (t Target) compare(o Target) int {
	order := func(a, b bool) int {
		switch {
		case a == b:
			return 0
		case a:
			return 1
		}
		return -1
	}
	return cmp.Or(order(t.In, o.In), strings.Compare(t.Process, o.Process), cmp.Compare(t.Port, o.Port),
		order(t.Other, o.Other), t.Peer.Compare(o.Peer))
}

// listeners: who listens where, by address and port.
type listeners map[netip.AddrPort][]uint32

// owner — the process that listens for a connection on local: on that very
// address before all addresses. A socket on all IPv6 addresses can take IPv4 too.
func (l listeners) owner(local netip.AddrPort, pid uint32, names map[uint32]string) (uint32, bool) {
	where := []netip.Addr{local.Addr(), netip.IPv4Unspecified(), netip.IPv6Unspecified()}
	if !local.Addr().Is4() {
		where = []netip.Addr{local.Addr(), netip.IPv6Unspecified()}
	}
	for _, a := range where {
		pids := l[netip.AddrPortFrom(a, local.Port())]
		if len(pids) == 0 {
			continue
		}
		best := pids[0]
		for _, p := range pids {
			if p == pid {
				return p, true
			}
			if c := strings.Compare(names[p], names[best]); c < 0 || c == 0 && p < best {
				best = p
			}
		}
		return best, true
	}
	return 0, false
}

// accepted has the connections somebody made to this server and the name of
// the process that listened: they stay incoming when it stops listening, while
// they drain or because it listens for one connection only.
type accepted map[ends]string

type ends struct{ local, remote netip.AddrPort }

// fold makes the targets of a reading and counts the connections of each. was
// is what the reading before returned.
//
// Counted are ESTABLISHED and CLOSE_WAIT: in both the process still holds the
// connection, and one that piles up in CLOSE_WAIT is worth seeing. The states
// before are no connection yet, those after belong to nobody (PID 0).
func fold(r Reading, was accepted) (map[Target]int64, accepted) {
	listen, own := listeners{}, map[netip.Addr]bool{}
	for _, c := range r.Conns {
		// An address this server talks from is its own.
		if a := c.Local.Addr(); !a.IsUnspecified() {
			own[a] = true
		}
		if c.State == stateListen {
			listen[c.Local] = append(listen[c.Local], c.PID)
		}
	}
	out, is := map[Target]int64{}, accepted{}
	served := map[Target]bool{} // ports with a client
	in := func(pid uint32, port uint16) (Target, bool) {
		name := r.Names[pid]
		if pid == systemPID && !kernelPorts[port] {
			name = procHTTP
		}
		return Target{In: true, Process: name, Port: port}, name != "" && !r.Own[pid]
	}
	client := func(t Target, c Conn) {
		is[ends{c.Local, c.Remote}] = t.Process
		served[t] = true
		t.Peer = c.Remote.Addr()
		out[t]++
	}
	for _, c := range r.Conns {
		peer := c.Remote.Addr()
		if c.State != stateEstablished && c.State != stateCloseWait || c.PID == 0 || r.Own[c.PID] ||
			c.Remote.Port() == 0 || !peer.IsValid() || peer.IsUnspecified() || peer.IsLoopback() || own[peer] {
			continue
		}
		if pid, ok := listen.owner(c.Local, c.PID, r.Names); ok {
			if t, ok := in(pid, c.Local.Port()); ok {
				client(t, c)
			}
			continue
		}
		if name := was[ends{c.Local, c.Remote}]; name != "" {
			client(Target{In: true, Process: name, Port: c.Local.Port()}, c)
			continue
		}
		t := Target{Process: r.Names[c.PID], Peer: peer, Port: c.Remote.Port()}
		// A local port that Windows did not give out is most likely one that was
		// listened on between two readings, so the port of the peer is the one of
		// a client: another one with every connection.
		if t.Port >= dynamicPort || t.Port >= linuxDynamicPort && c.Local.Port() < dynamicPort {
			t.Port = 0
		}
		if t.Process != "" {
			out[t]++
		}
	}
	for at, pids := range listen {
		if at.Addr().IsLoopback() { // nobody else can connect to it
			continue
		}
		for _, pid := range pids {
			if t, ok := in(pid, at.Port()); ok && !served[t] {
				out[t] = 0
			}
		}
	}
	return out, is
}

// Proc is one entry of the list of processes.
type Proc struct {
	Exe    string
	Parent uint32
}

// nameAll names every process with a row: iis:<pool>, svc:<service> when it is
// the only one in the process, else proc:<program>. pool is asked for a
// w3wp.exe: "" = not known, false = that process is not the one of the table.
func nameAll(conns []Conn, procs map[uint32]Proc, services map[uint32][]string, pool func(pid uint32) (string, bool)) map[uint32]string {
	out := map[uint32]string{}
	for _, c := range conns {
		if _, done := out[c.PID]; done || c.PID == 0 {
			continue
		}
		p, ok := procs[c.PID]
		if out[c.PID] = ""; !ok || p.Exe == "" {
			continue
		}
		exe := strings.ToLower(p.Exe) // as whoever started it wrote it
		if c.PID == systemPID {
			out[c.PID] = procSystem
			continue
		}
		if exe == "w3wp.exe" {
			name, ok := pool(c.PID)
			if !ok {
				continue
			}
			if name != "" {
				out[c.PID] = "iis:" + name
				continue
			}
		}
		out[c.PID] = "proc:" + exe
		if s := services[c.PID]; len(s) == 1 && s[0] != "" {
			out[c.PID] = "svc:" + s[0]
		}
	}
	return out
}

// ownPIDs — this Collector, and the agent that started it: the same program.
// Another parent is a shell, or a process that got the number of an agent that
// is gone.
func ownPIDs(procs map[uint32]Proc, self uint32) map[uint32]bool {
	me, own := procs[self], map[uint32]bool{self: true}
	if up, ok := procs[me.Parent]; ok && strings.EqualFold(up.Exe, me.Exe) {
		own[me.Parent] = true
	}
	return own
}

// hosted remembers the last list of services. Without it one failed call would
// give every service the name of its program: new series that hold the places
// of the real ones for an hour.
type hosted struct {
	by     map[uint32][]string // nil = never read
	exe    map[uint32]string   // of the processes in by
	failed int                 // readings before the first list
}

// waitForLists — so many readings are left out while there was no list yet;
// then it has to do without: the programs name the processes, and one table
// of addresses is all there is.
const waitForLists = 5

// heard remembers who listened in the last good table of one address family. A
// socket on all IPv6 addresses takes IPv4 clients too: without its row each of
// them would look like a peer this server connected to.
type heard struct {
	last   []Conn
	ok     bool // there was a good table
	failed int  // readings before it
}

// take returns the rows of the family: those just read or, when that failed,
// the last listeners. False: there never was a table, and the next reading may
// have one.
func (h *heard) take(read []Conn, err error) ([]Conn, bool) {
	if err != nil {
		if !h.ok {
			h.failed++
		}
		return h.last, h.ok || h.failed > waitForLists
	}
	h.last, h.ok = h.last[:0], true
	for _, c := range read {
		if c.State == stateListen {
			h.last = append(h.last, c)
		}
	}
	return read, true
}

// take returns the services to name processes with: those just read or, when
// that failed, the last ones whose process still runs the same program. False:
// there never was a list, and the next reading may have one.
func (h *hosted) take(by map[uint32][]string, err error, procs map[uint32]Proc) (map[uint32][]string, bool) {
	if err == nil {
		h.by, h.exe = by, map[uint32]string{}
		for pid := range by {
			h.exe[pid] = procs[pid].Exe
		}
		return by, true
	}
	if h.by == nil {
		h.failed++
		return nil, h.failed > waitForLists
	}
	for pid := range h.by { // for good: the number may come back
		if p, ok := procs[pid]; !ok || p.Exe != h.exe[pid] {
			delete(h.by, pid)
		}
	}
	return h.by, true
}

// reused — a process that started between the table and now got the number of
// one that is in the table. A start later than now says that the clock was set
// back since, and nothing about the process.
func reused(started, table, now int64) bool { return started > table && started <= now }

// pools remembers the pool of a w3wp.exe, the only name that needs a look into
// the process. Windows gives numbers of ended processes out again, so the time
// the process started is part of the key. The list of processes does not have
// it.
type pools map[uint32]pooled

type pooled struct {
	started int64
	pool    string // "" = not one of IIS
}

func (c pools) of(pid uint32, started int64, read func() (string, error)) string {
	if p, ok := c[pid]; ok && p.started == started {
		return p.pool
	}
	delete(c, pid)
	pool, err := read()
	if err != nil {
		return "" // asked again with the next reading
	}
	c[pid] = pooled{started, pool}
	return pool
}

// forget drops the processes that are gone.
func (c pools) forget(procs map[uint32]Proc) {
	for pid := range c {
		if _, ok := procs[pid]; !ok {
			delete(c, pid)
		}
	}
}
