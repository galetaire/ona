package main

import (
	"net"
	"sync"
	"time"
)

// networkResolvers lists the network's DNS servers (readResolvers, each
// system's own), as "ip:53": the Handshake engine asks them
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

// usableResolver: not the loopback, not link-local (it would need its
// interface), not the stale IPv6 defaults fec0:0:0:ffff::1-3
func usableResolver(ip net.IP) bool {
	if ip == nil || ip.IsUnspecified() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	if ip.To4() == nil && len(ip) == net.IPv6len && ip[0] == 0xfe && ip[1]&0xc0 == 0xc0 {
		return false // fec0::/10, site-local, deprecated
	}
	return true
}
