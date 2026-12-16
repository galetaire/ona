package main

import (
	"bufio"
	"io"
	"net"
	"strings"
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

// parseResolvConf: the nameservers of a resolv.conf (Linux; the Mac's
// fallback)
func parseResolvConf(r io.Reader) []string {
	var out []string
	seen := map[string]bool{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 || fields[0] != "nameserver" {
			continue
		}
		ip := net.ParseIP(strings.SplitN(fields[1], "%", 2)[0])
		if !usableResolver(ip) {
			continue
		}
		addr := net.JoinHostPort(ip.String(), "53")
		if !seen[addr] {
			seen[addr] = true
			out = append(out, addr)
		}
	}
	return out
}

// parseScutilDNS: the Mac's resolvers, from scutil --dns: the nameservers of
// its main configuration's resolvers that answer for every domain (no
// "domain" line: not a VPN's or a local network's own), before the "for
// scoped queries" part
func parseScutilDNS(r io.Reader) []string {
	var out []string
	seen := map[string]bool{}
	var pending []string
	general := true
	flush := func() {
		if general {
			for _, a := range pending {
				if !seen[a] {
					seen[a] = true
					out = append(out, a)
				}
			}
		}
		pending, general = nil, true
	}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case strings.HasPrefix(line, "DNS configuration (") && len(out)+len(pending) > 0:
			flush()
			return out
		case strings.HasPrefix(line, "resolver #"):
			flush()
		case strings.HasPrefix(line, "domain "):
			general = false
		case strings.HasPrefix(line, "nameserver["):
			_, v, ok := strings.Cut(line, ":")
			ip := net.ParseIP(strings.SplitN(strings.TrimSpace(v), "%", 2)[0])
			if ok && usableResolver(ip) {
				pending = append(pending, net.JoinHostPort(ip.String(), "53"))
			}
		}
	}
	flush()
	return out
}
