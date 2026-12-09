package main

import (
	"net"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// networkResolvers lists the DNS servers of the connections that are up and
// reach out (they have a gateway), as "ip:53": the Handshake engine asks them
// to carry a signed name's records when its own nameservers don't answer, as
// on a network that lets devices reach only its resolver (Dit, say). Kept 30
// seconds, since every lookup asks.
func networkResolvers() []string {
	resolversMu.Lock()
	defer resolversMu.Unlock()
	if time.Since(resolversAt) < 30*time.Second {
		return resolversCached
	}
	resolversCached, resolversAt = readResolvers(), time.Now()
	return resolversCached
}

var (
	resolversMu     sync.Mutex
	resolversAt     time.Time
	resolversCached []string
)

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

// usableResolver: not the loopback, not link-local (it would need its
// interface), not Windows' stale IPv6 defaults fec0:0:0:ffff::1-3
func usableResolver(ip net.IP) bool {
	if ip == nil || ip.IsUnspecified() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	if ip.To4() == nil && len(ip) == net.IPv6len && ip[0] == 0xfe && ip[1]&0xc0 == 0xc0 {
		return false // fec0::/10, site-local, deprecated
	}
	return true
}
