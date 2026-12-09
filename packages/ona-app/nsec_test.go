package onaapp

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"

	"github.com/galetaire/ona/packages/ona-relay/ona"
)

func TestParseSecretKey(t *testing.T) {
	sk := nostr.GeneratePrivateKey()
	pk, _ := nostr.GetPublicKey(sk)
	nsec, _ := nip19.EncodePrivateKey(sk)
	npub, _ := nip19.EncodePublicKey(pk)
	for _, in := range []string{nsec, "  " + nsec + "\n", sk, strings.ToUpper(sk)} {
		if got, err := parseSecretKey(in); err != nil || got != sk {
			t.Errorf("a good key read as %q, %v", got, err)
		}
	}
	// A wrong last character (never the one already there) breaks the checksum
	wrong := "x"
	if strings.HasSuffix(nsec, wrong) {
		wrong = "q"
	}
	for _, in := range []string{"", npub, "ncryptsec1qqqq", nsec[:len(nsec)-1] + wrong, sk[:60], "zz" + sk[2:]} {
		_, err := parseSecretKey(in)
		if err == nil {
			t.Errorf("%.12q… was taken", in)
			continue
		}
		// The errors never repeat what was pasted
		if len(in) > 8 && strings.Contains(err.Error(), strings.TrimSpace(in)[4:12]) {
			t.Errorf("the error repeats the key: %v", err)
		}
	}
}

// Your nsec on the phone: signing with it, keeping it sealed, and the newest
// choice among it, Amber and Clau winning.
func TestSecretKey(t *testing.T) {
	ctx := context.Background()
	sk, friendSK := nostr.GeneratePrivateKey(), nostr.GeneratePrivateKey()
	me, _ := nostr.GetPublicKey(sk)
	friend, _ := nostr.GetPublicKey(friendSK)
	mine, home := startRelay(t, me)
	useDefaults(t, []string{"ws://127.0.0.1:1"}, nil)
	lookup := func(context.Context, string) (ona.TXTAnswer, error) {
		return ona.TXTAnswer{Authenticated: true, RCode: "NXDOMAIN"}, nil
	}
	cacheKey := make([]byte, 32)
	rand.Read(cacheKey)
	bridge, _ := startFakeSignerApp(t, sk)
	dir := t.TempDir()
	e, err := newEngine(dir, lookup, cacheKey, token, bridge)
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
	if code, body := call("PUT", "/api/phone/relay", `{"relay":"`+mine+`"}`); code != 200 {
		t.Fatalf("relay: %d %s", code, body)
	}

	// An npub is refused, and the answer doesn't repeat it
	npub, _ := nip19.EncodePublicKey(me)
	if code, body := call("POST", "/api/phone/key", `{"nsec":"`+npub+`"}`); code != 400 || strings.Contains(body, npub) {
		t.Errorf("an npub: %d %s", code, body)
	}

	nsec, _ := nip19.EncodePrivateKey(sk)
	if code, body := call("POST", "/api/phone/key", `{"nsec":"`+nsec+`"}`); code != 200 || strings.Contains(body, nsec) || strings.Contains(body, sk) {
		t.Fatalf("using the key: %d %s", code, body)
	}
	if s := status(); !s.Connected || s.Signer != "key" || s.PubKey != me {
		t.Fatalf("after using the key: %+v", s)
	}

	// Kept sealed: neither the key nor its hex is in key.bin
	sealed, err := os.ReadFile(keyPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := hex.DecodeString(sk)
	if bytes.Contains(sealed, raw) || bytes.Contains(sealed, []byte(sk)) || bytes.Contains(sealed, []byte(nsec)) {
		t.Fatal("key.bin holds the key in the clear")
	}

	// Mail opens with it
	fs, _ := ona.TestKeySigner(friendSK)
	wrap, err := ona.SealAndWrap(ctx, fs, ona.NewRumor(friend, []ona.Recipient{{PubKey: me}}, "opened with the nsec", "Hi", ""), me, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := home.Deliver(ctx, &wrap); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		select {
		case <-e.current().StartRefresh(true):
		case <-time.After(30 * time.Second):
			t.Fatal("the refresh didn't finish")
		}
	}
	var opened bool
	for _, m := range e.current().Status().Messages {
		opened = opened || m.Content == "opened with the nsec"
	}
	if !opened {
		t.Fatal("the message didn't open with the key")
	}

	// Ona starts with it again; with another app key it can't be opened
	e.close()
	e2, err := newEngine(dir, lookup, cacheKey, token, bridge)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e2.close)
	if s, ok := e2.current().Signer().(*keySigner); !ok || s.PublicKey() != me {
		t.Fatalf("after a restart the signer is %T", e2.current().Signer())
	}
	other := make([]byte, 32)
	other[0] = 1
	if savedKey(dir, other) != nil {
		t.Error("key.bin opened with another app key")
	}
	e = e2
	server.Config.Handler = e2

	// A bad bunker link keeps the key
	if code, _ := call("POST", "/api/inbox/connect", `{"link":"not a link"}`); code == 200 {
		t.Fatal("a bad bunker link was taken")
	}
	if _, err := os.Stat(keyPath(dir)); err != nil {
		t.Errorf("a failed Clau connection forgot the key: %v", err)
	}

	// Amber chosen later forgets the key, and the key chosen after forgets Amber
	if code, body := call("POST", "/api/phone/amber", ""); code != 200 {
		t.Fatalf("Amber: %d %s", code, body)
	}
	if _, err := os.Stat(keyPath(dir)); !os.IsNotExist(err) {
		t.Errorf("key.bin is still there after choosing Amber: %v", err)
	}
	if s := status(); s.Signer != "amber" {
		t.Errorf("after choosing Amber: %+v", s)
	}
	if code, body := call("POST", "/api/phone/key", `{"nsec":"`+nsec+`"}`); code != 200 {
		t.Fatalf("the key again: %d %s", code, body)
	}
	if _, err := os.Stat(amberPath(dir)); !os.IsNotExist(err) {
		t.Errorf("amber.json is still there after choosing the key: %v", err)
	}

	// Forgetting it removes key.bin
	if code, body := call("POST", "/api/phone/disconnect", ""); code != 200 {
		t.Fatalf("forget: %d %s", code, body)
	}
	if _, err := os.Stat(keyPath(dir)); !os.IsNotExist(err) {
		t.Errorf("key.bin is still there: %v", err)
	}
	if s := status(); s.Connected || s.Signer != "" {
		t.Errorf("after forgetting the key: %+v", s)
	}

	// Without the app's key there's nowhere safe to keep it
	e3, _ := newEngine(t.TempDir(), lookup, nil, token, nil)
	t.Cleanup(e3.close)
	if err := e3.useKey(nsec); err == nil {
		t.Error("a key was kept without the app's key")
	}
}

// Keys made for someone without any: shown, kept nowhere until used, and
// shown again from Settings while Ona signs with them.
func TestNewKeys(t *testing.T) {
	useDefaults(t, []string{"ws://127.0.0.1:1"}, nil)
	lookup := func(context.Context, string) (ona.TXTAnswer, error) {
		return ona.TXTAnswer{Authenticated: true, RCode: "NXDOMAIN"}, nil
	}
	cacheKey := make([]byte, 32)
	rand.Read(cacheKey)
	dir := t.TempDir()
	e, err := newEngine(dir, lookup, cacheKey, token, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.close)
	native := []string{"X-Ona-Native", strings.Repeat("ab", 32)}
	e.nativeToken = native[1]
	server := httptest.NewServer(e)
	t.Cleanup(server.Close)
	// headers: extra name, value pairs
	call := func(path, body string, headers ...string) (int, map[string]string) {
		req, _ := http.NewRequest("POST", server.URL+path, strings.NewReader(body))
		req.Header.Set("X-Ona-Token", token)
		req.Header.Set("X-Ona", "1")
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if path != "/api/phone/key" && res.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s may be cached", path)
		}
		var out map[string]string
		json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}

	made := map[string]bool{}
	var nsec, npub string
	for range 20 {
		code, keys := call("/api/phone/key/new", "")
		if code != 200 {
			t.Fatalf("new keys: %d %v", code, keys)
		}
		nsec, npub = keys["nsec"], keys["npub"]
		sk, err := parseSecretKey(nsec)
		if err != nil {
			t.Fatalf("the new nsec doesn't read: %v", err)
		}
		pk, _ := nostr.GetPublicKey(sk)
		if want, _ := nip19.EncodePublicKey(pk); npub != want {
			t.Fatalf("the npub isn't the nsec's: %s, want %s", npub, want)
		}
		if made[sk] {
			t.Fatal("the same key was made twice")
		}
		made[sk] = true
	}
	// Nothing kept, nothing changed
	if _, err := os.Stat(keyPath(dir)); !os.IsNotExist(err) {
		t.Fatalf("making keys kept one: %v", err)
	}
	if e.current().Signer() != nil {
		t.Fatal("making keys signed in")
	}
	if code, _ := call("/api/phone/key/show", "", native...); code == 200 {
		t.Fatal("a key was shown with none kept")
	}

	// Used, they're kept, and Settings can show the secret key again
	if code, out := call("/api/phone/key", `{"nsec":"`+nsec+`"}`); code != 200 {
		t.Fatalf("using the new key: %d %v", code, out)
	}
	if s := e.status(); !s.Connected || s.Signer != "key" {
		t.Fatalf("after using the new key: %+v", s)
	}
	// Only the app's own code, after the phone's unlock, can show it: the
	// page's token isn't enough, nor a wrong or empty native token
	for _, h := range [][]string{nil, {"X-Ona-Native", ""}, {"X-Ona-Native", strings.Repeat("0", 64)}, {"X-Ona-Native", token}} {
		if code, out := call("/api/phone/key/show", "", h...); code != http.StatusForbidden || out["nsec"] != "" || !strings.Contains(out["error"], "screen lock") {
			t.Fatalf("shown without the app's unlock (%v): %d", h, code)
		}
	}
	if code, out := call("/api/phone/key/show", "", native...); code != 200 || out["nsec"] != nsec {
		t.Fatalf("showing the key: %d", code)
	}
	// With no native token at all (an older app), never
	e.nativeToken = ""
	if code, _ := call("/api/phone/key/show", "", "X-Ona-Native", ""); code == 200 {
		t.Fatal("shown with no native token set")
	}
	e.nativeToken = native[1]
	if code, _ := call("/api/phone/disconnect", ""); code != 200 {
		t.Fatal("forgetting the key failed")
	}
	if code, _ := call("/api/phone/key/show", "", native...); code == 200 {
		t.Fatal("a forgotten key was shown")
	}
}
