package main

import (
	"net"
	"unsafe"

	"golang.org/x/sys/windows"
)

// readResolvers: the DNS servers of the connections that are up and have a
// gateway
func readResolvers() []string {
	size := uint32(15000)
	for range 3 {
		buf := make([]byte, size)
		first := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC,
			windows.GAA_FLAG_SKIP_ANYCAST|windows.GAA_FLAG_SKIP_MULTICAST|windows.GAA_FLAG_SKIP_FRIENDLY_NAME|windows.GAA_FLAG_INCLUDE_GATEWAYS,
			0, first, &size)
		if err == windows.ERROR_BUFFER_OVERFLOW {
			continue
		}
		if err != nil {
			return nil
		}
		var out []string
		seen := map[string]bool{}
		for a := first; a != nil; a = a.Next {
			if a.OperStatus != windows.IfOperStatusUp || a.IfType == windows.IF_TYPE_SOFTWARE_LOOPBACK || a.FirstGatewayAddress == nil {
				continue
			}
			for d := a.FirstDnsServerAddress; d != nil; d = d.Next {
				ip := d.Address.IP()
				if !usableResolver(ip) {
					continue
				}
				addr := net.JoinHostPort(ip.String(), "53")
				if !seen[addr] {
					seen[addr] = true
					out = append(out, addr)
				}
			}
		}
		return out
	}
	return nil
}
