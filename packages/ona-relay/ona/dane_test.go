package ona

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTLSAMatches(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	cert := srv.Certificate()
	spki256 := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	full512 := sha512.Sum512(cert.Raw)
	for _, c := range []struct {
		name string
		r    TLSA
		want bool
	}{
		{"3 1 1", TLSA{3, 1, 1, spki256[:]}, true},
		{"3 0 2", TLSA{3, 0, 2, full512[:]}, true},
		{"3 0 0", TLSA{3, 0, 0, cert.Raw}, true},
		{"3 1 1, another key", TLSA{3, 1, 1, bytes.Repeat([]byte{1}, 32)}, false},
		{"2 1 1 (a trust anchor, not supported)", TLSA{2, 1, 1, spki256[:]}, false},
		{"3 2 1 (no such selector)", TLSA{3, 2, 1, spki256[:]}, false},
	} {
		if got := c.r.Matches(cert); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// Files and relays at Handshake names, whose certificates only DANE vouches
// for (as Castell's): accepted when they match a TLSA record the resolver
// validated, refused otherwise.
func TestDANEThroughResolver(t *testing.T) {
	ctx := context.Background()
	me := newKey()
	o := startOna(t, 0, me.pk)
	mux := http.NewServeMux()
	mux.HandleFunc("/blob", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("blob")) })
	mux.Handle("/", o.relay)
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "https://"))
	spki := sha256.Sum256(srv.Certificate().RawSubjectPublicKeyInfo)
	tlsaName := "_" + port + "._tcp.ona.test"
	record := append([]byte{3, 1, 1}, spki[:]...)

	lookupIP := func(_ context.Context, host string) ([]net.IP, error) {
		if host == "ona.test" {
			return []net.IP{net.ParseIP("127.0.0.1")}, nil
		}
		return nil, errors.New("no such name")
	}
	t.Cleanup(func() { Net = Network{} })
	use := func(dns *fakeResolver, records ...[]byte) {
		dns.mu.Lock()
		dns.tlsa = map[string][][]byte{}
		if len(records) > 0 {
			dns.tlsa[tlsaName] = records
		}
		dns.mu.Unlock()
		Net = Network{LookupIP: lookupIP, VerifyTLS: DANEThrough(dns.addr)}
	}
	in := &Inbox{}
	fileURL := "https://ona.test:" + port + "/blob"
	relayURL := "wss://ona.test:" + port

	validating := startResolver(t, nil, true, 0)
	use(validating, record)
	if blob, err := in.download(ctx, fileURL, true); err != nil || string(blob) != "blob" {
		t.Fatalf("a file at a DANE host: %q %v", blob, err)
	}
	c, err := DialRelay(ctx, relayURL)
	if err != nil {
		t.Fatalf("a relay at a DANE host: %v", err)
	}
	c.Close()
	if pow := relayMinPow(ctx, relayURL); pow != 0 {
		t.Errorf("NIP-11 at a DANE host: %d", pow)
	}

	// Another key in the record; no record; one the resolver didn't validate
	other := append([]byte{3, 1, 1}, bytes.Repeat([]byte{7}, 32)...)
	use(validating, other)
	if _, err := in.download(ctx, fileURL, true); err == nil || !strings.Contains(err.Error(), "TLSA") {
		t.Errorf("a certificate the TLSA record doesn't name: %v", err)
	}
	if _, err := DialRelay(ctx, relayURL); err == nil {
		t.Error("a relay whose certificate the TLSA record doesn't name was reached")
	}
	use(validating)
	if _, err := in.download(ctx, fileURL, true); err == nil {
		t.Error("without a TLSA record, a certificate no authority signed was taken")
	}
	unvalidated := startResolver(t, nil, false, 0)
	use(unvalidated, record)
	if _, err := in.download(ctx, fileURL, true); err == nil {
		t.Error("a TLSA record the resolver didn't validate was used")
	}
	// The resolver was asked for the right name
	validating.mu.Lock()
	defer validating.mu.Unlock()
	if !contains(validating.queries, tlsaName) {
		t.Errorf("queries: %v", validating.queries)
	}
}
