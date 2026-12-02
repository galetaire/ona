package main

// The setup page only accepts requests that came through Umbrel, so other
// apps on the same Umbrel can't reach it directly and skip the Umbrel login
// (the same check as Clau's lib/source.js):
//   - umbrelOS's app gateway, which reaches this container from the default
//     route's gateway address (Tor remote access goes through it too);
//   - older umbrelOS versions run an app_proxy container instead
//     (ONA_PROXY_HOST, e.g. ona-inbox_app_proxy_1);
//   - loopback.
// ONA_TRUSTED_IPS adds addresses; ONA_ALLOW_ANY_SOURCE=true turns it off.

import (
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

type SourceCheck struct {
	allowAny  bool
	proxyHost string
	static    map[string]bool

	mu         sync.Mutex
	proxyIPs   map[string]bool
	resolvedAt time.Time
	logged     map[string]bool
}

func NewSourceCheck() *SourceCheck {
	c := &SourceCheck{
		allowAny:  os.Getenv("ONA_ALLOW_ANY_SOURCE") == "true",
		proxyHost: os.Getenv("ONA_PROXY_HOST"),
		static:    map[string]bool{"127.0.0.1": true, "::1": true},
		proxyIPs:  map[string]bool{},
		logged:    map[string]bool{},
	}
	for _, ip := range strings.Split(os.Getenv("ONA_TRUSTED_IPS"), ",") {
		if ip = strings.TrimSpace(ip); ip != "" {
			c.static[ip] = true
		}
	}
	if gw := defaultGateway(); gw != "" {
		c.static[gw] = true
	}
	return c
}

// The default route's gateway from Linux's routing table, or "".
func defaultGateway() string {
	data, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n")[1:] {
		f := strings.Fields(line)
		if len(f) >= 3 && f[1] == "00000000" && f[2] != "00000000" {
			// Little-endian hex: 01001510 is 16.21.0.1 reversed, so 10.21.0.1
			n, err := strconv.ParseUint(f[2], 16, 32)
			if err != nil {
				return ""
			}
			return net.IPv4(byte(n), byte(n>>8), byte(n>>16), byte(n>>24)).String()
		}
	}
	return ""
}

func (c *SourceCheck) Trusted(remoteAddr string) bool {
	if c.allowAny {
		return true
	}
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	host = strings.TrimPrefix(host, "::ffff:")
	if c.static[host] {
		return true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// The proxy container may have been recreated with a new address
	if c.proxyHost != "" && (c.proxyIPs[host] == false) && time.Since(c.resolvedAt) > 5*time.Second {
		c.resolvedAt = time.Now()
		c.proxyIPs = map[string]bool{}
		if addrs, err := net.LookupHost(c.proxyHost); err == nil {
			for _, a := range addrs {
				c.proxyIPs[a] = true
			}
		}
	}
	if c.proxyIPs[host] {
		return true
	}
	if !c.logged[host] {
		c.logged[host] = true
		log.Printf("Refused a setup-page request from %s: it didn't come through Umbrel. Set ONA_TRUSTED_IPS or ONA_ALLOW_ANY_SOURCE=true if this is expected.", host)
	}
	return false
}
