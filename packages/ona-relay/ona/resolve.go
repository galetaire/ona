package ona

// Handshake addresses, the Go port of packages/ona-resolve: hola@galetaire is
// looked up as the TXT record hola._nostr.galetaire through a validating
// resolver (Dit on the Umbrel), and only answers it validated with DNSSEC
// count. The record format is NOSTR-RECORD.md in github.com/galetaire/castell:
//   v=nostr1;pk=<npub or hex>;relays=<wss,...>;inbox=<wss,...>
// Without a valid _nostr record, the TXT record at the name itself counts
// too, which can be on the Handshake chain (no nameserver needed): records
// there say which address they're for with name=<local>, and for the bare
// name nostr.name's "nostr:<npub>" is read as well.
// resolve_test.go runs the same cases as ona-resolve's tests.

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/nbd-wtf/go-nostr/nip19"
	"golang.org/x/net/dns/dnsmessage"
)

var (
	// NIP-05 local part as NOSTR-RECORD.md limits it: "_" or letters, digits,
	// "-" and "_", no dots (a dot would add a DNS label)
	localRE = regexp.MustCompile(`^(_|[a-z0-9]([a-z0-9_-]{0,61}[a-z0-9])?)$`)
	// One DNS label of a Handshake name or subdomain
	labelRE    = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	hexKeyRE   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	nostr1RE   = regexp.MustCompile(`(?i)^\s*v\s*=\s*nostr1\s*(;|$)`)
	relayURLRE = regexp.MustCompile(`(?i)^wss?://[^\s,;"\\]+$`)
	// nostr.name's record at the name itself: nostr:<npub>, nostr=<npub> or a bare npub
	nostrNameRE = regexp.MustCompile(`(?i)^\s*(?:nostr\s*[:=]\s*)?(npub1[a-z0-9]+)\s*$`)
)

// The longest DNS name, without the trailing dot
const maxDNSName = 253

type Address struct {
	Local   string `json:"local"`
	Name    string `json:"name"`
	Address string `json:"address"`
	Owner   string `json:"owner"`
}

// ParseAddress takes "hola@galetaire", "_@galetaire" or "galetaire" (= _@galetaire), any case.
func ParseAddress(input string) (Address, error) {
	text := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(input)), ".")
	local, name := "_", text
	if at := strings.LastIndex(text, "@"); at != -1 {
		local, name = text[:at], text[at+1:]
	}
	if !localRE.MatchString(local) {
		return Address{}, fmt.Errorf(`"%s" can't be the part before @: use letters, digits, "-" and "_" (no dots).`, local)
	}
	if name == "" {
		return Address{}, fmt.Errorf(`"%s" isn't a Handshake name.`, name)
	}
	for _, label := range strings.Split(name, ".") {
		if !labelRE.MatchString(label) {
			return Address{}, fmt.Errorf(`"%s" isn't a Handshake name.`, name)
		}
	}
	a := Address{Local: local, Name: name, Address: local + "@" + name, Owner: local + "._nostr." + name}
	if local == "_" {
		a.Address, a.Owner = name, "_nostr."+name
	}
	if len(a.Owner) > maxDNSName {
		return Address{}, fmt.Errorf(`"%s" is too long for DNS.`, text)
	}
	return a, nil
}

// relayList: wss:// or ws:// URLs from a comma-separated list, without a
// trailing slash, each once. Anything else in the list is skipped.
func relayList(text string) []string {
	urls := []string{}
	for _, item := range strings.Split(text, ",") {
		u := strings.TrimRight(strings.TrimSpace(item), "/")
		if !relayURLRE.MatchString(u) {
			continue
		}
		if _, err := url.Parse(u); err != nil {
			continue
		}
		if !contains(urls, u) {
			urls = append(urls, u)
		}
	}
	return urls
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

type Record struct {
	PubKey string
	Relays []string
	Inbox  []string
	// Which address a record at the name itself is for (name=), "_" when
	// absent. Records at _nostr ignore it: their owner name says.
	Name string
	// The owner's picture (pic=), an https address (avatars.go)
	Picture string
}

// ParseRecord reads one TXT value; ok is false if it isn't a valid nostr1
// record. It must start with v=nostr1; unknown keys are ignored; the first
// occurrence of a key wins.
func ParseRecord(value string) (Record, bool) {
	if !nostr1RE.MatchString(value) {
		return Record{}, false
	}
	fields := map[string]string{}
	for _, part := range strings.Split(value, ";") {
		if at := strings.Index(part, "="); at > 0 {
			key := strings.ToLower(strings.TrimSpace(part[:at]))
			if _, seen := fields[key]; !seen {
				fields[key] = strings.TrimSpace(part[at+1:])
			}
		}
	}
	pk, ok := recordKey(fields["pk"])
	if !ok {
		return Record{}, false
	}
	name := strings.ToLower(fields["name"])
	if name == "" {
		name = "_"
	}
	return Record{PubKey: pk, Relays: relayList(fields["relays"]), Inbox: relayList(fields["inbox"]), Name: name, Picture: fields["pic"]}, true
}

// recordKey turns a record's pk, an npub or 64 hex characters, into hex.
func recordKey(text string) (string, bool) {
	text = strings.ToLower(text)
	if hexKeyRE.MatchString(text) {
		return text, true
	}
	if len(text) != 63 || !strings.HasPrefix(text, "npub1") {
		return "", false
	}
	_, data, err := nip19.Decode(text)
	if err != nil {
		return "", false
	}
	pk, ok := data.(string)
	return pk, ok && hexKeyRE.MatchString(pk)
}

// parseNostrName reads nostr.name's record at the name itself, for the bare
// name: nostr:<npub>, nostr=<npub> or just the npub. No relays.
func parseNostrName(value string) (Record, bool) {
	m := nostrNameRE.FindStringSubmatch(value)
	if m == nil {
		return Record{}, false
	}
	prefix, data, err := nip19.Decode(strings.ToLower(m[1]))
	if err != nil || prefix != "npub" {
		return Record{}, false
	}
	return Record{PubKey: data.(string), Relays: []string{}, Inbox: []string{}, Name: "_"}, true
}

// TXTAnswer is what a lookup returns: the values, whether the resolver
// validated them with DNSSEC (the AD flag), and the response code.
type TXTAnswer struct {
	Values        []string
	Authenticated bool
	RCode         string
}

type LookupTXT func(ctx context.Context, owner string) (TXTAnswer, error)

// Resolution is the outcome for one address. When OK is false, Code is one
// of invalid-address, not-validated, no-record, ambiguous, resolver-error,
// unreachable, and Reason says why in a sentence.
type Resolution struct {
	OK      bool     `json:"ok"`
	Code    string   `json:"code,omitempty"`
	Reason  string   `json:"reason,omitempty"`
	Address string   `json:"address,omitempty"`
	Owner   string   `json:"owner,omitempty"`
	PubKey  string   `json:"pubkey,omitempty"`
	Inbox   []string `json:"inbox,omitempty"`
	Relays  []string `json:"relays,omitempty"`
	// The picture its record gives (pic=), if it's a valid address
	Picture string `json:"picture,omitempty"`
}

// decide reads the answer for the address's _nostr record.
func decide(a Address, answer TXTAnswer) Resolution {
	var records []Record
	for _, v := range answer.Values {
		if r, ok := ParseRecord(v); ok {
			records = append(records, r)
		}
	}
	return decideRecords(a, a.Owner, answer, records)
}

// decideAtName reads the answer for the TXT record at the name itself: the
// nostr1 records for this address, and nostr.name's for the bare name.
func decideAtName(a Address, answer TXTAnswer) Resolution {
	var records []Record
	for _, v := range answer.Values {
		r, ok := ParseRecord(v)
		if !ok && a.Local == "_" {
			r, ok = parseNostrName(v)
		}
		if ok && r.Name == a.Local {
			records = append(records, r)
		}
	}
	return decideRecords(a, a.Name, answer, records)
}

func decideRecords(a Address, owner string, answer TXTAnswer, records []Record) Resolution {
	fail := func(code, reason string) Resolution {
		return Resolution{Code: code, Reason: reason, Address: a.Address, Owner: owner}
	}
	// SERVFAIL is also what a validating resolver answers when signatures are wrong
	if answer.RCode != "" && answer.RCode != "NOERROR" && answer.RCode != "NXDOMAIN" {
		hint := ""
		if answer.RCode == "SERVFAIL" {
			hint = " A validating resolver also answers that when the DNSSEC signatures are wrong."
		}
		return fail("resolver-error", fmt.Sprintf("The resolver answered %s for %s.%s", answer.RCode, owner, hint))
	}
	// Records, or their absence (NXDOMAIN), only count when validated
	if !answer.Authenticated {
		return fail("not-validated", fmt.Sprintf("The resolver didn't validate the answer for %s with DNSSEC, so it proves nothing. Is the name's zone signed, and is the resolver a validating one (Dit, hnsd)?", owner))
	}
	if len(records) == 0 {
		if owner == a.Owner {
			return fail("no-record", fmt.Sprintf("%s has no v=nostr1 record with a public key.", owner))
		}
		return fail("no-record", fmt.Sprintf("%s's own TXT record has no v=nostr1 record for %s.", owner, a.Address))
	}
	var keys []string
	for _, r := range records {
		if !contains(keys, r.PubKey) {
			keys = append(keys, r.PubKey)
		}
	}
	if len(keys) > 1 {
		return fail("ambiguous", fmt.Sprintf("%s names %d different keys for %s, so it isn't valid. The name's owner should keep one record.", owner, len(keys), a.Address))
	}
	// Several records for the same key: their relay lists together
	res := Resolution{OK: true, Address: a.Address, Owner: owner, PubKey: keys[0], Inbox: []string{}, Relays: []string{}}
	for _, r := range records {
		if res.Picture == "" && validPictureURL(r.Picture) {
			res.Picture = r.Picture
		}
		for _, u := range r.Inbox {
			if !contains(res.Inbox, u) {
				res.Inbox = append(res.Inbox, u)
			}
		}
		for _, u := range r.Relays {
			if !contains(res.Relays, u) {
				res.Relays = append(res.Relays, u)
			}
		}
	}
	return res
}

// Resolve looks up an address: its _nostr record, else the TXT record at
// the name itself (which can be on the Handshake chain). Every outcome is a
// Resolution; when neither gives a key, it's the _nostr record's.
func Resolve(ctx context.Context, lookup LookupTXT, address string) Resolution {
	a, err := ParseAddress(address)
	if err != nil {
		return Resolution{Code: "invalid-address", Reason: err.Error()}
	}
	var res Resolution
	if answer, err := lookup(ctx, a.Owner); err != nil {
		res = Resolution{Code: "unreachable", Reason: fmt.Sprintf("Couldn't ask the resolver about %s: %v", a.Owner, err), Address: a.Address, Owner: a.Owner}
	} else {
		res = decide(a, answer)
	}
	// A _nostr record decides; an ambiguous one is the owner's mistake to fix
	if res.OK || res.Code == "ambiguous" {
		return res
	}
	answer, err := lookup(ctx, a.Name)
	if err != nil {
		return res
	}
	if atName := decideAtName(a, answer); atName.OK || atName.Code == "ambiguous" {
		return atName
	}
	return res
}

// ---------- DNS ----------

const dnsTimeout = 6 * time.Second

// DNSLookup asks a resolver ("host" or "host:port", plain DNS over UDP, TCP
// when the answer is truncated) to recurse and report validation.
func DNSLookup(server string) (LookupTXT, error) {
	addr, err := DNSServer(server)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, owner string) (TXTAnswer, error) {
		packet, id, err := dnsQuery(owner)
		if err != nil {
			return TXTAnswer{}, err
		}
		answer, err := dnsExchange(ctx, "udp", addr, packet, id)
		if err == nil && len(answer) > 2 && answer[2]&0x02 != 0 {
			answer, err = dnsExchange(ctx, "tcp", addr, packet, id)
		}
		if err != nil {
			return TXTAnswer{}, err
		}
		return dnsParse(answer)
	}, nil
}

// DNSServer: "host:port" from "host", "host:port", "1.2.3.4", "2001:db8::1" or "[2001:db8::1]:5353"
func DNSServer(server string) (string, error) {
	s := strings.TrimSpace(server)
	if ip := net.ParseIP(s); ip != nil {
		return net.JoinHostPort(s, "53"), nil
	}
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		host, port = s, "53"
	}
	if host == "" || strings.ContainsAny(host, " /") {
		return "", fmt.Errorf("invalid DNS server %q", server)
	}
	return net.JoinHostPort(host, port), nil
}

func dnsQuery(owner string) ([]byte, uint16, error) { return dnsQueryType(owner, dnsmessage.TypeTXT) }

// A question with RD (recurse), AD (report validation) and an EDNS record
// with the DO bit (ask for signatures).
func dnsQueryType(owner string, qtype dnsmessage.Type) ([]byte, uint16, error) {
	name, err := dnsmessage.NewName(strings.TrimSuffix(owner, ".") + ".")
	if err != nil {
		return nil, 0, err
	}
	id := uint16(rand.IntN(0x10000))
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: id, RecursionDesired: true, AuthenticData: true})
	b.EnableCompression()
	if err := b.StartQuestions(); err != nil {
		return nil, 0, err
	}
	if err := b.Question(dnsmessage.Question{Name: name, Type: qtype, Class: dnsmessage.ClassINET}); err != nil {
		return nil, 0, err
	}
	if err := b.StartAdditionals(); err != nil {
		return nil, 0, err
	}
	var opt dnsmessage.ResourceHeader
	if err := opt.SetEDNS0(1232, dnsmessage.RCodeSuccess, true); err != nil {
		return nil, 0, err
	}
	if err := b.OPTResource(opt, dnsmessage.OPTResource{}); err != nil {
		return nil, 0, err
	}
	packet, err := b.Finish()
	return packet, id, err
}

func dnsExchange(ctx context.Context, network, addr string, packet []byte, id uint16) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, dnsTimeout)
	defer cancel()
	var d net.Dialer
	conn, err := d.DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	conn.SetDeadline(deadline)
	if network == "tcp" {
		// Each message is prefixed with its length
		framed := binary.BigEndian.AppendUint16(nil, uint16(len(packet)))
		if _, err := conn.Write(append(framed, packet...)); err != nil {
			return nil, err
		}
		var length [2]byte
		if _, err := io.ReadFull(conn, length[:]); err != nil {
			return nil, err
		}
		answer := make([]byte, binary.BigEndian.Uint16(length[:]))
		if _, err := io.ReadFull(conn, answer); err != nil {
			return nil, err
		}
		return answer, nil
	}
	if _, err := conn.Write(packet); err != nil {
		return nil, err
	}
	buf := make([]byte, 65535)
	for {
		n, err := conn.Read(buf)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
				return nil, fmt.Errorf("no answer from %s (timed out)", addr)
			}
			return nil, err
		}
		// Only the answer to our question
		if n >= 2 && binary.BigEndian.Uint16(buf) == id {
			return buf[:n], nil
		}
	}
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

var rcodeNames = map[dnsmessage.RCode]string{
	dnsmessage.RCodeSuccess: "NOERROR", dnsmessage.RCodeFormatError: "FORMERR", dnsmessage.RCodeServerFailure: "SERVFAIL",
	dnsmessage.RCodeNameError: "NXDOMAIN", dnsmessage.RCodeRefused: "REFUSED",
}

func dnsParse(packet []byte) (TXTAnswer, error) {
	var p dnsmessage.Parser
	header, err := p.Start(packet)
	if err != nil {
		return TXTAnswer{}, fmt.Errorf("unreadable DNS answer: %w", err)
	}
	out := TXTAnswer{Values: []string{}, Authenticated: header.AuthenticData, RCode: rcodeNames[header.RCode]}
	if out.RCode == "" {
		out.RCode = fmt.Sprintf("RCODE %d", header.RCode)
	}
	if err := p.SkipAllQuestions(); err != nil {
		return TXTAnswer{}, fmt.Errorf("unreadable DNS answer: %w", err)
	}
	for {
		h, err := p.AnswerHeader()
		if errors.Is(err, dnsmessage.ErrSectionDone) {
			break
		}
		if err != nil {
			return TXTAnswer{}, fmt.Errorf("unreadable DNS answer: %w", err)
		}
		if h.Type != dnsmessage.TypeTXT {
			if err := p.SkipAnswer(); err != nil {
				return TXTAnswer{}, err
			}
			continue
		}
		txt, err := p.TXTResource()
		if err != nil {
			return TXTAnswer{}, fmt.Errorf("unreadable TXT record: %w", err)
		}
		// One or more strings, joined (RFC 1035 3.3.14)
		out.Values = append(out.Values, strings.Join(txt.TXT, ""))
	}
	return out, nil
}
