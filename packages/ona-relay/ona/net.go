package ona

// How the inbox reaches relays and the hosts files are sent from. On the
// Umbrel the system does it all (names through Dit). An app that resolves
// Handshake names itself and checks their certificates with DANE, as Ona's
// Android app does with ShakePortal's engine, sets Net.

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
	"time"

	"github.com/fasthttp/websocket"
	"github.com/nbd-wtf/go-nostr/nip11"
)

type Network struct {
	// LookupIP finds a host's addresses; nil means the system's resolver
	LookupIP func(ctx context.Context, host string) ([]net.IP, error)
	// VerifyTLS gives the check for a host's certificate, used instead of
	// the system's authorities (DANE for Handshake names); returning nil
	// keeps the system's check for that host
	VerifyTLS func(host, port string) func(tls.ConnectionState) error
}

// Net is the network every inbox in this program uses. Set it before use.
var Net Network

// dialer connects to host:port, at addresses allow accepts (nil = any).
func (n Network) dialer(allow func(net.IP) bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
	d := &net.Dialer{Timeout: 15 * time.Second}
	if n.LookupIP == nil {
		if allow != nil {
			// Refused before connecting, at the address the system resolved
			d.Control = controlAllow(allow)
		}
		return d.DialContext
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		ips := []net.IP{net.ParseIP(host)}
		if ips[0] == nil {
			if ips, err = n.LookupIP(ctx, host); err != nil {
				return nil, fmt.Errorf("resolving %s: %w", host, err)
			}
		}
		var last error = fmt.Errorf("%s has no address", host)
		for _, ip := range ips {
			if allow != nil && !allow(ip) {
				last = errPrivateAddress
				continue
			}
			c, err := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return c, nil
			}
			last = err
		}
		return nil, last
	}
}

// tlsConfig for a host: nil keeps the system's check
func (n Network) tlsConfig(host, port string) *tls.Config {
	if n.VerifyTLS == nil {
		return nil
	}
	verify := n.VerifyTLS(host, port)
	if verify == nil {
		return nil
	}
	// The system's check is replaced by verify, which sees the certificates
	return &tls.Config{ServerName: host, InsecureSkipVerify: true, VerifyConnection: verify}
}

// websocketDialer for a relay URL
func (n Network) websocketDialer(url string) *websocket.Dialer {
	if n.LookupIP == nil && n.VerifyTLS == nil {
		return websocket.DefaultDialer
	}
	d := *websocket.DefaultDialer
	d.NetDialContext = n.dialer(nil)
	if host, port, ok := hostPort(url); ok {
		d.TLSClientConfig = n.tlsConfig(host, port)
	}
	return &d
}

// httpClient for one URL's host; allow limits the addresses (nil = any)
func (n Network) httpClient(url string, timeout time.Duration, allow func(net.IP) bool) *http.Client {
	tr := &http.Transport{DialContext: n.dialer(allow), Proxy: nil, TLSHandshakeTimeout: 15 * time.Second}
	if host, port, ok := hostPort(url); ok {
		tr.TLSClientConfig = n.tlsConfig(host, port)
	}
	return &http.Client{Timeout: timeout, Transport: tr}
}

// hostPort of a ws(s) or http(s) URL, with the scheme's port by default
func hostPort(raw string) (string, string, bool) {
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok {
		return "", "", false
	}
	hostport, _, _ := strings.Cut(rest, "/")
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		host, port = hostport, map[string]string{"wss": "443", "https": "443", "ws": "80", "http": "80"}[strings.ToLower(scheme)]
	}
	host = strings.Trim(host, "[]")
	return strings.ToLower(host), port, host != "" && port != ""
}

func controlAllow(allow func(net.IP) bool) func(network, address string, _ syscall.RawConn) error {
	return func(network, address string, _ syscall.RawConn) error {
		host, _, _ := net.SplitHostPort(address)
		if ip := net.ParseIP(host); ip == nil || !allow(ip) {
			return errPrivateAddress
		}
		return nil
	}
}

// fetchInfo reads a relay's NIP-11 document, through Net
func fetchInfo(ctx context.Context, relayURL string) (nip11.RelayInformationDocument, error) {
	var info nip11.RelayInformationDocument
	u := relayURL
	if rest, ok := strings.CutPrefix(u, "wss://"); ok {
		u = "https://" + rest
	} else if rest, ok := strings.CutPrefix(u, "ws://"); ok {
		u = "http://" + rest
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return info, err
	}
	req.Header.Set("Accept", "application/nostr+json")
	res, err := Net.httpClient(u, 10*time.Second, nil).Do(req)
	if err != nil {
		return info, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return info, fmt.Errorf("%s answered %s", u, res.Status)
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&info)
	return info, err
}

// RelaySoftware is what Ona's relay says it runs, in its NIP-11 document.
const RelaySoftware = "https://github.com/galetaire/ona"

// oldRelaySoftware: what it said until 0.2.13, before the repository was
// renamed from ones; relays not yet updated still say it.
const oldRelaySoftware = "https://github.com/galetaire/ones"

// IsOnaRelay: is the relay at url an Ona inbox relay? An app away from the
// Umbrel looks for yours among the inbox relays your address lists: it keeps
// your drafts, your synced state and the files you send.
func IsOnaRelay(ctx context.Context, url string) bool {
	info, err := fetchInfo(ctx, url)
	return err == nil && (info.Software == RelaySoftware || info.Software == oldRelaySoftware)
}
