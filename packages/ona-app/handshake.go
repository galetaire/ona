package onaapp

// Handshake on the device, by ShakePortal's engine: _nostr records proven
// from the chain, and Handshake hosts (wss://ona.<name>, file servers)
// reached at addresses from their nameservers with certificates matched to
// TLSA records proven from the on-chain DS. ICANN names go to the system.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strings"
	"time"

	"github.com/galetaire/ShakePortal/go/hns"
	"github.com/galetaire/ona/packages/ona-relay/ona"
	"github.com/miekg/dns"
)

// How long a lookup waits for the first header sync (with recent saved
// headers there's no wait)
const syncWait = 3 * time.Minute

func readTLDs(file string) (map[string]bool, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return parseTLDs(f, file)
}

// parseTLDs: IANA's list, one TLD a line, # for comments
func parseTLDs(r io.Reader, file string) (map[string]bool, error) {
	tlds := map[string]bool{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		if l := strings.ToLower(strings.TrimSpace(sc.Text())); l != "" && !strings.HasPrefix(l, "#") {
			tlds[l] = true
		}
	}
	if len(tlds) < 1000 {
		return nil, fmt.Errorf("%s has only %d TLDs", file, len(tlds))
	}
	return tlds, sc.Err()
}

// handshakeSynced says whether the engine has synced the chain's headers
// since it started, so lookups can be answered: until then the inbox says
// it's waiting for Handshake (nil in tests: no wait).
var handshakeSynced func() bool

// handshakeTip: the verified tip's height once synced (nil until
// StartHandshake), for Settings
var handshakeTip func() (height int, synced bool)

// NetworkResolvers, when set before StartHandshake, lists the network's DNS
// resolvers ("ip" or "ip:port"), asked to carry a signed Handshake name's
// records when its own nameservers don't answer: a network that lets devices
// reach only its resolver (Dit, say) drops the queries to them. The answers
// are still proven from the chain. Called for each lookup, so it can follow
// network changes.
var NetworkResolvers func() []string

// StartHandshake starts the engine and points ona.Net at it; it returns the
// _nostr lookup.
func StartHandshake(ctx context.Context, dir, tldFile string) (ona.LookupTXT, error) {
	tlds, err := readTLDs(tldFile)
	if err != nil {
		return nil, err
	}
	return startHandshake(ctx, dir, tlds)
}

// StartHandshakeTLDs is StartHandshake with IANA's list itself, as an app
// that builds it in has it.
func StartHandshakeTLDs(ctx context.Context, dir string, list []byte) (ona.LookupTXT, error) {
	tlds, err := parseTLDs(bytes.NewReader(list), "the TLD list")
	if err != nil {
		return nil, err
	}
	return startHandshake(ctx, dir, tlds)
}

func startHandshake(ctx context.Context, dir string, tlds map[string]bool) (ona.LookupTXT, error) {
	isICANN := func(name string) bool { return tlds[hns.TopLevel(name)] }
	resolvers := NetworkResolvers
	r, err := hns.New(hns.Config{DataDir: dir, IsICANN: isICANN, TrustSaved: true, SaveProofs: true, Resolvers: resolvers,
		Logf: func(f string, a ...any) { log.Printf("hns: "+f, a...) }})
	if err != nil {
		return nil, err
	}
	go r.Run(ctx)
	handshakeSynced = func() bool { _, ok := r.Synced(); return ok }
	handshakeTip = r.Synced
	synced := func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, syncWait)
		defer cancel()
		for {
			if _, ok := r.Synced(); ok {
				return nil
			}
			select {
			case <-ctx.Done():
				return errors.New("Handshake isn't synced yet: no peer sent block headers")
			case <-time.After(250 * time.Millisecond):
			}
		}
	}
	handshake := func(host string) bool { return net.ParseIP(host) == nil && !isICANN(host) }

	ona.Net = ona.Network{
		LookupIP: func(ctx context.Context, host string) ([]net.IP, error) {
			if !handshake(host) {
				return net.DefaultResolver.LookupIP(ctx, "ip", host)
			}
			if err := synced(ctx); err != nil {
				return nil, err
			}
			ips, _, err := r.LookupIP(ctx, "ip", host)
			return ips, err
		},
		VerifyTLS: func(host, port string) func(tls.ConnectionState) error {
			if !handshake(host) {
				return nil // the system's certificate authorities
			}
			return func(cs tls.ConnectionState) error {
				if len(cs.PeerCertificates) == 0 {
					return errors.New("no certificate")
				}
				ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
				defer cancel()
				if err := synced(ctx); err != nil {
					return err
				}
				records, secure, err := r.LookupTLSA(ctx, port, "tcp", host)
				if err != nil {
					return err
				}
				if !secure {
					return fmt.Errorf("%s has no TLSA record proven from the Handshake chain", host)
				}
				for _, t := range records {
					if matches(cs.PeerCertificates[0], t) {
						return nil
					}
				}
				return fmt.Errorf("%s's certificate doesn't match its TLSA record (DANE)", host)
			}
		},
	}
	return func(ctx context.Context, owner string) (ona.TXTAnswer, error) {
		if err := synced(ctx); err != nil {
			return ona.TXTAnswer{}, err
		}
		a, err := r.LookupTXT(ctx, owner)
		rcode := "NOERROR"
		if a.NXDomain {
			rcode = "NXDOMAIN"
		}
		return ona.TXTAnswer{Values: a.Values, Authenticated: a.Secure, RCode: rcode}, err
	}, nil
}

// matches: DANE-EE (usage 3), as Castell publishes; names and dates don't
// matter (RFC 7671).
func matches(cert *x509.Certificate, t *dns.TLSA) bool {
	if t.Usage != 3 {
		return false
	}
	var data []byte
	switch t.Selector {
	case 0:
		data = cert.Raw
	case 1:
		data = cert.RawSubjectPublicKeyInfo
	default:
		return false
	}
	switch t.MatchingType {
	case 0:
	case 1:
		s := sha256.Sum256(data)
		data = s[:]
	case 2:
		s := sha512.Sum512(data)
		data = s[:]
	default:
		return false
	}
	want, err := hex.DecodeString(t.Certificate)
	return err == nil && subtle.ConstantTimeCompare(data, want) == 1
}
