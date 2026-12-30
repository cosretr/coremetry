package netconn

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"slices"
)

// TCP states as Windows numbers them (MIB_TCP_STATE), those that count here.
const (
	stateListen      = 2
	stateEstablished = 5
	stateCloseWait   = 8
)

// Conn is one row of the TCP table; Remote means nothing for a listener.
type Conn struct {
	Local, Remote netip.AddrPort
	State, PID    uint32
}

// row is where the fields of a table of GetExtendedTcpTable stand
// (TCP_TABLE_OWNER_PID_ALL): a count of rows, then the rows.
type row struct{ size, addr, state, local, localPort, remote, remotePort, pid int }

var (
	row4 = row{size: 24, addr: 4, state: 0, local: 4, localPort: 8, remote: 12, remotePort: 16, pid: 20}
	row6 = row{size: 56, addr: 16, state: 48, local: 0, localPort: 20, remote: 24, remotePort: 44, pid: 52}
)

// parse adds the rows of the table in b to conns. The count in the table is
// checked against b: nothing behind it is read, and no part of a broken table
// is used. An IPv4 address inside an IPv6 one becomes IPv4. The scope of a
// link-local address is left out: it is a number that changes with the adapters.
func parse(conns []Conn, b []byte, f row) ([]Conn, error) {
	if len(b) < 4 {
		return conns, fmt.Errorf("the table has %d bytes", len(b))
	}
	n := uint64(binary.LittleEndian.Uint32(b))
	if b = b[4:]; n > uint64(len(b)/f.size) {
		return conns, fmt.Errorf("the table says %d rows and has room for %d", n, len(b)/f.size)
	}
	conns = slices.Grow(conns, int(n))
	for ; n > 0; n-- {
		r := b[:f.size]
		b = b[f.size:]
		at := func(addr, port int) netip.AddrPort {
			ip, _ := netip.AddrFromSlice(r[addr : addr+f.addr])
			return netip.AddrPortFrom(ip.Unmap(), binary.BigEndian.Uint16(r[port:])) // network order, in the lower half
		}
		conns = append(conns, Conn{Local: at(f.local, f.localPort), Remote: at(f.remote, f.remotePort),
			State: binary.LittleEndian.Uint32(r[f.state:]), PID: binary.LittleEndian.Uint32(r[f.pid:])})
	}
	return conns, nil
}
