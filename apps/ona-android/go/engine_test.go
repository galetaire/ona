package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nbd-wtf/go-nostr"

	"github.com/galetaire/ones/packages/ona-relay/ona"
	"github.com/galetaire/ones/packages/ona-relay/relay"
)

const token = "0123456789abcdef0123456789abcdef"

func startRelay(t *testing.T, owner string) (string, relay.Home) {
	t.Helper()
	db := relay.NewMemoryStore()
	rules := relay.NewRules([]string{owner}, 0)
	r := relay.Build("", rules, func(http.ResponseWriter, *http.Request) bool { return false })
	relay.AttachStore(r, db)
	server := httptest.NewServer(r)
	t.Cleanup(server.Close)
	return "ws" + strings.TrimPrefix(server.URL, "http"), relay.Home{Store: db, Relay: r, Rules: rules}
}

func TestEngine(t *testing.T) {
	ctx := context.Background()
	sk, friendSK := nostr.GeneratePrivateKey(), nostr.GeneratePrivateKey()
	me, _ := nostr.GetPublicKey(sk)
	friend, _ := nostr.GetPublicKey(friendSK)
	mine, home := startRelay(t, me)
	// A relay that isn't Ona's, listed first
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/nostr+json")
		w.Write([]byte(`{"name":"some relay","software":"elsewhere"}`))
	}))
	t.Cleanup(other.Close)
	records := map[string][]string{"_nostr.mine": {"v=nostr1;pk=" + me + ";inbox=ws" + strings.TrimPrefix(other.URL, "http") + "," + mine}}
	lookup := func(_ context.Context, owner string) (ona.TXTAnswer, error) {
		return ona.TXTAnswer{Values: records[owner], Authenticated: true, RCode: "NOERROR"}, nil
	}

	dir := t.TempDir()
	e, err := newEngine(dir, lookup, make([]byte, 32), token)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.useTestKey(sk); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(e)
	t.Cleanup(server.Close)
	call := func(method, path, body string, headers ...string) (int, string, http.Header) {
		req, _ := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var b strings.Builder
		buf := make([]byte, 4096)
		for {
			n, err := res.Body.Read(buf)
			b.Write(buf[:n])
			if err != nil {
				break
			}
		}
		return res.StatusCode, b.String(), res.Header
	}
	auth := []string{"X-Ona-Token", token, "X-Ona", "1", "Content-Type", "application/json"}

	// Only the app gets in
	if code, _, _ := call("GET", "/", ""); code != http.StatusForbidden {
		t.Errorf("no token: %d", code)
	}
	if code, _, _ := call("GET", "/?t=wrong", ""); code != http.StatusForbidden {
		t.Errorf("a wrong token: %d", code)
	}
	code, _, h := call("GET", "/?t="+token, "")
	cookie := h.Get("Set-Cookie")
	if code != http.StatusSeeOther || !strings.Contains(cookie, "HttpOnly") || !strings.Contains(cookie, "SameSite=Strict") {
		t.Fatalf("the token: %d %q", code, cookie)
	}
	if code, body, _ := call("GET", "/", "", "Cookie", strings.Split(cookie, ";")[0]); code != 200 || !strings.Contains(body, "<title>Ona</title>") {
		t.Errorf("the page with the cookie: %d", code)
	}
	if code, body, _ := call("GET", "/setup", "", auth...); code != 200 || !strings.Contains(body, "Your relay") {
		t.Errorf("settings: %d", code)
	}
	if code, _, _ := call("GET", "/api/phone", "", "X-Ona-Token", token); code != http.StatusForbidden {
		t.Errorf("the phone API without X-Ona: %d", code)
	}

	// Setting your address finds your relay: the Ona one, not the first
	if code, body, _ := call("PUT", "/api/inbox/address", `{"address":"mine"}`, auth...); code != 200 {
		t.Fatalf("address: %d %s", code, body)
	}
	_, body, _ := call("GET", "/api/phone", "", auth...)
	var s phoneStatus
	json.Unmarshal([]byte(body), &s)
	if s.Relay != mine || !s.Connected || s.Address != "mine" {
		t.Fatalf("after the address: %+v", s)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "phone.json")); !strings.Contains(string(data), mine) {
		t.Errorf("phone.json: %s", data)
	}

	// Mail on your relay shows in the inbox
	rumor := ona.NewRumor(friend, []ona.Recipient{{PubKey: me}}, "hola, phone", "", "")
	fs, _ := ona.TestKeySigner(friendSK)
	wrap, err := ona.SealAndWrap(ctx, fs, rumor, me, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := home.Deliver(ctx, &wrap); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		select {
		case <-e.current().StartRefresh(false):
		case <-time.After(20 * time.Second):
			t.Fatal("the refresh didn't finish")
		}
		_, body, _ = call("GET", "/api/inbox", "", auth...)
		if strings.Contains(body, "hola, phone") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the message didn't arrive: %.300s", body)
		}
	}

	// A relay that isn't a websocket address is refused; one given is kept
	if code, _, _ := call("PUT", "/api/phone/relay", `{"relay":"https://ona.example"}`, auth...); code != http.StatusBadRequest {
		t.Errorf("an https relay: %d", code)
	}
	e2, err := newEngine(dir, lookup, make([]byte, 32), token)
	if err != nil || e2.settings.Relay != mine {
		t.Errorf("reopened: %+v %v", e2.settings, err)
	}
}
