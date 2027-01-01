package ona

// The same cases as packages/ona-resolve/test/resolve.test.js.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/nbd-wtf/go-nostr/nip19"
	"golang.org/x/net/dns/dnsmessage"
)

const (
	testKey   = "42a819c635a6b6ea09e62dff3cc78bdf08b4d00a4b037893e0acd569f6f68978"
	testOther = "ffa6edf6ac56d4501b81f5b0c875790a82bc3ec7a082679879d2b074e2327032"
)

// A lookup answering from a map, validated unless told otherwise
func mapLookup(records map[string][]string, edit ...func(*TXTAnswer)) LookupTXT {
	return func(_ context.Context, owner string) (TXTAnswer, error) {
		a := TXTAnswer{Values: records[owner], Authenticated: true, RCode: "NOERROR"}
		for _, e := range edit {
			e(&a)
		}
		return a, nil
	}
}

func TestAddresses(t *testing.T) {
	must := func(in string) Address {
		a, err := ParseAddress(in)
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		return a
	}
	if a := must("hola@galetaire"); a != (Address{"hola", "galetaire", "hola@galetaire", "hola._nostr.galetaire"}) {
		t.Errorf("hola@galetaire: %+v", a)
	}
	if a := must(" Galetaire. "); a != (Address{"_", "galetaire", "galetaire", "_nostr.galetaire"}) {
		t.Errorf("Galetaire.: %+v", a)
	}
	if must("_@galetaire").Owner != "_nostr.galetaire" || must("ana_b-1@blog.ismael").Owner != "ana_b-1._nostr.blog.ismael" {
		t.Error("owners")
	}
	long := "hola@" + strings.Repeat("a", 63) + "." + strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + "." + strings.Repeat("d", 63)
	for in, want := range map[string]string{
		"a.b@galetaire": "no dots", "-a@galetaire": "before @", "hola@": "isn't a Handshake name",
		"hola@gale taire": "isn't a Handshake name", "hola@-galetaire": "isn't a Handshake name",
		"hola@a..b": "isn't a Handshake name", long: "too long",
	} {
		if _, err := ParseAddress(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", in, err, want)
		}
	}
}

func TestRecords(t *testing.T) {
	r, ok := ParseRecord("v=nostr1;pk=" + testKey)
	if !ok || r.PubKey != testKey || len(r.Relays) != 0 || len(r.Inbox) != 0 {
		t.Errorf("plain: %+v", r)
	}
	r, _ = ParseRecord(" v = nostr1 ; PK=" + strings.ToUpper(testKey) + " ; relays = wss://nos.lol/ , wss://nos.lol ; inbox=wss://ona.galetaire,ws://10.0.0.2:4848 ; extra=1 ; pic=https://ona.galetaire/a.png")
	if !reflect.DeepEqual(r, Record{testKey, []string{"wss://nos.lol"}, []string{"wss://ona.galetaire", "ws://10.0.0.2:4848"}, "_", "https://ona.galetaire/a.png"}) {
		t.Errorf("spaced: %+v", r)
	}
	// Entries that aren't ws(s) URLs are skipped, the rest kept
	if r, _ := ParseRecord("v=nostr1;pk=" + testKey + ";inbox=https://example.com,wss://nos.lol,,wss://bad url"); !reflect.DeepEqual(r.Inbox, []string{"wss://nos.lol"}) {
		t.Errorf("inbox: %v", r.Inbox)
	}
	// An npub is the same key
	if r, _ := ParseRecord("v=nostr1;pk=npub1g25pn33456mw5z0x9hlne3utmuytf5q2fvph3ylq4n2knahk39uq6er745"); r.PubKey != "42a819c635a6b6ea09e62dff3cc78bdf08b4d00a4b037893e0acd569f6f68978" {
		t.Errorf("npub: %+v", r)
	}
	// The first pk wins
	if r, _ := ParseRecord("v=nostr1;pk=" + testKey + ";pk=" + testOther); r.PubKey != testKey {
		t.Error("first pk")
	}
	for _, bad := range []string{"v=nostr2;pk=" + testKey, "pk=" + testKey + ";v=nostr1", "v=nostr10;pk=" + testKey,
		"v=nostr1;pk=" + testKey[1:], "v=nostr1;pk=npub1g25qn33456mw5z0x9hlne3utmuytf5q2fvph3ylq4n2knahk39uq6er745",
		"v=nostr1;pk=nsec1vl029mgpspedva04g90vltkh6fvh240zqtv9k0t9af8935ke9laqsnlfe5", "v=nostr1"} {
		if _, ok := ParseRecord(bad); ok {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestResolve(t *testing.T) {
	ctx := context.Background()
	got := Resolve(ctx, mapLookup(map[string][]string{
		"hola._nostr.galetaire": {"google-site-verification=abc", "v=nostr1;pk=" + testKey + ";relays=wss://nos.lol;inbox=wss://ona.galetaire,wss://nos.lol"},
	}), "Hola@Galetaire")
	want := Resolution{OK: true, Address: "hola@galetaire", Owner: "hola._nostr.galetaire", PubKey: testKey,
		Inbox: []string{"wss://ona.galetaire", "wss://nos.lol"}, Relays: []string{"wss://nos.lol"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
	// Two records for the same key: their relays together
	got = Resolve(ctx, mapLookup(map[string][]string{"_nostr.galetaire": {"v=nostr1;pk=" + testKey + ";inbox=wss://a.example", "v=nostr1;pk=" + testKey + ";inbox=wss://b.example"}}), "galetaire")
	if !reflect.DeepEqual(got.Inbox, []string{"wss://a.example", "wss://b.example"}) {
		t.Errorf("merged: %v", got.Inbox)
	}

	records := map[string][]string{"_nostr.galetaire": {"v=nostr1;pk=" + testKey}}
	notValidated := func(a *TXTAnswer) { a.Authenticated = false }
	cases := []struct {
		address string
		lookup  LookupTXT
		code    string
	}{
		// Not validated: even a good record proves nothing
		{"galetaire", mapLookup(records, notValidated), "not-validated"},
		{"hola@galetaire", mapLookup(records), "no-record"},
		{"galetaire", mapLookup(map[string][]string{"_nostr.galetaire": {"v=nostr2;pk=" + testKey, "nostr:npub1abc"}}), "no-record"},
		{"galetaire", mapLookup(map[string][]string{"_nostr.galetaire": {"v=nostr1;pk=" + testKey, "v=nostr1;pk=" + testOther}}), "ambiguous"},
		{"galetaire", mapLookup(records, notValidated, func(a *TXTAnswer) { a.RCode = "SERVFAIL" }), "resolver-error"},
		{"galetaire", func(context.Context, string) (TXTAnswer, error) { return TXTAnswer{}, errors.New("timed out") }, "unreachable"},
		{"a.b@galetaire", mapLookup(records), "invalid-address"},
	}
	for _, c := range cases {
		if r := Resolve(ctx, c.lookup, c.address); r.OK || r.Code != c.code {
			t.Errorf("%s: got %s (%s), want %s", c.address, r.Code, r.Reason, c.code)
		}
	}
}

// The TXT record at the name itself, which can be on the Handshake chain:
// read when the _nostr record doesn't give a key.
func TestRecordAtName(t *testing.T) {
	ctx := context.Background()
	npub, _ := nip19.EncodePublicKey(testKey)
	onChain := map[string][]string{"galetaire": {
		"v=nostr1;pk=" + testKey + ";inbox=wss://ona.galetaire,wss://nos.lol",
		"v=nostr1; NAME=Hola ;pk=" + testOther,
		"some-site-verification=abc",
	}}
	// Each address gets its own record; the bare name, the one without name=
	got := Resolve(ctx, mapLookup(onChain), "galetaire")
	if !got.OK || got.PubKey != testKey || got.Owner != "galetaire" || !reflect.DeepEqual(got.Inbox, []string{"wss://ona.galetaire", "wss://nos.lol"}) {
		t.Errorf("galetaire: %+v", got)
	}
	if got := Resolve(ctx, mapLookup(onChain), "hola@galetaire"); !got.OK || got.PubKey != testOther {
		t.Errorf("hola@galetaire: %+v", got)
	}
	if got := Resolve(ctx, mapLookup(onChain), "ana@galetaire"); got.OK || got.Code != "no-record" || got.Owner != "ana._nostr.galetaire" {
		t.Errorf("ana@galetaire: %+v", got)
	}

	// nostr.name's record, for the bare name only
	for _, v := range []string{"nostr:" + npub, "nostr=" + strings.ToUpper(npub), " " + npub + " "} {
		lookup := mapLookup(map[string][]string{"galetaire": {v}})
		if got := Resolve(ctx, lookup, "galetaire"); !got.OK || got.PubKey != testKey || len(got.Inbox) != 0 {
			t.Errorf("%q: %+v", v, got)
		}
		if got := Resolve(ctx, lookup, "hola@galetaire"); got.OK {
			t.Errorf("%q named hola@galetaire", v)
		}
	}
	if got := Resolve(ctx, mapLookup(map[string][]string{"galetaire": {"nostr:npub1notakey"}}), "galetaire"); got.OK {
		t.Error("a bad npub was taken")
	}

	// A _nostr record decides, even when the name's record names another key
	both := map[string][]string{"_nostr.galetaire": {"v=nostr1;pk=" + testOther}, "galetaire": {"v=nostr1;pk=" + testKey}}
	if got := Resolve(ctx, mapLookup(both), "galetaire"); got.PubKey != testOther || got.Owner != "_nostr.galetaire" {
		t.Errorf("both: %+v", got)
	}

	// Only validated answers count, at either place
	lookup := func(validated map[string]bool) LookupTXT {
		return func(_ context.Context, owner string) (TXTAnswer, error) {
			if owner == "_nostr.galetaire" && !validated[owner] {
				return TXTAnswer{}, errors.New("no nameserver answers")
			}
			return TXTAnswer{Values: onChain[owner], Authenticated: validated[owner], RCode: "NOERROR"}, nil
		}
	}
	// No nameserver at all: the record on the chain is enough
	if got := Resolve(ctx, lookup(map[string]bool{"galetaire": true}), "galetaire"); !got.OK || got.PubKey != testKey {
		t.Errorf("without a nameserver: %+v", got)
	}
	// Not validated: the _nostr failure is what's reported
	if got := Resolve(ctx, lookup(map[string]bool{}), "galetaire"); got.OK || got.Code != "unreachable" {
		t.Errorf("not validated at the name: %+v", got)
	}

	// Two keys for one address is ambiguous there too
	two := map[string][]string{"galetaire": {"v=nostr1;pk=" + testKey, "nostr:" + npub, "v=nostr1;name=_;pk=" + testOther}}
	if got := Resolve(ctx, mapLookup(two), "galetaire"); got.OK || got.Code != "ambiguous" {
		t.Errorf("two keys: %+v", got)
	}
}

// ---------- over DNS ----------

type fakeResolver struct {
	addr    string
	mu      sync.Mutex
	queries []string
	// TLSA records (their wire data) by owner name
	tlsa map[string][][]byte
}

// startResolver answers TXT questions from records over UDP, with the AD flag
// unless ad is false, and rcode (0 = NOERROR; NXDOMAIN for unknown names).
// Values over 255 bytes are split into several strings, as DNS stores them.
func startResolver(t *testing.T, records map[string][]string, ad bool, rcode dnsmessage.RCode) *fakeResolver {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	f := &fakeResolver{addr: conn.LocalAddr().String(), tlsa: map[string][][]byte{}}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			var p dnsmessage.Parser
			h, err := p.Start(buf[:n])
			if err != nil {
				continue
			}
			q, err := p.Question()
			if err != nil {
				continue
			}
			owner := strings.TrimSuffix(q.Name.String(), ".")
			f.mu.Lock()
			f.queries = append(f.queries, owner)
			tlsa, isTLSA := f.tlsa[owner]
			f.mu.Unlock()
			values, known := records[owner]
			if q.Type == typeTLSA {
				values, known = nil, isTLSA
			}
			code := rcode
			if !known && code == dnsmessage.RCodeSuccess {
				code = dnsmessage.RCodeNameError
			}
			b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: h.ID, Response: true, RecursionDesired: true, RecursionAvailable: true, AuthenticData: ad, RCode: code})
			b.StartQuestions()
			b.Question(q)
			b.StartAnswers()
			for _, v := range values {
				var parts []string
				for len(v) > 255 {
					parts, v = append(parts, v[:255]), v[255:]
				}
				parts = append(parts, v)
				b.TXTResource(dnsmessage.ResourceHeader{Name: q.Name, Class: dnsmessage.ClassINET, TTL: 60}, dnsmessage.TXTResource{TXT: parts})
			}
			for _, data := range tlsa {
				if q.Type == typeTLSA {
					b.UnknownResource(dnsmessage.ResourceHeader{Name: q.Name, Type: typeTLSA, Class: dnsmessage.ClassINET, TTL: 60}, dnsmessage.UnknownResource{Type: typeTLSA, Data: data})
				}
			}
			out, err := b.Finish()
			if err == nil {
				conn.WriteTo(out, from)
			}
		}
	}()
	return f
}

func TestResolveOverDNS(t *testing.T) {
	ctx := context.Background()
	var relays []string
	for i := 0; i < 4; i++ {
		relays = append(relays, fmt.Sprintf("wss://relay-%d.a-rather-long-domain-name.example", i))
	}
	long := "v=nostr1;pk=" + testKey + ";relays=" + strings.Join(relays, ",") + ";inbox=wss://ona.galetaire"
	if len(long) <= 255 {
		t.Fatal("the long record should need several strings")
	}
	dns := startResolver(t, map[string][]string{
		"_nostr.galetaire":      {"v=nostr1;pk=" + testKey + ";inbox=wss://ona.galetaire,wss://nos.lol"},
		"hola._nostr.galetaire": {long},
	}, true, 0)
	lookup, err := DNSLookup(dns.addr)
	if err != nil {
		t.Fatal(err)
	}
	if r := Resolve(ctx, lookup, "galetaire"); !r.OK || r.PubKey != testKey || !reflect.DeepEqual(r.Inbox, []string{"wss://ona.galetaire", "wss://nos.lol"}) {
		t.Errorf("galetaire: %+v", r)
	}
	// A value split into several strings is joined before parsing
	if r := Resolve(ctx, lookup, "hola@galetaire"); !r.OK || len(r.Relays) != 4 || !reflect.DeepEqual(r.Inbox, []string{"wss://ona.galetaire"}) {
		t.Errorf("hola@galetaire: %+v", r)
	}
	// Validated NXDOMAIN: no record
	if r := Resolve(ctx, lookup, "ana@galetaire"); r.Code != "no-record" {
		t.Errorf("ana@galetaire: %+v", r)
	}
	dns.mu.Lock()
	defer dns.mu.Unlock()
	// ana's has no record, so the name's own TXT record is asked too
	if !reflect.DeepEqual(dns.queries, []string{"_nostr.galetaire", "hola._nostr.galetaire", "ana._nostr.galetaire", "galetaire"}) {
		t.Errorf("queries: %v", dns.queries)
	}
}

func TestResolveOverDNSUnvalidated(t *testing.T) {
	ctx := context.Background()
	records := map[string][]string{"_nostr.galetaire": {"v=nostr1;pk=" + testKey}}
	lookup, _ := DNSLookup(startResolver(t, records, false, 0).addr)
	if r := Resolve(ctx, lookup, "galetaire"); r.Code != "not-validated" {
		t.Errorf("a resolver that doesn't validate: %+v", r)
	}
	// SERVFAIL, as for broken signatures
	lookup, _ = DNSLookup(startResolver(t, records, false, dnsmessage.RCodeServerFailure).addr)
	if r := Resolve(ctx, lookup, "galetaire"); r.Code != "resolver-error" || !strings.Contains(r.Reason, "SERVFAIL") {
		t.Errorf("SERVFAIL: %+v", r)
	}
}
