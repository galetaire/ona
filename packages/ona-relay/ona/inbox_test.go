package ona

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fiatjaf/eventstore"
	"github.com/fiatjaf/khatru"
	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip13"
	"github.com/nbd-wtf/go-nostr/nip19"
	"github.com/nbd-wtf/go-nostr/nip44"

	"github.com/galetaire/ona/packages/ona-relay/relay"
)

func signerFor(t *testing.T, k key) *localSigner {
	t.Helper()
	s, err := newLocalSigner(k.sk)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// ---------- NIP-17 ----------

func TestNIP17(t *testing.T) {
	ctx := context.Background()
	alice, bob, eve := newKey(), newKey(), newKey()
	as, bs, es := signerFor(t, alice), signerFor(t, bob), signerFor(t, eve)

	rumor := NewRumor(alice.pk, []Recipient{{PubKey: bob.pk, Relay: "wss://ona.bob"}}, "hola", "first", "")
	wrap, err := SealAndWrap(ctx, as, rumor, bob.pk, 0)
	if err != nil {
		t.Fatal(err)
	}
	if wrap.PubKey == alice.pk || len(pTags(&wrap)) != 1 || pTags(&wrap)[0] != bob.pk {
		t.Fatal("the wrap should come from a random key, addressed to bob only")
	}
	if wrap.CreatedAt > nostr.Now() || wrap.CreatedAt < nostr.Now()-twoDays {
		t.Errorf("the wrap's time should be up to two days back: %d", wrap.CreatedAt)
	}
	got, err := Unwrap(ctx, bs, wrap)
	if err != nil {
		t.Fatal(err)
	}
	m := messageFrom(got)
	if m.ID != rumor.ID || m.From != alice.pk || m.Content != "hola" || m.Subject != "first" || len(m.To) != 1 || m.To[0] != bob.pk {
		t.Fatalf("unwrapped: %+v", m)
	}
	// Someone else can't open it
	if _, err := Unwrap(ctx, es, wrap); err == nil {
		t.Error("eve opened bob's message")
	}
	// A tampered wrap fails its signature
	bad := wrap
	bad.Content = wrap.Content[:len(wrap.Content)-4] + "AAAA"
	if _, err := Unwrap(ctx, bs, bad); err == nil {
		t.Error("a tampered wrap was opened")
	}
	// Eve seals a message that claims to be from alice: the seal's signer wins
	forged := NewRumor(alice.pk, []Recipient{{PubKey: bob.pk}}, "send money", "", "")
	sealed, _ := es.Encrypt(ctx, bob.pk, forged.String())
	seal := nostr.Event{Kind: kindSeal, CreatedAt: nostr.Now(), Tags: nostr.Tags{}, Content: sealed}
	es.Sign(ctx, &seal)
	wrapKey := nostr.GeneratePrivateKey()
	ck, _ := nip44.GenerateConversationKey(bob.pk, wrapKey)
	content, _ := nip44.Encrypt(seal.String(), ck)
	fw := nostr.Event{Kind: kindGiftWrap, CreatedAt: nostr.Now(), Tags: nostr.Tags{{"p", bob.pk}}, Content: content}
	fw.Sign(wrapKey)
	if _, err := Unwrap(ctx, bs, fw); err == nil || !strings.Contains(err.Error(), "another sender") {
		t.Errorf("a forged sender: %v", err)
	}
	// Proof of work on the wrap, signed after the nonce
	worked, err := SealAndWrap(ctx, as, rumor, bob.pk, 10)
	if err != nil {
		t.Fatal(err)
	}
	if nip13.Difficulty(worked.ID) < 10 {
		t.Errorf("difficulty %d, want 10", nip13.Difficulty(worked.ID))
	}
	if _, err := Unwrap(ctx, bs, worked); err != nil {
		t.Errorf("a wrap with work: %v", err)
	}
}

// ---------- a fake Clau (NIP-46) ----------

// fakeClau answers NIP-46 requests for user over relay. Like Clau, it answers
// a client that connects with the right secret (or after an approval, for
// secret "approve-me"), and refuses clients it doesn't know.
type fakeClau struct {
	user     key
	secret   string
	mu       sync.Mutex
	approved map[string]bool
	calls    map[string]int
}

func startFakeClau(t *testing.T, relayURL string, user key, secret string) *fakeClau {
	t.Helper()
	f := &fakeClau{user: user, secret: secret, approved: map[string]bool{}, calls: map[string]int{}}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	conn, err := DialRelay(ctx, relayURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(conn.Close)
	since := nostr.Now() - 5
	events, err := conn.Subscribe(ctx, nostr.Filter{Kinds: []int{KindNostrConnect}, Tags: nostr.TagMap{"p": {user.pk}}, Since: &since})
	if err != nil {
		t.Fatal(err)
	}
	// The relay counts the subscription a moment after it's asked for, and
	// drops requests until then. Clau can't read these, so it answers none.
	for start, stray := time.Now(), newKey(); ; time.Sleep(5 * time.Millisecond) {
		ev := nostr.Event{Kind: KindNostrConnect, CreatedAt: nostr.Now(), Tags: nostr.Tags{{"p", user.pk}}, Content: "listening?"}
		ev.Sign(stray.sk)
		if err := conn.Publish(ctx, ev); err == nil {
			break
		} else if time.Since(start) > 10*time.Second {
			t.Fatalf("Clau's relay: %v", err)
		}
	}
	local := &localSigner{user.sk, user.pk}
	go func() {
		for {
			var ev nostr.Event
			select {
			case <-ctx.Done():
				return
			case e, open := <-events:
				if !open {
					return
				}
				ev = e
			}
			ck, _ := nip44.GenerateConversationKey(ev.PubKey, user.sk)
			plain, err := nip44.Decrypt(ev.Content, ck)
			if err != nil {
				continue
			}
			var req struct {
				ID     string   `json:"id"`
				Method string   `json:"method"`
				Params []string `json:"params"`
			}
			json.Unmarshal([]byte(plain), &req)
			reply := func(result, errText string) {
				body, _ := json.Marshal(map[string]string{"id": req.ID, "result": result, "error": errText})
				content, _ := nip44.Encrypt(string(body), ck)
				out := nostr.Event{Kind: KindNostrConnect, CreatedAt: nostr.Now(), Tags: nostr.Tags{{"p", ev.PubKey}}, Content: content}
				out.Sign(user.sk)
				conn.Publish(ctx, out)
			}
			f.mu.Lock()
			f.calls[req.Method]++
			known := f.approved[ev.PubKey]
			f.mu.Unlock()
			if req.Method == "connect" {
				switch {
				case len(req.Params) > 1 && req.Params[1] == f.secret:
					f.approve(ev.PubKey)
					reply("ack", "")
				case len(req.Params) > 1 && req.Params[1] == "approve-me":
					reply("auth_url", "https://clau.example/#/nostr/approve?id=1")
					time.Sleep(100 * time.Millisecond)
					f.approve(ev.PubKey)
					reply("ack", "")
				default:
					reply("", "invalid secret")
				}
				continue
			}
			if !known {
				reply("", "This app isn’t connected to Clau. Connect it again with a new link.")
				continue
			}
			p := func(i int) string {
				if i < len(req.Params) {
					return req.Params[i]
				}
				return ""
			}
			switch req.Method {
			case "get_public_key":
				reply(user.pk, "")
			case "sign_event":
				var tmpl nostr.Event
				json.Unmarshal([]byte(p(0)), &tmpl)
				tmpl.Sign(user.sk)
				reply(tmpl.String(), "")
			case "nip44_encrypt":
				out, err := local.Encrypt(ctx, p(0), p(1))
				reply(out, errText(err))
			case "nip44_decrypt":
				out, err := local.Decrypt(ctx, p(0), p(1))
				reply(out, errText(err))
			default:
				reply("", "unsupported")
			}
		}
	}()
	return f
}

func (f *fakeClau) approve(client string) {
	f.mu.Lock()
	f.approved[client] = true
	f.mu.Unlock()
}

// forgetAll: Clau forgets its apps, as when its key is entered again.
func (f *fakeClau) forgetAll() {
	f.mu.Lock()
	f.approved = map[string]bool{}
	f.mu.Unlock()
}

// Clau forgets Ona: the inbox, the health check and the error say so, and
// a new link puts it right without signing out.
func TestBunkerForgotten(t *testing.T) {
	ctx := context.Background()
	user := newKey()
	relayURL := startRelay(t, user.pk)
	clau := startFakeClau(t, relayURL, user, "s3cret")
	link := "bunker://" + user.pk + "?relay=" + relayURL + "&secret=s3cret"
	signer, err := ConnectBunker(ctx, t.TempDir(), link, nil)
	if err != nil {
		t.Fatal(err)
	}
	here := startOna(t, 0, user.pk)
	in, err := NewInbox(t.TempDir(), mapLookup(nil), here.home(), here.url)
	if err != nil {
		t.Fatal(err)
	}
	in.UseSigner(signer)
	sign := func() error {
		ev := nostr.Event{Kind: 1, CreatedAt: nostr.Now(), Tags: nostr.Tags{}, Content: "hi"}
		return signer.Sign(ctx, &ev)
	}
	if err := sign(); err != nil || in.Status().SignerForgotten || signerForgotten(signer) {
		t.Fatalf("connected: %v %v", err, in.Status().SignerForgotten)
	}

	clau.forgetAll()
	if err := sign(); err == nil || !strings.Contains(err.Error(), "isn’t connected to Clau") {
		t.Fatalf("after Clau forgot Ona: %v", err)
	}
	if !in.Status().SignerForgotten {
		t.Fatalf("the inbox doesn't say Clau forgot Ona (signer: %v)", signerForgotten(signer))
	}
	var clauCheck string
	for _, c := range in.Check(ctx).Steps {
		if c.Title == "Clau" {
			clauCheck = c.Status + ": " + c.Detail
		}
	}
	if !strings.HasPrefix(clauCheck, "fail: Clau no longer knows Ona") {
		t.Errorf("health check: %q", clauCheck)
	}

	// A new link: a new client key, which Clau approves; the flag is the old one's
	fresh, err := ConnectBunker(ctx, t.TempDir(), link, nil)
	if err != nil {
		t.Fatal(err)
	}
	in.UseSigner(fresh)
	if in.Status().SignerForgotten {
		t.Fatal("still forgotten after a new link")
	}
	ev := nostr.Event{Kind: 1, CreatedAt: nostr.Now(), Tags: nostr.Tags{}, Content: "again"}
	if err := fresh.Sign(ctx, &ev); err != nil {
		t.Fatal(err)
	}

	// Only the signer's own words count
	for msg, want := range map[string]bool{
		"This app isn’t connected to Clau. Connect it again with a new link.": true,
		"This app isn't connected": true, "not connected": true, "unknown app: connect first": true,
		"invalid secret": false, "user denied": false, "Can’t sign this event: no kind.": false, "connected": false,
	} {
		if notConnected(msg) != want {
			t.Errorf("notConnected(%q) = %v", msg, !want)
		}
	}
}

func errText(err error) string {
	if err != nil {
		return err.Error()
	}
	return ""
}

func TestBunker(t *testing.T) {
	ctx := context.Background()
	user := newKey()
	// Clau answers apps through relays that take NIP-46 traffic to and from its key
	relayURL := startRelay(t, user.pk)
	clau := startFakeClau(t, relayURL, user, "s3cret")
	dir := t.TempDir()
	link := "bunker://" + user.pk + "?relay=" + relayURL + "&secret=s3cret"

	if _, err := ConnectBunker(ctx, dir, "bunker://"+user.pk+"?relay="+relayURL+"&secret=wrong", nil); err == nil || !strings.Contains(err.Error(), "invalid secret") {
		t.Fatalf("a wrong secret: %v", err)
	}
	signer, err := ConnectBunker(ctx, dir, link, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer signer.Close()
	if signer.PublicKey() != user.pk {
		t.Fatalf("public key %s, want %s", signer.PublicKey(), user.pk)
	}
	ev := nostr.Event{Kind: 1, CreatedAt: nostr.Now(), Tags: nostr.Tags{}, Content: "signed in Clau"}
	if err := signer.Sign(ctx, &ev); err != nil {
		t.Fatal(err)
	}
	if ok, _ := ev.CheckSignature(); !ok || ev.PubKey != user.pk {
		t.Fatal("bad signature from the bunker")
	}
	friend := newKey()
	sealed, err := signer.Encrypt(ctx, friend.pk, "between us")
	if err != nil {
		t.Fatal(err)
	}
	if plain, _ := signerFor(t, friend).Decrypt(ctx, user.pk, sealed); plain != "between us" {
		t.Fatalf("friend read %q", plain)
	}
	if plain, err := signer.Decrypt(ctx, friend.pk, sealed); err != nil || plain != "between us" {
		t.Fatalf("decrypt: %q %v", plain, err)
	}

	// The session is saved, and works again after a restart
	if info, err := os.Stat(filepath.Join(dir, "signer.json")); err != nil || info.Size() == 0 {
		t.Fatalf("signer.json: %v", err)
	}
	again, err := SavedBunker(dir, nil)
	if err != nil || again == nil {
		t.Fatalf("saved: %v", err)
	}
	defer again.Close()
	ev2 := nostr.Event{Kind: 1, CreatedAt: nostr.Now(), Tags: nostr.Tags{}, Content: "after a restart"}
	if err := again.Sign(ctx, &ev2); err != nil {
		t.Fatal(err)
	}

	// An approval first: the URL reaches onAuth, then the connection completes
	var authURL string
	var amu sync.Mutex
	approved, err := ConnectBunker(ctx, t.TempDir(), "bunker://"+user.pk+"?relay="+relayURL+"&secret=approve-me", func(u string) {
		amu.Lock()
		authURL = u
		amu.Unlock()
	})
	if err != nil {
		t.Fatal(err)
	}
	approved.Close()
	amu.Lock()
	if authURL != "https://clau.example/#/nostr/approve?id=1" {
		t.Errorf("auth URL: %q", authURL)
	}
	amu.Unlock()

	if err := ForgetBunker(dir); err != nil {
		t.Fatal(err)
	}
	if s, err := SavedBunker(dir, nil); s != nil || err != nil {
		t.Fatalf("after forgetting: %v %v", s, err)
	}
	clau.mu.Lock()
	defer clau.mu.Unlock()
	if clau.calls["sign_event"] != 2 {
		t.Errorf("sign_event calls: %d", clau.calls["sign_event"])
	}
}

// The first relay up is one the signer doesn't hear on: the request
// reaches it through the relay that connects after (Clau and
// relay.primal.net, 9 December 2026)
func TestBunkerLateRelay(t *testing.T) {
	user := newKey()
	deaf := startRelay(t, user.pk)
	heard := startRelay(t, user.pk)
	startFakeClau(t, heard, user, "s3cret")
	// The relay Clau hears on answers the connection slowly, so the deaf
	// one is up first
	target, _ := url.Parse("http" + strings.TrimPrefix(heard, "ws"))
	proxy := httputil.NewSingleHostReverseProxy(target)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(500 * time.Millisecond)
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(slow.Close)
	slowURL := "ws" + strings.TrimPrefix(slow.URL, "http")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	signer, err := ConnectBunker(ctx, t.TempDir(), "bunker://"+user.pk+"?relay="+deaf+"&relay="+slowURL+"&secret=s3cret", nil)
	if err != nil {
		t.Fatalf("connecting with the signer on the second relay: %v", err)
	}
	signer.Close()
}

func TestBunkerLinks(t *testing.T) {
	pk := newKey().pk
	l, err := ParseBunkerLink("bunker://" + pk + "?relay=wss%3A%2F%2Frelay.primal.net%2F&relay=wss://nos.lol&secret=abc")
	if err != nil || l.Remote != pk || l.Secret != "abc" || len(l.Relays) != 2 || l.Relays[0] != "wss://relay.primal.net" {
		t.Fatalf("%+v %v", l, err)
	}
	for _, bad := range []string{"nostrconnect://" + pk + "?relay=wss://nos.lol", "bunker://abc?relay=wss://nos.lol", "bunker://" + pk} {
		if _, err := ParseBunkerLink(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

// ---------- the inbox ----------

type ona struct {
	dir   string // its data folder: an Inbox there serves the files it sends
	url   string
	relay *khatru.Relay
	db    eventstore.Store
	rules *relay.Rules
}

// home: this relay as an inbox's home
func (o ona) home() relay.Home { return relay.Home{Store: o.db, Relay: o.relay, Rules: o.rules} }

func startOna(t *testing.T, minPow int, owners ...string) ona {
	t.Helper()
	db := relay.NewMemoryStore()
	rules := relay.NewRules(owners, minPow)
	dir := t.TempDir()
	filesDir := filepath.Join(dir, "files", "sent")
	var url string
	r := relay.Build("", rules, func(w http.ResponseWriter, req *http.Request) bool {
		return ServeBlob(filesDir, w, req) || ServeUpload(filesDir, url, rules.IsOwner, w, req) || ServeProbe(w, req)
	})
	relay.AttachStore(r, db)
	server := httptest.NewServer(r)
	t.Cleanup(server.Close)
	url = "ws" + strings.TrimPrefix(server.URL, "http")
	return ona{dir, url, r, db, rules}
}

// readAs reads, signed in as k, the wraps a relay holds for k, opened.
func readAs(t *testing.T, url string, k key) []Message {
	t.Helper()
	c := connect(t, url, &k)
	events, reason := c.query(nostr.Filter{Kinds: []int{kindGiftWrap}, Tags: nostr.TagMap{"p": {k.pk}}})
	if reason != "" {
		t.Fatalf("reading %s: %s", url, reason)
	}
	var out []Message
	for _, w := range events {
		r, err := Unwrap(context.Background(), signerFor(t, k), w)
		if err != nil {
			continue // the test's junk wraps
		}
		out = append(out, messageFrom(r))
	}
	return out
}

func waitRefresh(t *testing.T, in *Inbox, remote bool) InboxStatus {
	t.Helper()
	// StartRefresh joins one already running, which may have read the relays
	// before the test's mail got there: that one ends first
	in.mu.Lock()
	running, done := in.refreshing, in.refreshDone
	in.mu.Unlock()
	if running {
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Fatal("the refresh already running didn't finish")
		}
	}
	select {
	case <-in.StartRefresh(remote):
	case <-time.After(20 * time.Second):
		t.Fatal("the refresh didn't finish")
	}
	return in.Status()
}

func TestInbox(t *testing.T) {
	ctx := context.Background()
	me, friend, stranger := newKey(), newKey(), newKey()
	mySigner, friendSigner := signerFor(t, me), signerFor(t, friend)

	here := startOna(t, 0, me.pk)             // this Umbrel's relay
	myOther := startOna(t, 0, me.pk)          // my second inbox relay (like nos.lol)
	friendsRelay := startOna(t, 8, friend.pk) // asks for 8 bits of work
	usual := defaultRelays
	defaultRelays = []string{friendsRelay.url} // where kind 10050 lists are looked up
	t.Cleanup(func() { defaultRelays = usual })

	lookup := mapLookup(map[string][]string{
		"_nostr.mine":        {"v=nostr1;pk=" + me.pk + ";inbox=" + here.url + "," + myOther.url},
		"friend._nostr.test": {"v=nostr1;pk=" + friend.pk + ";inbox=" + friendsRelay.url},
		"_nostr.nokey.test":  {"v=nostr1;pk=" + stranger.pk},
		"_nostr.unsigned":    {"v=nostr1;pk=" + friend.pk + ";inbox=" + friendsRelay.url},
	}, func(a *TXTAnswer) {})
	unsignedAware := func(ctx context.Context, owner string) (TXTAnswer, error) {
		a, err := lookup(ctx, owner)
		if owner == "_nostr.unsigned" {
			a.Authenticated = false
		}
		return a, err
	}
	dir := t.TempDir()
	in, err := NewInbox(dir, unsignedAware, here.home(), here.url)
	if err != nil {
		t.Fatal(err)
	}
	if s := in.Status(); s.Connected {
		t.Fatal("connected before any signer")
	}
	// The settings page asks who you are, without the mail
	nameAPI := func(method, path, body string) (int, map[string]any) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("X-Ona", "1")
		rec := httptest.NewRecorder()
		in.ServeAPI(rec, req)
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		return rec.Code, out
	}
	if _, n := nameAPI("GET", "/api/inbox/address", ""); n["connected"] != false || n["address"] != nil {
		t.Fatalf("name before any signer: %v", n)
	}
	in.UseSigner(mySigner)
	if _, n := nameAPI("GET", "/api/inbox/address", ""); n["connected"] != true || n["pubkey"] != me.pk || n["address"] != nil || n["addressOk"] != nil {
		t.Fatalf("name with no address: %v", n)
	}
	if code, n := nameAPI("PUT", "/api/inbox/address?brief", `{"address":"friend@test"}`); code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(n["error"]), "names the key") {
		t.Fatalf("someone else's address from settings: %d %v", code, n)
	}

	// My address must name my key
	if _, err := in.SetAddress(ctx, "friend@test"); err == nil || !strings.Contains(err.Error(), "names the key") {
		t.Fatalf("someone else's address: %v", err)
	}
	if _, err := in.SetAddress(ctx, "unsigned"); err == nil || !strings.Contains(err.Error(), "DNSSEC") {
		t.Fatalf("an unvalidated address: %v", err)
	}
	if code, n := nameAPI("PUT", "/api/inbox/address?brief", `{"address":"mine"}`); code != http.StatusOK || n["address"] != "mine" || n["addressOk"] != true || n["messages"] != nil {
		t.Fatalf("my address from settings: %d %v", code, n)
	}
	if npub, _ := nip19.EncodePublicKey(me.pk); fmt.Sprint(nameAPI("GET", "/api/inbox/address", "")) != fmt.Sprint(200, map[string]any{"connected": true, "pubkey": me.pk, "npub": npub, "address": "mine", "addressOk": true}) {
		t.Fatal("the name after setting it")
	}

	// The friend writes to me, once to each of my inbox relays
	toMe := func(text string, relayURL string) nostr.Event {
		rumor := NewRumor(friend.pk, []Recipient{{PubKey: me.pk}}, text, "plans", "")
		wrap, err := SealAndWrap(ctx, friendSigner, rumor, me.pk, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := connect(t, relayURL, nil).publish(wrap); err != nil {
			t.Fatal(err)
		}
		return rumor
	}
	first := toMe("hola, here", here.url)
	second := toMe("and on your other relay", myOther.url)
	// Noise: a wrap I can't open
	junk := wrapFor(t, me.pk)
	if err := connect(t, here.url, nil).publish(junk); err != nil {
		t.Fatal(err)
	}

	s := waitRefresh(t, in, true)
	if !s.Connected || !s.IsOwner || s.Address != "mine" || s.AddressOK == nil || !*s.AddressOK {
		t.Fatalf("status: %+v", s)
	}
	if len(s.RelayErrors) != 0 {
		t.Fatalf("relay errors: %v", s.RelayErrors)
	}
	if len(s.Messages) != 2 || s.Failed != 1 {
		t.Fatalf("got %d messages, %d failed: %+v", len(s.Messages), s.Failed, s.Messages)
	}
	if age := time.Now().Unix() - s.CheckedAt; age < 0 || age > 60 {
		t.Fatalf("checked at %d, %d s ago", s.CheckedAt, age)
	}
	ids := map[string]bool{s.Messages[0].ID: true, s.Messages[1].ID: true}
	if !ids[first.ID] || !ids[second.ID] {
		t.Fatal("missing a message")
	}

	// Replying by name: DNSSEC lookup, proof of work for the friend's relay,
	// and my copy straight into this relay
	// Written as a draft first: sending deletes it
	draft, err := in.SaveDraft(ctx, Draft{To: "friend@test", Text: "see you", ReplyTo: first.ID})
	if err != nil || len(in.Status().Drafts) != 1 {
		t.Fatalf("draft: %v", err)
	}
	res, err := in.Send(ctx, SendRequest{To: "friend@test", Text: "see you there", Subject: "plans", ReplyTo: first.ID, Draft: draft.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Status().Drafts) != 0 {
		t.Error("the draft is still there after sending")
	}
	if !res.Delivered || len(res.Deliveries) != 2 || res.Deliveries[0].Label != "your copy" || !res.Deliveries[0].Results[0].OK {
		t.Fatalf("send: %+v", res)
	}
	got := readAs(t, friendsRelay.url, friend)
	if len(got) != 1 || got[0].Content != "see you there" || got[0].From != me.pk || got[0].ReplyTo != first.ID {
		t.Fatalf("the friend got %+v", got)
	}
	mine := readAs(t, here.url, me)
	found := false
	for _, m := range mine {
		found = found || m.ID == res.ID
	}
	if !found {
		t.Fatal("my copy isn't on this relay")
	}
	s = in.Status()
	if len(s.Messages) != 3 || s.Contacts[friend.pk] != "friend@test" {
		t.Fatalf("after sending: %d messages, contacts %v", len(s.Messages), s.Contacts)
	}

	// By npub: the friend's kind 10050 list says where
	list := nostr.Event{Kind: kindInboxList, CreatedAt: nostr.Now(), Tags: nostr.Tags{{"relay", friendsRelay.url}}}
	list.Sign(friend.sk)
	if err := connect(t, friendsRelay.url, nil).publish(list); err != nil {
		t.Fatal(err)
	}
	npub, _ := nip19.EncodePublicKey(friend.pk)
	if res, err := in.Send(ctx, SendRequest{To: npub, Text: "by key"}); err != nil || !res.Delivered || res.Deliveries[1].Label != "friend@test" {
		t.Fatalf("by npub: %+v %v", res, err)
	}

	// What can't be sent
	for to, want := range map[string]string{
		"unsigned":   "DNSSEC",
		"nokey.test": "no inbox relays",
		"nobody.x":   "no v=nostr1 record",
		"mine":       "only you",
		"":           "who to",
	} {
		if _, err := in.Send(ctx, SendRequest{To: to, Text: "x"}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("to %q: %v, want %q", to, err, want)
		}
	}

	// Naming a sender checks their address
	if _, err := in.NameContact(ctx, stranger.pk, "friend@test"); err == nil {
		t.Error("named a stranger after the friend's address")
	}
	if _, err := in.NameContact(ctx, stranger.pk, "nokey.test"); err != nil {
		t.Fatal(err)
	}
	// Kept across restarts
	again, err := NewInbox(dir, unsignedAware, here.home(), here.url)
	if err != nil || again.state.Address != "mine" || again.state.Contacts[stranger.pk] != "nokey.test" {
		t.Fatalf("inbox.json: %+v %v", again.state, err)
	}

	// Another signer: what was opened is forgotten
	in.UseSigner(friendSigner)
	if s := in.Status(); len(s.Messages) != 0 || s.IsOwner {
		t.Fatalf("after switching: %+v", s)
	}
}

func TestInboxAPI(t *testing.T) {
	me := newKey()
	here := startOna(t, 0, me.pk)
	in, err := NewInbox(t.TempDir(), mapLookup(nil), here.home(), here.url)
	if err != nil {
		t.Fatal(err)
	}
	in.connect = func(_ context.Context, _, link string, onAuth func(string)) (Signer, error) {
		onAuth("https://clau.example/approve")
		time.Sleep(50 * time.Millisecond)
		return signerFor(t, me), nil
	}
	f := apiOf{in}
	xona := map[string]string{"X-Ona": "1"}

	if code, _ := f.do("GET", "/api/inbox", "", nil); code != http.StatusForbidden {
		t.Fatalf("without X-Ona: %d", code)
	}
	if code, out := f.do("GET", "/api/inbox", "", xona); code != http.StatusOK || out["connected"] != false {
		t.Fatalf("status: %d %v", code, out)
	}
	if code, out := f.do("POST", "/api/inbox/connect", `{"link": "nostrconnect://x"}`, xona); code != http.StatusBadRequest || !strings.Contains(out["error"].(string), "bunker://") {
		t.Fatalf("a bad link: %d %v", code, out)
	}
	if code, out := f.do("POST", "/api/inbox/connect", `{"link": "bunker://`+me.pk+`?relay=wss://relay.example"}`, xona); code != http.StatusOK || out["connecting"] != true {
		t.Fatalf("connect: %d %v", code, out)
	}
	var out map[string]any
	for tries := 0; tries < 50; tries++ {
		_, out = f.do("GET", "/api/inbox", "", xona)
		if out["connected"] == true {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if out["connected"] != true || out["pubkey"] != me.pk || out["isOwner"] != true {
		t.Fatalf("connected: %v", out)
	}
	if code, out := f.do("POST", "/api/inbox/send", `{"to": "", "text": "x"}`, xona); code != http.StatusBadRequest || !strings.Contains(out["error"].(string), "who to") {
		t.Fatalf("send to nobody: %d %v", code, out)
	}
	if code, out := f.do("POST", "/api/inbox/marks", `{"ids": []}`, xona); code != http.StatusBadRequest || !strings.Contains(out["error"].(string), "which messages") {
		t.Fatalf("marks without ids: %d %v", code, out)
	}
	if code, out := f.do("POST", "/api/inbox/empty-trash", ``, xona); code != http.StatusOK || out["marks"] == nil {
		t.Fatalf("empty trash: %d %v", code, out)
	}
	if code, out := f.do("POST", "/api/inbox/accept", `{"keys": ["`+strings.Repeat("ab", 32)+`"], "accept": true}`, xona); code != http.StatusOK || out["known"].(map[string]any)[strings.Repeat("ab", 32)] != true {
		t.Fatalf("accept: %d %v", code, out)
	}
	if code, out := f.do("POST", "/api/inbox/accept", `{"keys": ["npub1x"], "accept": true}`, xona); code != http.StatusBadRequest {
		t.Fatalf("accept a bad key: %d %v", code, out)
	}
	if code, out := f.do("POST", "/api/inbox/disconnect", ``, xona); code != http.StatusOK || out["connected"] != false {
		t.Fatalf("disconnect: %d %v", code, out)
	}
}

// ONA_NSEC: a test key as nsec or hex; the inbox reports it and keeps Clau's
// connect and disconnect out of the way.
func TestTestKey(t *testing.T) {
	me := newKey()
	nsec, _ := nip19.EncodePrivateKey(me.sk)
	npub, _ := nip19.EncodePublicKey(me.pk)
	for _, value := range []string{nsec, me.sk, strings.ToUpper(me.sk), "  " + nsec + "\n"} {
		s, err := TestKeySigner(value)
		if err != nil || s.PublicKey() != me.pk {
			t.Errorf("%q: %v", value, err)
		}
	}
	for _, value := range []string{npub, "nsec1nope", me.sk[:63], "hola"} {
		_, err := TestKeySigner(value)
		if err == nil {
			t.Errorf("%q was taken", value)
		} else if strings.Contains(err.Error(), value) {
			t.Errorf("the error repeats the value: %v", err)
		}
	}

	here := startOna(t, 0, me.pk)
	in, err := NewInbox(t.TempDir(), mapLookup(nil), here.home(), here.url)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := TestKeySigner(nsec)
	in.UseTestKey(s)
	if st := in.Status(); !st.Connected || !st.TestKey || st.PubKey != me.pk || !st.IsOwner {
		t.Fatalf("status: %+v", st)
	}
	if err := in.Connect("bunker://" + me.pk + "?relay=wss://relay.example"); err != errTestKey {
		t.Errorf("connect: %v", err)
	}
	if err := in.Disconnect(); err != errTestKey || !in.Status().Connected {
		t.Errorf("disconnect: %v", err)
	}
	in.UseSigner(s)
	if in.Status().TestKey {
		t.Error("still a test key after UseSigner")
	}
}

// Folders, read and starred marks; emptying Trash deletes this relay's copy,
// and a copy left on another relay stays hidden after a restart.
func TestMarks(t *testing.T) {
	ctx := context.Background()
	me, friend := newKey(), newKey()
	here := startOna(t, 0, me.pk)
	other := startOna(t, 0, me.pk) // like nos.lol: its copies can't be deleted
	lookup := mapLookup(map[string][]string{
		"_nostr.mine": {"v=nostr1;pk=" + me.pk + ";inbox=" + here.url + "," + other.url},
	}, func(a *TXTAnswer) {})
	dir := t.TempDir()
	open := func() *Inbox {
		in, err := NewInbox(dir, lookup, here.home(), here.url)
		if err != nil {
			t.Fatal(err)
		}
		in.UseSigner(signerFor(t, me))
		return in
	}
	in := open()
	if _, err := in.SetAddress(ctx, "mine"); err != nil {
		t.Fatal(err)
	}
	toMe := func(text string, relays ...string) (nostr.Event, nostr.Event) {
		rumor := NewRumor(friend.pk, []Recipient{{PubKey: me.pk}}, text, "plans", "")
		wrap, err := SealAndWrap(ctx, signerFor(t, friend), rumor, me.pk, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range relays {
			if err := connect(t, r, nil).publish(wrap); err != nil {
				t.Fatal(err)
			}
		}
		return rumor, wrap
	}
	a, aWrap := toMe("one", here.url)
	b, bWrap := toMe("two", here.url, other.url) // on both relays
	c, _ := toMe("three", here.url)
	if s := waitRefresh(t, in, true); len(s.Messages) != 3 || len(s.Marks) != 0 {
		t.Fatalf("status: %d messages, marks %v", len(s.Messages), s.Marks)
	}

	str, yes := func(s string) *string { return &s }, true
	if err := in.Mark(MarkRequest{IDs: []string{a.ID}, Folder: str("spam")}); err == nil {
		t.Error("took a folder that doesn't exist")
	}
	if err := in.Mark(MarkRequest{IDs: []string{strings.Repeat("0", 64)}, Read: &yes}); err == nil {
		t.Error("marked a message that isn't here")
	}
	for _, req := range []MarkRequest{
		{IDs: []string{a.ID}, Folder: str("archive")},
		{IDs: []string{b.ID, c.ID}, Read: &yes},
		{IDs: []string{c.ID}, Starred: &yes},
	} {
		if err := in.Mark(req); err != nil {
			t.Fatal(err)
		}
	}
	marks := in.Status().Marks
	if marks[a.ID].Folder != "archive" || marks[a.ID].At == 0 || !marks[b.ID].Read || !marks[c.ID].Read || !marks[c.ID].Starred {
		t.Fatalf("marks: %+v", marks)
	}
	// Back to the inbox, and a mark with nothing left is dropped
	if err := in.Mark(MarkRequest{IDs: []string{a.ID}, Folder: str("inbox")}); err != nil {
		t.Fatal(err)
	}
	if _, ok := in.Status().Marks[a.ID]; ok {
		t.Errorf("an empty mark was kept: %+v", in.Status().Marks[a.ID])
	}

	// Trash, then empty it
	if err := in.Mark(MarkRequest{IDs: []string{a.ID, b.ID}, Folder: str("trash")}); err != nil {
		t.Fatal(err)
	}
	if n, err := in.EmptyTrash(ctx); err != nil || n != 2 {
		t.Fatalf("empty trash: %d, %v", n, err)
	}
	if s := in.Status(); len(s.Messages) != 1 || s.Messages[0].ID != c.ID {
		t.Fatalf("after emptying: %+v", s.Messages)
	}
	stored := func(db interface {
		QueryEvents(context.Context, nostr.Filter) (chan *nostr.Event, error)
	}, id string) bool {
		ch, err := db.QueryEvents(ctx, nostr.Filter{IDs: []string{id}})
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for range ch {
			found = true
		}
		return found
	}
	if stored(here.db, aWrap.ID) || stored(here.db, bWrap.ID) {
		t.Error("this relay still holds a deleted message")
	}
	if !stored(other.db, bWrap.ID) {
		t.Error("the other relay's copy should still be there (it can't be deleted)")
	}

	// After a restart, the other relay's copy stays hidden, and marks are kept
	in = open()
	s := waitRefresh(t, in, true)
	if len(s.Messages) != 1 || s.Messages[0].ID != c.ID || !s.Marks[c.ID].Starred {
		t.Fatalf("after a restart: %+v, marks %+v", s.Messages, s.Marks)
	}

	// Trash empties itself after 30 days
	if err := in.Mark(MarkRequest{IDs: []string{c.ID}, Folder: str("trash")}); err != nil {
		t.Fatal(err)
	}
	if n, _ := in.purgeTrash(ctx, time.Now().Add(-trashFor)); n != 0 {
		t.Fatal("deleted mail that went to Trash just now")
	}
	in.mu.Lock()
	m := in.state.Marks[c.ID]
	m.At = time.Now().Add(-trashFor - time.Hour).Unix()
	in.state.Marks[c.ID] = m
	in.mu.Unlock()
	if n, err := in.purgeTrash(ctx, time.Now().Add(-trashFor)); n != 1 || err != nil {
		t.Fatalf("30 days on: %d, %v", n, err)
	}
	if s := in.Status(); len(s.Messages) != 0 {
		t.Fatalf("left: %+v", s.Messages)
	}
}

// Drafts: encrypted to yourself in this relay's store, replaced on each save,
// opened again after a restart, and deleted by blanking them (NIP-37).
func TestDrafts(t *testing.T) {
	ctx := context.Background()
	me, friend := newKey(), newKey()
	friendNpub, _ := nip19.EncodePublicKey(friend.pk)
	here := startOna(t, 0, me.pk)
	open := func() *Inbox {
		in, err := NewInbox(t.TempDir(), mapLookup(nil), here.home(), here.url)
		if err != nil {
			t.Fatal(err)
		}
		in.UseSigner(signerFor(t, me))
		return in
	}
	stored := func() []nostr.Event {
		ch, err := here.db.QueryEvents(ctx, nostr.Filter{Kinds: []int{kindDraft}, Authors: []string{me.pk}})
		if err != nil {
			t.Fatal(err)
		}
		var out []nostr.Event
		for ev := range ch {
			out = append(out, *ev)
		}
		return out
	}
	in := open()
	if _, err := (&Inbox{}).SaveDraft(ctx, Draft{Text: "x"}); err == nil {
		t.Error("saved a draft with no signer")
	}
	for _, bad := range []Draft{{ID: "NOT-AN-ID", Text: "x"}, {Text: "x", ReplyTo: "nope"}, {Text: strings.Repeat("a", maxDraftText+1)}} {
		if _, err := in.SaveDraft(ctx, bad); err == nil {
			t.Errorf("took %+v", bad.ID)
		}
	}

	d, err := in.SaveDraft(ctx, Draft{To: "hola@galetaire, " + friendNpub, Subject: "plans", Text: "secret plans"})
	if err != nil || !draftIDRE.MatchString(d.ID) {
		t.Fatalf("save: %+v %v", d, err)
	}
	d.Text = "secret plans, part two"
	if _, err := in.SaveDraft(ctx, d); err != nil {
		t.Fatal(err)
	}
	evs := stored()
	if len(evs) != 1 {
		t.Fatalf("%d draft events in the store, want 1 (replaced)", len(evs))
	}
	ev := evs[0]
	if ev.Tags.GetD() != d.ID || strings.Contains(ev.Content, "secret") || ev.Tags.GetFirst([]string{"k", "14"}) == nil || ev.Tags.GetFirst([]string{"expiration", ""}) == nil {
		t.Fatalf("draft event: %+v", ev)
	}
	if ok, _ := ev.CheckSignature(); !ok {
		t.Fatal("the draft event isn't signed")
	}

	// After a restart it opens again, recipients and all
	in = open()
	s := waitRefresh(t, in, false)
	if len(s.Drafts) != 1 {
		t.Fatalf("drafts after a restart: %+v", s.Drafts)
	}
	got := s.Drafts[0]
	if got.ID != d.ID || got.Text != "secret plans, part two" || got.Subject != "plans" || got.To != d.To {
		t.Fatalf("reopened: %+v", got)
	}

	// Saving it empty deletes it, by blanking (NIP-37), for good
	if _, err := in.SaveDraft(ctx, Draft{ID: d.ID}); err != nil {
		t.Fatal(err)
	}
	if evs := stored(); len(evs) != 1 || evs[0].Content != "" {
		t.Fatalf("after deleting: %+v", evs)
	}
	if len(in.Status().Drafts) != 0 {
		t.Fatal("still listed after deleting")
	}
	in = open()
	if s := waitRefresh(t, in, false); len(s.Drafts) != 0 {
		t.Fatalf("a deleted draft came back: %+v", s.Drafts)
	}
}

// Requests: senders you've written to, or accepted, are known; the rest wait
// in Requests. Accepting is kept in inbox.json, and Undo takes it back.
func TestRequests(t *testing.T) {
	ctx := context.Background()
	me, friend, stranger := newKey(), newKey(), newKey()
	here := startOna(t, 0, me.pk)
	dir := t.TempDir()
	open := func() *Inbox {
		in, err := NewInbox(dir, mapLookup(nil, func(a *TXTAnswer) {}), here.home(), here.url)
		if err != nil {
			t.Fatal(err)
		}
		in.UseSigner(signerFor(t, me))
		return in
	}
	in := open()
	post := func(from key, to string, text string) {
		rumor := NewRumor(from.pk, []Recipient{{PubKey: to}}, text, "hi", "")
		wrap, err := SealAndWrap(ctx, signerFor(t, from), rumor, me.pk, 0) // to me: mail, or my own copy
		if err != nil {
			t.Fatal(err)
		}
		if err := connect(t, here.url, nil).publish(wrap); err != nil {
			t.Fatal(err)
		}
	}
	post(me, friend.pk, "hola")      // I wrote to friend
	post(friend, me.pk, "hola back") // so friend is known
	post(stranger, me.pk, "buy my prints")
	s := waitRefresh(t, in, false)
	if len(s.Messages) != 3 || !s.Known[friend.pk] || s.Known[stranger.pk] || s.Known[me.pk] {
		t.Fatalf("%d messages, known %v", len(s.Messages), s.Known)
	}

	if err := in.Accept(nil, true); err == nil {
		t.Error("accepted nobody")
	}
	if err := in.Accept([]string{"npub1abc"}, true); err == nil {
		t.Error("accepted something that isn't a key")
	}
	if err := in.Accept([]string{stranger.pk}, true); err != nil {
		t.Fatal(err)
	}
	if !in.Status().Known[stranger.pk] {
		t.Fatal("accepted, but not known")
	}
	in = open() // kept across restarts
	waitRefresh(t, in, false)
	if !in.Status().Known[stranger.pk] {
		t.Fatal("the acceptance was lost on restart")
	}
	if err := in.Accept([]string{stranger.pk}, false); err != nil {
		t.Fatal(err)
	}
	if s := in.Status(); s.Known[stranger.pk] || !s.Known[friend.pk] {
		t.Fatalf("after Undo: known %v", s.Known)
	}
}

// Attachments: a file is encrypted, kept and served by the sender's relay,
// sent as a kind 15 message answering the text, and opened by the reader
// (downloaded, checked and decrypted). Files on private addresses wait
// until the sender is known; drafts keep their files across a restart.
func TestFiles(t *testing.T) {
	ctx := context.Background()
	me, friend := newKey(), newKey()
	here, there := startOna(t, 0, me.pk), startOna(t, 0, friend.pk)
	lookup := mapLookup(map[string][]string{
		"friend._nostr.test": {"v=nostr1;pk=" + friend.pk + ";inbox=" + there.url},
		"me._nostr.test":     {"v=nostr1;pk=" + me.pk + ";inbox=" + here.url},
	}, func(a *TXTAnswer) {})
	open := func(o ona, k key) *Inbox {
		in, err := NewInbox(o.dir, lookup, o.home(), o.url)
		if err != nil {
			t.Fatal(err)
		}
		in.UseSigner(signerFor(t, k))
		if _, err := in.SetAddress(context.Background(), map[string]string{me.pk: "me@test", friend.pk: "friend@test"}[k.pk]); err != nil {
			t.Fatal(err)
		}
		return in
	}

	// The encryption itself
	blob, key, nonce, err := encryptFile([]byte("hola"))
	if err != nil {
		t.Fatal(err)
	}
	if plain, err := decryptFile(blob, hex.EncodeToString(key), hex.EncodeToString(nonce)); err != nil || string(plain) != "hola" {
		t.Fatalf("decrypted %q, %v", plain, err)
	}
	blob[0] ^= 1
	if _, err := decryptFile(blob, hex.EncodeToString(key), hex.EncodeToString(nonce)); err == nil {
		t.Fatal("a changed file opened")
	}

	// Without a public address there's nowhere to serve files from
	noURL, err := NewInbox(t.TempDir(), lookup, here.home(), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := noURL.Upload("x.txt", "text/plain", []byte("x")); err == nil || !strings.Contains(err.Error(), "connect Clau") {
		t.Fatalf("upload with no signer: %v", err)
	}
	noURL.UseSigner(signerFor(t, me))
	if _, err := noURL.Upload("x.txt", "text/plain", []byte("x")); err == nil || !strings.Contains(err.Error(), "public address") {
		t.Fatalf("upload with no address: %v", err)
	}

	mine := open(here, me)
	picture := bytes.Repeat([]byte("a picture "), 5000)
	att, err := mine.Upload("boat/../trip.png", "image/png; charset=x", picture)
	if err != nil {
		t.Fatal(err)
	}
	if att.Name != "boat..trip.png" || att.Type != "image/png" || att.Size != int64(len(picture)) || !sha256RE.MatchString(att.ID) {
		t.Fatalf("attachment: %+v", att)
	}
	if _, err := mine.Upload("big", "", make([]byte, maxFileSize+1)); err == nil {
		t.Fatal("took a file over the limit")
	}
	// The relay serves it, encrypted, at /<sha256>
	res, err := http.Get(strings.Replace(here.url, "ws", "http", 1) + "/" + att.ID)
	if err != nil {
		t.Fatal(err)
	}
	served, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || sha256Hex(served) != att.ID || bytes.Contains(served, []byte("a picture")) {
		t.Fatalf("served %d, %d bytes", res.StatusCode, len(served))
	}
	if res, _ := http.Get(strings.Replace(here.url, "ws", "http", 1) + "/" + strings.Repeat("0", 64)); res.StatusCode != http.StatusNotFound {
		t.Fatalf("a file that isn't here: %d", res.StatusCode)
	}

	if _, err := mine.Send(ctx, SendRequest{To: "friend@test", Files: []string{strings.Repeat("0", 64)}}); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("sent a file that wasn't uploaded: %v", err)
	}
	sent, err := mine.Send(ctx, SendRequest{To: "friend@test", Subject: "Trip", Text: "the photos", Files: []string{att.ID}})
	if err != nil || !sent.Delivered {
		t.Fatalf("send: %+v, %v", sent, err)
	}

	// My copy opens from here
	var myFile Message
	for _, m := range mine.Status().Messages {
		if m.File != nil {
			myFile = m
		}
	}
	if myFile.ReplyTo != sent.ID || myFile.Subject != "Trip" || myFile.Content != "" {
		t.Fatalf("my file message: %+v", myFile)
	}
	if a, data, err := mine.OpenFile(ctx, myFile.ID); err != nil || !bytes.Equal(data, picture) || a.Name != "boat..trip.png" {
		t.Fatalf("opening my file: %v", err)
	}

	// The friend gets the text and the file, answering it
	theirs := open(there, friend)
	s := waitRefresh(t, theirs, false)
	var text, file Message
	for _, m := range s.Messages {
		if m.File != nil {
			file = m
		} else {
			text = m
		}
	}
	if text.Content != "the photos" || file.ReplyTo != text.ID || file.File.Type != "image/png" || file.File.Name != "boat..trip.png" {
		t.Fatalf("received: %+v / %+v", text, file)
	}
	// I'm a stranger to them, and my relay is on a private address (127.0.0.1)
	if _, _, err := theirs.OpenFile(ctx, file.ID); !errors.Is(err, errPrivateAddress) {
		t.Fatalf("a stranger's file on a private address: %v", err)
	}
	if err := theirs.Accept([]string{me.pk}, true); err != nil {
		t.Fatal(err)
	}
	if _, data, err := theirs.OpenFile(ctx, file.ID); err != nil || !bytes.Equal(data, picture) {
		t.Fatalf("opening the file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(there.dir, "files", "cache", att.ID)); err != nil {
		t.Fatalf("not kept: %v", err)
	}
	// The friend forwards it: encrypted again, with a new key, on their relay
	fwd, err := theirs.ForwardFile(ctx, file.ID)
	if err != nil || fwd.ID == att.ID || fwd.Name != "boat..trip.png" || fwd.Type != "image/png" || fwd.Size != int64(len(picture)) {
		t.Fatalf("forward: %+v, %v", fwd, err)
	}
	if _, err := os.Stat(filepath.Join(there.dir, "files", "sent", fwd.ID)); err != nil {
		t.Fatalf("the forwarded file isn't on the friend's relay: %v", err)
	}
	if _, err := theirs.ForwardFile(ctx, text.ID); err == nil {
		t.Fatal("forwarded a file from a message without one")
	}

	// Only files, no text
	att2, _ := mine.Upload("notes.txt", "text/plain", []byte("notes"))
	if r, err := mine.Send(ctx, SendRequest{To: "friend@test", Files: []string{att2.ID}}); err != nil || !r.Delivered {
		t.Fatalf("files only: %v", err)
	}
	if _, err := mine.Send(ctx, SendRequest{To: "friend@test"}); err == nil {
		t.Fatal("sent nothing")
	}

	// A draft keeps its files, keys included, across a restart
	att3, _ := mine.Upload("later.pdf", "application/pdf", []byte("%PDF"))
	d, err := mine.SaveDraft(ctx, Draft{To: "friend@test", Text: "soon", Files: []Attachment{{ID: att3.ID}, {ID: strings.Repeat("1", 64)}}})
	if err != nil || len(d.Files) != 1 || d.Files[0].Name != "later.pdf" {
		t.Fatalf("draft: %+v, %v", d, err)
	}
	again := open(here, me)
	s = waitRefresh(t, again, false)
	if len(s.Drafts) != 1 || len(s.Drafts[0].Files) != 1 || s.Drafts[0].Files[0].ID != att3.ID {
		t.Fatalf("drafts after a restart: %+v", s.Drafts)
	}
	if r, err := again.Send(ctx, SendRequest{To: "friend@test", Text: "now", Files: []string{att3.ID}, Draft: d.ID}); err != nil || !r.Delivered {
		t.Fatalf("sending the draft's file after a restart: %v", err)
	}

	// Through the page's API: upload, then read a message's file
	f := apiOf{mine}
	if code, out := f.do("POST", "/api/inbox/files", "bytes", map[string]string{"X-Ona": "1", "Content-Type": "text/plain", "X-File-Name": "hola%20m%C3%B3n.txt"}); code != http.StatusOK || out["name"] != "hola món.txt" || out["size"] != 5.0 {
		t.Fatalf("upload: %d %v", code, out)
	}
	if code, out := f.do("POST", "/api/inbox/files/forward", `{"ids": ["`+myFile.ID+`"]}`, map[string]string{"X-Ona": "1"}); code != http.StatusOK || out["name"] != "boat..trip.png" {
		t.Fatalf("forward: %d %v", code, out)
	}
	if code, _ := f.do("POST", "/api/inbox/files", "bytes", nil); code != http.StatusForbidden {
		t.Fatalf("upload without X-Ona: %d", code)
	}
	req := httptest.NewRequest("GET", "/api/inbox/files/"+myFile.ID, nil)
	req.Header.Set("X-Ona", "1")
	rec := httptest.NewRecorder()
	mine.ServeAPI(rec, req)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), picture) || rec.Header().Get("X-File-Type") != "image/png" ||
		rec.Header().Get("Content-Type") != "application/octet-stream" || !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("file: %d %v", rec.Code, rec.Header())
	}
}

// Blocking: a sender's mail goes to Trash, what's here and what comes later;
// mail from before the block that you take out of Trash stays out. They're
// not known any more, and accepting or unblocking undoes it.
func TestBlock(t *testing.T) {
	ctx := context.Background()
	me, pest, friend := newKey(), newKey(), newKey()
	here := startOna(t, 0, me.pk)
	in, err := NewInbox(t.TempDir(), mapLookup(nil), here.home(), here.url)
	if err != nil {
		t.Fatal(err)
	}
	in.UseSigner(signerFor(t, me))
	post := func(from key, text string, at nostr.Timestamp) nostr.Event {
		rumor := NewRumor(from.pk, []Recipient{{PubKey: me.pk}}, text, "hi", "")
		rumor.CreatedAt = at
		rumor.ID = rumor.GetID()
		wrap, err := SealAndWrap(ctx, signerFor(t, from), rumor, me.pk, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := connect(t, here.url, nil).publish(wrap); err != nil {
			t.Fatal(err)
		}
		return rumor
	}
	old := nostr.Now() - 100
	a, b := post(pest, "buy", old), post(pest, "buy now", old)
	c := post(friend, "hola", old)
	waitRefresh(t, in, false)
	str := func(s string) *string { return &s }
	if err := in.Mark(MarkRequest{IDs: []string{b.ID}, Folder: str("archive")}); err != nil {
		t.Fatal(err)
	}
	if err := in.Accept([]string{pest.pk}, true); err != nil {
		t.Fatal(err)
	}

	if err := in.Block([]string{"nope"}, true); err == nil {
		t.Error("blocked something that isn't a key")
	}
	if err := in.Block([]string{pest.pk}, true); err != nil {
		t.Fatal(err)
	}
	s := in.Status()
	if s.Marks[a.ID].Folder != "trash" || s.Marks[b.ID].Folder != "trash" || s.Marks[c.ID].Folder != "" || !s.Blocked[pest.pk] || s.Known[pest.pk] {
		t.Fatalf("after blocking: marks %v, blocked %v, known %v", s.Marks, s.Blocked, s.Known)
	}
	// Taken out of Trash by hand, mail from before the block stays out
	if err := in.Mark(MarkRequest{IDs: []string{a.ID}, Folder: str("inbox")}); err != nil {
		t.Fatal(err)
	}
	d := post(pest, "buy again", nostr.Now()+1)
	s = waitRefresh(t, in, false)
	if s.Marks[d.ID].Folder != "trash" || s.Marks[a.ID].Folder != "" {
		t.Fatalf("new mail from a blocked sender: %v", s.Marks)
	}
	// Kept across a restart
	again, err := NewInbox(in.dataDir, mapLookup(nil), here.home(), here.url)
	if err != nil {
		t.Fatal(err)
	}
	again.UseSigner(signerFor(t, me))
	if s := waitRefresh(t, again, false); !s.Blocked[pest.pk] || s.Marks[d.ID].Folder != "trash" {
		t.Fatalf("after a restart: %v %v", s.Blocked, s.Marks)
	}
	if err := again.Block([]string{pest.pk}, false); err != nil || again.Status().Blocked[pest.pk] {
		t.Fatalf("unblock: %v", err)
	}
	again.Block([]string{pest.pk}, true)
	if err := again.Accept([]string{pest.pk}, true); err != nil || again.Status().Blocked[pest.pk] || !again.Status().Known[pest.pk] {
		t.Fatalf("accepting a blocked sender: %v", err)
	}

	// Through the API
	f := apiOf{again}
	xona := map[string]string{"X-Ona": "1"}
	if code, out := f.do("POST", "/api/inbox/block", `{"keys": ["`+pest.pk+`"], "block": true}`, xona); code != http.StatusOK || out["blocked"].(map[string]any)[pest.pk] != true {
		t.Fatalf("block: %d %v", code, out)
	}
	if code, _ := f.do("POST", "/api/inbox/block", `{"keys": ["`+pest.pk+`"]}`, xona); code != http.StatusBadRequest {
		t.Fatalf("block without saying true or false: %d", code)
	}
}

// The address check, step by step, against relays in this test.
func TestCheck(t *testing.T) {
	ctx := context.Background()
	me, other := newKey(), newKey()
	here, public := startOna(t, 0, me.pk), startOna(t, 0, me.pk) // public: like nos.lol
	lookup := mapLookup(map[string][]string{
		"_nostr.mine":      {"v=nostr1;pk=" + me.pk + ";inbox=" + here.url + "," + public.url},
		"_nostr.noinbox":   {"v=nostr1;pk=" + me.pk},
		"_nostr.elsewhere": {"v=nostr1;pk=" + me.pk + ";inbox=" + public.url},
		"_nostr.theirs":    {"v=nostr1;pk=" + other.pk + ";inbox=" + public.url},
	}, func(a *TXTAnswer) {})
	open := func(ownURL string) *Inbox {
		in, err := NewInbox(t.TempDir(), lookup, here.home(), ownURL)
		if err != nil {
			t.Fatal(err)
		}
		return in
	}
	steps := func(r CheckReport) map[string]CheckStep {
		out := map[string]CheckStep{}
		for _, s := range r.Steps {
			out[s.Title] = s
		}
		return out
	}

	in := open(here.url)
	if r := in.Check(ctx); r.OK || len(r.Steps) != 1 || r.Steps[0].Status != "fail" {
		t.Fatalf("without Clau: %+v", r)
	}
	in.UseSigner(signerFor(t, me))
	if r := in.Check(ctx); r.OK || steps(r)["Your address"].Status != "fail" {
		t.Fatalf("without an address: %+v", r)
	}
	if _, err := in.SetAddress(ctx, "mine"); err != nil {
		t.Fatal(err)
	}
	r := in.Check(ctx)
	got := steps(r)
	// A key signed with here, as the Umbrel does with your secret key
	if s := got["Signing"]; s.Status != "ok" || !strings.Contains(s.Detail, "your secret key, kept on this Umbrel") {
		t.Fatalf("signing: %+v", s)
	}
	if !r.OK || got["Owner key"].Status != "ok" || got["Your address"].Status != "ok" || got["Inbox relays"].Status != "ok" || got[public.url].Status != "ok" {
		t.Fatalf("all set: %+v", r)
	}
	// Reached, but on 127.0.0.1: only this network can deliver
	if s := got["This relay from outside"]; s.Status != "warn" || !strings.Contains(s.Detail, "Reached this relay") || !strings.Contains(s.Detail, "private") {
		t.Fatalf("own relay: %+v", s)
	}

	// On a phone: the key, the address and every inbox relay, this one
	// included, and none of the Umbrel's own steps
	r = in.CheckPhone(ctx, "Amber")
	got = steps(r)
	if !r.OK || !strings.Contains(got["Signing"].Detail, "with Amber") || got["Your address"].Status != "ok" || got[here.url].Status != "ok" || got[public.url].Status != "ok" {
		t.Fatalf("on a phone: %+v", r)
	}
	for _, umbrel := range []string{"Clau", "Owner key", "This relay from outside"} {
		if _, ok := got[umbrel]; ok {
			t.Fatalf("on a phone, %q: %+v", umbrel, r)
		}
	}
	// No mail there yet proves nothing about mail from others
	if !strings.Contains(got[here.url].Detail, "no mail for you yet") {
		t.Fatalf("an empty relay: %+v", got[here.url])
	}

	in.state.Address = "noinbox"
	if s := steps(in.Check(ctx))["Inbox relays"]; s.Status != "fail" {
		t.Fatalf("no inbox list: %+v", s)
	}
	in.state.Address = "elsewhere"
	if s := steps(in.Check(ctx))["Inbox relays"]; s.Status != "warn" || !strings.Contains(s.Detail, "not to this relay") {
		t.Fatalf("own relay not listed: %+v", s)
	}
	in.state.Address = "theirs"
	if r := in.Check(ctx); r.OK || !strings.Contains(steps(r)["Your address"].Detail, "another key") {
		t.Fatalf("someone else's record: %+v", r)
	}

	// An address where nothing answers
	dead := open("ws://127.0.0.1:1")
	dead.UseSigner(signerFor(t, me))
	dead.state.Address = "mine"
	if s := steps(dead.Check(ctx))["This relay from outside"]; s.Status != "fail" {
		t.Fatalf("unreachable relay: %+v", s)
	}
	none := open("")
	none.UseSigner(signerFor(t, me))
	none.state.Address = "mine"
	if s := steps(none.Check(ctx))["This relay from outside"]; s.Status != "warn" || !strings.Contains(s.Detail, "isn't set") {
		t.Fatalf("no relay address: %+v", s)
	}
	// Public relays instead (Settings, Relay): this relay isn't needed from outside
	none.UploadTo("https://files.example")
	if s := steps(none.Check(ctx))["This relay from outside"]; s.Status != "ok" || !strings.Contains(s.Detail, "Not needed") {
		t.Fatalf("public relays: %+v", s)
	}
	// A key that isn't an owner
	stranger := open(here.url)
	stranger.UseSigner(signerFor(t, other))
	if r := stranger.Check(ctx); r.OK || steps(r)["Owner key"].Status != "fail" {
		t.Fatalf("not an owner: %+v", r)
	}
	// A phone that can't sign yet
	if r := open("").CheckPhone(ctx, ""); r.OK || len(r.Steps) != 1 || r.Steps[0].Title != "Signing" {
		t.Fatalf("a phone without a key: %+v", r)
	}

	// The relay answers only tokens a check is waiting for
	res, err := http.Get(strings.Replace(here.url, "ws", "http", 1) + probePath + "00112233445566778899aabbccddeeff")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("an unknown token: %d", res.StatusCode)
	}

	// Through the API
	f := apiOf{in}
	if code, out := f.do("POST", "/api/inbox/check", "", map[string]string{"X-Ona": "1"}); code != http.StatusOK || out["steps"] == nil {
		t.Fatalf("check: %d %v", code, out)
	}
}

// People: the status lists who you accepted, and a name can be forgotten.
func TestPeople(t *testing.T) {
	ctx := context.Background()
	me, friend := newKey(), newKey()
	here := startOna(t, 0, me.pk)
	in, err := NewInbox(t.TempDir(), mapLookup(map[string][]string{"_nostr.friend": {"v=nostr1;pk=" + friend.pk}}), here.home(), here.url)
	if err != nil {
		t.Fatal(err)
	}
	in.UseSigner(signerFor(t, me))
	if err := in.Accept([]string{friend.pk}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := in.NameContact(ctx, friend.pk, "friend"); err != nil {
		t.Fatal(err)
	}
	if s := in.Status(); s.Accepted[friend.pk] == 0 || s.Contacts[friend.pk] != "friend" {
		t.Fatalf("status: accepted %v, contacts %v", s.Accepted, s.Contacts)
	}
	if _, err := in.NameContact(ctx, "nope", ""); err == nil {
		t.Error("forgot a name for something that isn't a key")
	}
	if _, err := in.NameContact(ctx, friend.pk, " "); err != nil || in.Status().Contacts[friend.pk] != "" {
		t.Fatalf("forgetting the name: %v", err)
	}
}

// apiOf calls an inbox's API as the page does
type apiOf struct{ in *Inbox }

func (f apiOf) do(method, path, body string, headers map[string]string) (int, map[string]any) {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	f.in.ServeAPI(rec, req)
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}
