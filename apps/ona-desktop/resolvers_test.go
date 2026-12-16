package main

import (
	"strings"
	"testing"
)

func TestParseResolvConf(t *testing.T) {
	conf := `# systemd-resolved's stub
nameserver 127.0.0.53
nameserver 192.168.1.1
nameserver   192.168.1.1
nameserver fe80::1%eth0
nameserver 2001:db8::53
search lan
options edns0`
	got := strings.Join(parseResolvConf(strings.NewReader(conf)), " ")
	if want := "192.168.1.1:53 [2001:db8::53]:53"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// The Mac's scutil --dns: the main resolvers only, not a local network's,
// and nothing from the scoped part
func TestParseScutilDNS(t *testing.T) {
	out := `DNS configuration

resolver #1
  search domain[0] : home
  nameserver[0] : 192.168.1.1
  nameserver[1] : 2001:db8::53%en0
  if_index : 14 (en0)
  flags    : Request A records, Request AAAA records
  reach    : 0x00020002 (Reachable,Directly Reachable Address)

resolver #2
  domain   : local
  options  : mdns
  timeout  : 5
  flags    : Request A records, Request AAAA records
  reach    : 0x00000000 (Not Reachable)
  order    : 300000

resolver #3
  domain   : corp.example
  nameserver[0] : 10.0.0.53
  order    : 1

resolver #4
  nameserver[0] : 192.168.1.1
  nameserver[1] : 127.0.0.1

DNS configuration (for scoped queries)

resolver #1
  nameserver[0] : 172.16.0.1
  if_index : 14 (en0)
`
	if got, want := strings.Join(parseScutilDNS(strings.NewReader(out)), " "), "192.168.1.1:53 [2001:db8::53]:53"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
