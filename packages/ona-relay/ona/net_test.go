package ona

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

func TestHostPort(t *testing.T) {
	for in, want := range map[string]string{
		"wss://ona.galetaire":            "ona.galetaire 443",
		"wss://ONA.galetaire:8443/x":     "ona.galetaire 8443",
		"ws://127.0.0.1:4848":            "127.0.0.1 4848",
		"https://ona.galetaire/abc?x=1":  "ona.galetaire 443",
		"http://[2001:db8::1]:8080/file": "2001:db8::1 8080",
	} {
		host, port, ok := hostPort(in)
		if got := host + " " + port; !ok || got != want {
			t.Errorf("%s: %q %v, want %q", in, got, ok, want)
		}
	}
	if _, _, ok := hostPort("nos.lol"); ok {
		t.Error("a URL without a scheme was taken")
	}
}

// An app's own network (as on a phone with ShakePortal's engine): names
// from its resolver, certificates checked by its own rule. Relays, NIP-11
// documents and files all go through it.
func TestNetwork(t *testing.T) {
	me := newKey()
	o := startOna(t, 7, me.pk)
	plain := strings.TrimPrefix(o.url, "ws://")
	_, port, _ := net.SplitHostPort(plain)

	// The same relay over TLS, with a certificate no authority signed
	srv := httptest.NewTLSServer(o.relay)
	t.Cleanup(srv.Close)
	cert := srv.Certificate()
	pin := sha256.Sum256(cert.Raw)
	_, tlsPort, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "https://"))

	resolved := map[string]bool{}
	setNet := func(accept bool) {
		Net = Network{
			LookupIP: func(_ context.Context, host string) ([]net.IP, error) {
				resolved[host] = true
				if host == "ona.test" {
					return []net.IP{net.ParseIP("127.0.0.1")}, nil
				}
				return nil, errors.New("no such name")
			},
			VerifyTLS: func(host, _ string) func(tls.ConnectionState) error {
				if host != "ona.test" {
					return nil
				}
				return func(cs tls.ConnectionState) error {
					if got := sha256.Sum256(cs.PeerCertificates[0].Raw); !accept || got != pin {
						return errors.New("certificate doesn't match")
					}
					return nil
				}
			},
		}
	}
	t.Cleanup(func() { Net = Network{} })
	ctx := context.Background()

	setNet(true)
	if pow := relayMinPow(ctx, "ws://ona.test:"+port); pow != 7 {
		t.Errorf("NIP-11 through the app's resolver: proof of work %d, want 7", pow)
	}
	if pow := relayMinPow(ctx, "wss://ona.test:"+tlsPort); pow != 7 {
		t.Errorf("NIP-11 over TLS, checked by the app: proof of work %d, want 7", pow)
	}
	conn, err := DialRelay(ctx, "wss://ona.test:"+tlsPort)
	if err != nil {
		t.Fatalf("a relay by name, over TLS checked by the app: %v", err)
	}
	conn.Close()
	// Signing in and reading, by name (khatru checks the sign-in against
	// the plain address in tests)
	conn, err = DialRelay(ctx, "ws://ona.test:"+port)
	if err != nil {
		t.Fatalf("a relay by name: %v", err)
	}
	signer := signerFor(t, me)
	if err := conn.SignIn(ctx, signer, 3*time.Second); err != nil {
		t.Fatalf("signing in: %v", err)
	}
	if _, err := conn.Query(ctx, nostr.Filter{Kinds: []int{KindGiftWrap}, Tags: nostr.TagMap{"p": {me.pk}}}); err != nil {
		t.Fatalf("reading: %v", err)
	}
	conn.Close()
	if !resolved["ona.test"] {
		t.Error("the app's resolver wasn't asked")
	}

	// Its rule says no: no connection
	setNet(false)
	if _, err := DialRelay(ctx, "wss://ona.test:"+tlsPort); err == nil {
		t.Error("a certificate the app refused was used")
	}
	if pow := relayMinPow(ctx, "wss://ona.test:"+tlsPort); pow != 0 {
		t.Error("NIP-11 was read over a refused certificate")
	}
	// Names it can't resolve fail; other hosts keep the system's checks
	if _, err := DialRelay(ctx, "wss://elsewhere.test"); err == nil || !strings.Contains(err.Error(), "no such name") {
		t.Errorf("an unknown name: %v", err)
	}

	// Files from strangers still never come from private addresses
	setNet(true)
	files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("blob")) }))
	t.Cleanup(files.Close)
	_, fport, _ := net.SplitHostPort(strings.TrimPrefix(files.URL, "http://"))
	in := &Inbox{}
	if _, err := in.download(ctx, "http://ona.test:"+fport+"/x", false); !errors.Is(err, errPrivateAddress) {
		t.Errorf("a stranger's file on a private address: %v", err)
	}
	if blob, err := in.download(ctx, "http://ona.test:"+fport+"/x", true); err != nil || !bytes.Equal(blob, []byte("blob")) {
		t.Errorf("a known sender's file: %q %v", blob, err)
	}
}

// An Ona relay is known by its NIP-11 software, under the repository's new
// name or the old one (relays from before the rename).
func TestIsOnaRelay(t *testing.T) {
	for software, want := range map[string]bool{
		RelaySoftware:                       true,
		"https://github.com/galetaire/ones": true,
		"https://github.com/hoytech/strfry": false,
		"":                                  false,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/nostr+json")
			w.Write([]byte(`{"name":"test","software":"` + software + `"}`))
		}))
		got := IsOnaRelay(context.Background(), "ws"+strings.TrimPrefix(srv.URL, "http"))
		srv.Close()
		if got != want {
			t.Errorf("software %q: IsOnaRelay = %v, want %v", software, got, want)
		}
	}
}
