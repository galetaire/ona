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
	r, _ = ParseRecord(" v = nostr1 ; PK=" + strings.ToUpper(testKey) + " ; relays = wss://nos.lol/ , wss://nos.lol ; inbox=wss://ona.galetaire,ws://10.0.0.2:4848 ; extra=1")
	if !reflect.DeepEqual(r, Record{testKey, []string{"wss://nos.lol"}, []string{"wss://ona.galetaire", "ws://10.0.0.2:4848"}}) {
		t.Errorf("spaced: %+v", r)
	}
	// Entries that aren't ws(s) URLs are skipped, the rest kept
	if r, _ := ParseRecord("v=nostr1;pk=" + testKey + ";inbox=https://example.com,wss://nos.lol,,wss://bad url"); !reflect.DeepEqual(r.Inbox, []string{"wss://nos.lol"}) {
		t.Errorf("inbox: %v", r.Inbox)
	}
	// The first pk wins
	if r, _ := ParseRecord("v=nostr1;pk=" + testKey + ";pk=" + testOther); r.PubKey != testKey {
		t.Error("first pk")
	}
	for _, bad := range []string{"v=nostr2;pk=" + testKey, "pk=" + testKey + ";v=nostr1", "v=nostr10;pk=" + testKey,
		"v=nostr1;pk=" + testKey[1:], "v=nostr1;pk=npub1sg6plzptd64u62a878hep2kev88swjh3tw00gjsfl8f237lmu63q0uf63m", "v=nostr1"} {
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
	if !reflect.DeepEqual(dns.queries, []string{"_nostr.galetaire", "hola._nostr.galetaire", "ana._nostr.galetaire"}) {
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
