package camaddr

import (
	"encoding/binary"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
)

// HostReserved lists this server's own addresses and its gateways. It is read
// on each check because addresses change while the server runs.
func HostReserved() []netip.Addr {
	var out []netip.Addr
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if prefix, err := netip.ParsePrefix(a.String()); err == nil {
				out = append(out, prefix.Addr().Unmap())
			}
		}
	}
	// Linux only. Elsewhere the file is missing and only the subnet rule holds.
	if table, err := os.ReadFile("/proc/net/route"); err == nil {
		out = append(out, parseGateways(string(table))...)
	}
	return out
}

func parseGateways(table string) []netip.Addr {
	var out []netip.Addr
	for line := range strings.Lines(table) {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		n, err := strconv.ParseUint(fields[2], 16, 32)
		if err != nil || n == 0 {
			continue
		}
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], uint32(n))
		out = append(out, netip.AddrFrom4(b))
	}
	return out
}
