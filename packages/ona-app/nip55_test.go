package onaapp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"

	"github.com/galetaire/ona/packages/ona-relay/ona"
)

// fakeSignerApp plays the Ona app with Amber behind it: it answers the
// engine's NIP-55 requests with a key of its own.
type fakeSignerApp struct {
	refuse   atomic.Bool
	requests atomic.Int32
	perms    atomic.Value // the permissions asked for when connecting
}

func startFakeSignerApp(t *testing.T, sk string) (*AppBridge, *fakeSignerApp) {
	t.Helper()
	signer, err := ona.TestKeySigner(sk)
	if err != nil {
		t.Fatal(err)
	}
	app := &fakeSignerApp{}
	toApp, fromEngine := io.Pipe()
	toEngine, fromApp := io.Pipe()
	bridge := NewAppBridge(fromEngine)
	go bridge.Serve(bufio.NewReader(toEngine))
	t.Cleanup(func() { fromEngine.Close(); fromApp.Close() })
	go func() {
		lines := bufio.NewScanner(toApp)
		lines.Buffer(make([]byte, 1<<20), 1<<20)
		for lines.Scan() {
			line, ok := strings.CutPrefix(lines.Text(), nip55Prefix)
			if !ok {
				continue
			}
			var req nip55Request
			json.Unmarshal([]byte(line), &req)
			app.requests.Add(1)
			go func() {
				ctx := context.Background()
				r := nip55Reply{ID: req.ID}
				switch {
				case app.refuse.Load():
					r.Rejected = true
				case req.Type == "get_public_key":
					app.perms.Store(req.Permissions)
					// As older versions of Amber do: an npub
					r.Result, _ = nip19.EncodePublicKey(signer.PublicKey())
					r.Package = "com.greenart7c3.nostrsigner"
				case req.Package != "com.greenart7c3.nostrsigner" || req.CurrentUser != signer.PublicKey():
					r.Error = "asked the wrong app or for the wrong user"
				case req.Type == "sign_event":
					var ev nostr.Event
					json.Unmarshal([]byte(req.Payload), &ev)
					if err := signer.Sign(ctx, &ev); err != nil {
						r.Error = err.Error()
					}
					data, _ := json.Marshal(ev)
					r.Result, r.Event = ev.Sig, string(data)
				case req.Type == "nip44_encrypt":
					r.Result, _ = signer.Encrypt(ctx, req.PubKey, req.Payload)
				case req.Type == "nip44_decrypt":
					r.Result, _ = signer.Decrypt(ctx, req.PubKey, req.Payload)
				default:
					r.Error = "unknown request " + req.Type
				}
				data, _ := json.Marshal(r)
				fromApp.Write(append(data, '\n'))
			}()
		}
	}()
	return bridge, app
}

// Amber instead of Clau: connecting, opening and sending mail through it,
// keeping the choice, a refusal, and disconnecting.
func TestAmber(t *testing.T) {
	ctx := context.Background()
	sk, friendSK := nostr.GeneratePrivateKey(), nostr.GeneratePrivateKey()
	me, _ := nostr.GetPublicKey(sk)
	friend, _ := nostr.GetPublicKey(friendSK)
	mine, home := startRelay(t, me)
	theirs, friendHome := startRelay(t, friend)
	useDefaults(t, []string{"ws://127.0.0.1:1"}, nil)
	records := map[string][]string{
		"_nostr.friend": {"v=nostr1;pk=" + friend + ";inbox=" + theirs},
		"_nostr.mine":   {"v=nostr1;pk=" + me + ";inbox=" + mine},
	}
	lookup := func(_ context.Context, owner string) (ona.TXTAnswer, error) {
		return ona.TXTAnswer{Values: records[owner], Authenticated: true, RCode: "NOERROR"}, nil
	}
	bridge, app := startFakeSignerApp(t, sk)
	dir := t.TempDir()
	e, err := newEngine(dir, lookup, make([]byte, 32), token, bridge)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(e)
	t.Cleanup(server.Close)
	call := func(method, path, body string) (int, string) {
		req, _ := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		req.Header.Set("X-Ona-Token", token)
		req.Header.Set("X-Ona", "1")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	status := func() phoneStatus {
		_, body := call("GET", "/api/phone", "")
		var s phoneStatus
		json.Unmarshal([]byte(body), &s)
		return s
	}
	refresh := func(e *Engine) {
		t.Helper()
		for range 2 {
			select {
			case <-e.current().StartRefresh(true):
			case <-time.After(30 * time.Second):
				t.Fatal("the refresh didn't finish")
			}
		}
	}
	if code, body := call("PUT", "/api/phone/relay", `{"relay":"`+mine+`"}`); code != 200 {
		t.Fatalf("relay: %d %s", code, body)
	}
	// The page offers a signer app on the phone only
	if _, body := call("GET", "/", ""); !strings.Contains(body, `data-app="android"`) {
		t.Error("the inbox page isn't marked as the phone's")
	}

	if code, body := call("POST", "/api/phone/amber", ""); code != 200 {
		t.Fatalf("connecting Amber: %d %s", code, body)
	}
	if s := status(); !s.Connected || s.Signer != "amber" || s.PubKey != me {
		t.Fatalf("after connecting Amber: %+v", s)
	}
	for _, want := range []string{`"kind":13`, `"kind":22242`, `"kind":31234`, `"kind":30078`, `"kind":24242`, "nip44_decrypt", "nip44_encrypt"} {
		if perms, _ := app.perms.Load().(string); !strings.Contains(perms, want) {
			t.Errorf("connecting didn't ask for %s: %s", want, perms)
		}
	}

	// Mail opens through it
	fs, _ := ona.TestKeySigner(friendSK)
	rumor := ona.NewRumor(friend, []ona.Recipient{{PubKey: me}}, "opened by Amber", "Hi", "")
	wrap, err := ona.SealAndWrap(ctx, fs, rumor, me, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := home.Deliver(ctx, &wrap); err != nil {
		t.Fatal(err)
	}
	refresh(e)
	var opened bool
	for _, m := range e.current().Status().Messages {
		opened = opened || m.Content == "opened by Amber"
	}
	if !opened {
		t.Fatal("the message didn't open through Amber")
	}

	// And it's sent through it: the friend gets a seal signed by your key
	if _, err := e.current().SetAddress(ctx, "mine"); err != nil {
		t.Fatal(err)
	}
	res, err := e.current().Send(ctx, ona.SendRequest{To: "friend", Subject: "Signed by Amber", Text: "hola"})
	if err != nil || !res.Delivered {
		t.Fatalf("send: %+v %v", res, err)
	}
	ch, _ := friendHome.Store.QueryEvents(ctx, nostr.Filter{Kinds: []int{1059}})
	var got int
	for w := range ch {
		if r, err := ona.Unwrap(ctx, fs, *w); err == nil && r.PubKey == me && strings.Contains(r.Content, "hola") {
			got++
		}
	}
	if got != 1 {
		t.Errorf("the friend could open %d messages from you, not 1", got)
	}

	// Ona starts with Amber again
	e.close()
	e2, err := newEngine(dir, lookup, make([]byte, 32), token, bridge)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e2.close)
	if _, ok := e2.current().Signer().(*amberSigner); !ok {
		t.Fatalf("after a restart the signer is %T", e2.current().Signer())
	}

	// A refusal is an error, not a signature
	app.refuse.Store(true)
	ev := nostr.Event{Kind: 30078, CreatedAt: nostr.Now(), Tags: nostr.Tags{{"d", "ona/test"}}}
	if err := e2.current().Signer().Sign(ctx, &ev); err == nil || ev.Sig != "" {
		t.Errorf("a refused signature: %v %q", err, ev.Sig)
	}
	app.refuse.Store(false)

	// Clau chosen later wins over Amber chosen before
	os.WriteFile(filepath.Join(dir, "signer.json"), []byte("{}"), 0o600)
	old := time.Now().Add(-time.Hour)
	os.Chtimes(amberPath(dir), old, old)
	if savedAmber(bridge, dir) != nil {
		t.Error("Amber was kept over a newer Clau session")
	}
	os.Remove(filepath.Join(dir, "signer.json"))

	// Disconnecting forgets it
	e = e2
	server.Config.Handler = e2
	if code, body := call("POST", "/api/inbox/disconnect", ""); code != 200 {
		t.Fatalf("disconnect: %d %s", code, body)
	}
	if _, err := os.Stat(amberPath(dir)); !os.IsNotExist(err) {
		t.Errorf("amber.json is still there: %v", err)
	}
	if s := status(); s.Connected || s.Signer != "" {
		t.Errorf("after disconnecting: %+v", s)
	}

	// Without the app (bridge), there's no signer app to use
	e3, _ := newEngine(t.TempDir(), lookup, make([]byte, 32), token, nil)
	t.Cleanup(e3.close)
	if err := e3.useAmber(ctx); err == nil {
		t.Error("used a signer app without the app")
	}
}
