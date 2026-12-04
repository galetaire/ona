package ona

// DANE through a validating resolver: Handshake hosts (wss://ona.<name>,
// where files are served too) have certificates vouched for by a TLSA record
// in their DNSSEC-signed zone (Castell publishes it), not by an authority.
// On the Umbrel, Dit validates; a certificate is accepted when it matches a
// TLSA record Dit validated, as Ona accepts _nostr records.

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

const typeTLSA dnsmessage.Type = 52

// TLSA is one TLSA record (RFC 6698).
type TLSA struct {
	Usage, Selector, MatchingType uint8
	Data                          []byte
}

// lookupTLSA asks the resolver at addr for name's TLSA records; ok is true
// only when it validated them (the AD flag).
func lookupTLSA(ctx context.Context, addr, name string) (records []TLSA, ok bool, err error) {
	packet, id, err := dnsQueryType(name, typeTLSA)
	if err != nil {
		return nil, false, err
	}
	answer, err := dnsExchange(ctx, "udp", addr, packet, id)
	if err == nil && len(answer) > 2 && answer[2]&0x02 != 0 {
		answer, err = dnsExchange(ctx, "tcp", addr, packet, id)
	}
	if err != nil {
		return nil, false, err
	}
	var p dnsmessage.Parser
	header, err := p.Start(answer)
	if err != nil {
		return nil, false, fmt.Errorf("unreadable DNS answer: %w", err)
	}
	if header.RCode != dnsmessage.RCodeSuccess {
		return nil, false, nil
	}
	if err := p.SkipAllQuestions(); err != nil {
		return nil, false, err
	}
	for {
		h, err := p.AnswerHeader()
		if errors.Is(err, dnsmessage.ErrSectionDone) {
			break
		}
		if err != nil {
			return nil, false, err
		}
		if h.Type != typeTLSA {
			if err := p.SkipAnswer(); err != nil {
				return nil, false, err
			}
			continue
		}
		raw, err := p.UnknownResource()
		if err != nil || len(raw.Data) < 4 {
			continue
		}
		records = append(records, TLSA{Usage: raw.Data[0], Selector: raw.Data[1], MatchingType: raw.Data[2], Data: raw.Data[3:]})
	}
	return records, header.AuthenticData, nil
}

// Matches: does the server's certificate match this record? Only DANE-EE
// (usage 3), the kind Castell publishes: the record names the certificate
// itself, so its names and dates don't matter (RFC 7671).
func (t TLSA) Matches(cert *x509.Certificate) bool {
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
		sum := sha256.Sum256(data)
		data = sum[:]
	case 2:
		sum := sha512.Sum512(data)
		data = sum[:]
	default:
		return false
	}
	return subtle.ConstantTimeCompare(data, t.Data) == 1
}

// DANEThrough gives Network.VerifyTLS for the validating resolver at addr
// (Dit): hosts with validated DANE-EE records must present a certificate
// they name; every other host keeps the system's check.
func DANEThrough(addr string) func(host, port string) func(tls.ConnectionState) error {
	return func(host, port string) func(tls.ConnectionState) error {
		if net.ParseIP(host) != nil {
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), dnsTimeout)
		defer cancel()
		records, validated, err := lookupTLSA(ctx, addr, "_"+port+"._tcp."+strings.TrimSuffix(host, "."))
		var usable []TLSA
		for _, r := range records {
			if r.Usage == 3 {
				usable = append(usable, r)
			}
		}
		if err != nil || !validated || len(usable) == 0 {
			// No DANE for this host: an authority must vouch for it
			return nil
		}
		return func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("no certificate")
			}
			for _, r := range usable {
				if r.Matches(cs.PeerCertificates[0]) {
					return nil
				}
			}
			return fmt.Errorf("%s's certificate doesn't match its TLSA record (DANE)", host)
		}
	}
}

// LookupIPThrough finds addresses through the resolver at addr (Dit, which
// knows Handshake names), and through the system's if it doesn't answer.
// Addresses aren't trusted for anything: certificates are checked.
func LookupIPThrough(addr string) func(ctx context.Context, host string) ([]net.IP, error) {
	r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, addr)
	}}
	return func(ctx context.Context, host string) ([]net.IP, error) {
		ips, err := r.LookupIP(ctx, "ip", host)
		if err == nil && len(ips) > 0 {
			return ips, nil
		}
		if system, serr := net.DefaultResolver.LookupIP(ctx, "ip", host); serr == nil && len(system) > 0 {
			return system, nil
		}
		return nil, err
	}
}
