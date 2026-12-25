package onaapp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"

	"github.com/galetaire/ona/packages/ona-relay/ona"
	"github.com/galetaire/ona/packages/ona-relay/relay"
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

// useDefaults points the public relays and file servers used by default at
// local ones, so tests never reach the real ones.
func useDefaults(t *testing.T, relays, servers []string) {
	oldRelays, oldServers := ona.DefaultPublicRelays, ona.DefaultFileServers
	ona.DefaultPublicRelays, ona.DefaultFileServers = relays, servers
	t.Cleanup(func() { ona.DefaultPublicRelays, ona.DefaultFileServers = oldRelays, oldServers })
}

func TestEngine(t *testing.T) {
	ctx := context.Background()
	sk, friendSK := nostr.GeneratePrivateKey(), nostr.GeneratePrivateKey()
	me, _ := nostr.GetPublicKey(sk)
	friend, _ := nostr.GetPublicKey(friendSK)
	mine, home := startRelay(t, me)
	// Until your relay is found, the inbox lives on public relays
	public, _ := startRelay(t, me)
	useDefaults(t, []string{public}, nil)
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
	e, err := newEngine(dir, lookup, make([]byte, 32), token, nil)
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
	// The shared settings page, marked as the phone's
	if code, body, _ := call("GET", "/setup", "", auth...); code != 200 || !strings.Contains(body, "Your relay") || !strings.Contains(body, "Your name") || !strings.Contains(body, `<html lang="en" data-app="android">`) {
		t.Errorf("settings: %d", code)
	}
	if code, _, _ := call("GET", "/api/phone", "", "X-Ona-Token", token); code != http.StatusForbidden {
		t.Errorf("the phone API without X-Ona: %d", code)
	}

	// Setting your address finds your relay: the Ona one, not the first.
	// Settings sets it as the brief answer, without the mail.
	if _, body, _ := call("GET", "/api/inbox/address", "", auth...); !strings.Contains(body, `"connected":true`) || strings.Contains(body, `"address"`) {
		t.Fatalf("your name before the address: %s", body)
	}
	if code, body, _ := call("PUT", "/api/inbox/address?brief", `{"address":"mine"}`, auth...); code != 200 || !strings.Contains(body, `"address":"mine","addressOk":true`) || strings.Contains(body, `"messages"`) {
		t.Fatalf("address: %d %s", code, body)
	}
	_, body, _ := call("GET", "/api/phone", "", auth...)
	var s phoneStatus
	json.Unmarshal([]byte(body), &s)
	if s.Relay != mine || !s.Connected || s.Address != "mine" {
		t.Fatalf("after the address: %+v", s)
	}
	if want, _ := nip19.EncodePublicKey(me); s.Npub != want || s.PubKey != me {
		t.Errorf("your key in Settings: %q %q", s.Npub, s.PubKey)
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

	// The address check, with a phone's steps: your relay (with the message)
	// and the other inbox relay, which isn't one
	_, body, _ = call("POST", "/api/inbox/check", "", auth...)
	var rep ona.CheckReport
	json.Unmarshal([]byte(body), &rep)
	steps := map[string]ona.CheckStep{}
	for _, st := range rep.Steps {
		steps[st.Title] = st
	}
	otherURL := "ws" + strings.TrimPrefix(other.URL, "http")
	if rep.OK || steps["Your address"].Status != "ok" || steps[mine].Status != "ok" || !strings.Contains(steps[mine].Detail, "read your mail") || steps[otherURL].Status != "fail" {
		t.Errorf("the check: %s", body)
	}
	for _, umbrel := range []string{"Clau", "Owner key", "This relay from outside"} {
		if _, ok := steps[umbrel]; ok {
			t.Errorf("the phone's check has %q: %s", umbrel, body)
		}
	}

	// A relay that isn't a websocket address is refused; one given is kept
	if code, _, _ := call("PUT", "/api/phone/relay", `{"relay":"https://ona.example"}`, auth...); code != http.StatusBadRequest {
		t.Errorf("an https relay: %d", code)
	}
	e2, err := newEngine(dir, lookup, make([]byte, 32), token, nil)
	if err != nil || e2.settings.Relay != mine {
		t.Errorf("reopened: %+v %v", e2.settings, err)
	}
}

// The phone without a relay of its own: mail, sent copies, drafts and marks
// on public relays, files on public Blossom servers, and a second phone with
// the same key seeing all of it.
func TestPublicHome(t *testing.T) {
	ctx := context.Background()
	sk, friendSK := nostr.GeneratePrivateKey(), nostr.GeneratePrivateKey()
	me, _ := nostr.GetPublicKey(sk)
	friend, _ := nostr.GetPublicKey(friendSK)
	r1, home1 := startRelay(t, me)
	r2, home2 := startRelay(t, me)
	r3, friendHome := startRelay(t, friend)
	useDefaults(t, []string{"ws://127.0.0.1:1"}, nil) // replaced in Settings
	// Files: a server that's down, then one that takes them
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	blobs := t.TempDir()
	var blossom *httptest.Server
	blossom = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ona.ServeUpload(blobs, "ws"+strings.TrimPrefix(blossom.URL, "http"), func(string) bool { return true }, w, r) {
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(blossom.Close)
	records := map[string][]string{
		"_nostr.friend": {"v=nostr1;pk=" + friend + ";inbox=" + r3},
		// Your record lists an Ona relay, but you chose public relays
		"_nostr.mine": {"v=nostr1;pk=" + me + ";inbox=" + r1},
	}
	lookup := func(_ context.Context, owner string) (ona.TXTAnswer, error) {
		return ona.TXTAnswer{Values: records[owner], Authenticated: true, RCode: "NOERROR"}, nil
	}
	phone := func(dir string) (*Engine, func(method, path, body string) (int, string)) {
		e, err := newEngine(dir, lookup, make([]byte, 32), token, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := e.useTestKey(sk); err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(e)
		t.Cleanup(server.Close)
		t.Cleanup(e.close)
		return e, func(method, path, body string) (int, string) {
			req, _ := http.NewRequest(method, server.URL+path, strings.NewReader(body))
			req.Header.Set("X-Ona-Token", token)
			req.Header.Set("X-Ona", "1")
			req.Header.Set("Content-Type", "application/json")
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			b, _ := io.ReadAll(res.Body)
			return res.StatusCode, string(b)
		}
	}
	refresh := func(e *Engine) {
		t.Helper()
		// Wait out one already running, then do a whole one
		for range 2 {
			select {
			case <-e.current().StartRefresh(true):
			case <-time.After(30 * time.Second):
				t.Fatal("the refresh didn't finish")
			}
		}
	}
	countWraps := func(h relay.Home, to string) int {
		ch, err := h.Store.QueryEvents(ctx, nostr.Filter{Kinds: []int{1059}, Tags: nostr.TagMap{"p": {to}}})
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for range ch {
			n++
		}
		return n
	}

	dirA := t.TempDir()
	a, callA := phone(dirA)
	settings, _ := json.Marshal(map[string]any{"publicRelays": []string{r1, r2 + "/"}, "fileServers": []string{deadURL, blossom.URL}})
	if code, body := callA("PUT", "/api/phone/public", string(settings)); code != 200 {
		t.Fatalf("choosing public relays: %d %s", code, body)
	}
	if code, _ := callA("PUT", "/api/phone/public", `{"publicRelays":["https://nos.lol"]}`); code != http.StatusBadRequest {
		t.Errorf("an https relay: %d", code)
	}
	// Your address doesn't switch you to the Ona relay it lists
	if code, body := callA("PUT", "/api/inbox/address", `{"address":"mine"}`); code != 200 {
		t.Fatalf("address: %d %s", code, body)
	}
	_, body := callA("GET", "/api/phone", "")
	var s phoneStatus
	json.Unmarshal([]byte(body), &s)
	if s.Relay != "" || len(s.PublicRelays) != 2 || s.PublicRelays[1] != r2 || s.DefaultPublic {
		t.Fatalf("after choosing public relays: %+v", s)
	}

	// Mail that reached one public relay arrives
	rumor := ona.NewRumor(friend, []ona.Recipient{{PubKey: me}}, "hola from a friend", "Hi", "")
	fs, _ := ona.TestKeySigner(friendSK)
	wrap, err := ona.SealAndWrap(ctx, fs, rumor, me, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := home2.Deliver(ctx, &wrap); err != nil {
		t.Fatal(err)
	}
	refresh(a)
	var got string
	for _, m := range a.current().Status().Messages {
		if m.Content == "hola from a friend" {
			got = m.ID
		}
	}
	if got == "" {
		t.Fatal("the friend's message didn't arrive")
	}

	// A file goes to the second file server, the first being down
	att, err := a.current().Upload("note.txt", "text/plain", []byte("a file from the phone"))
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	if _, err := os.Stat(filepath.Join(blobs, att.ID)); err != nil {
		t.Errorf("the file isn't on the file server: %v", err)
	}

	// Sending: to the friend's relay, and your copy to both public relays
	res, err := a.current().Send(ctx, ona.SendRequest{To: "friend", Subject: "From the phone", Text: "no relay of my own", Files: []string{att.ID}})
	if err != nil || !res.Delivered {
		t.Fatalf("send: %+v %v", res, err)
	}
	if n := countWraps(friendHome, friend); n != 2 {
		t.Errorf("the friend's relay has %d wraps, not 2 (the text and the file)", n)
	}
	if n1, n2 := countWraps(home1, me), countWraps(home2, me); n1 != 2 || n2 != 3 {
		t.Errorf("your copies: %d on the first relay, %d on the second (want 2 and 3)", n1, n2)
	}

	// A star and a draft, kept on the public relays
	starred := true
	if err := a.current().Mark(ona.MarkRequest{IDs: []string{got}, Starred: &starred}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.current().SaveDraft(ctx, ona.Draft{To: "friend", Text: "finish this later"}); err != nil {
		t.Fatalf("draft: %v", err)
	}
	refresh(a)

	// A second phone with the same key and relays sees all of it
	b, callB := phone(t.TempDir())
	if code, body := callB("PUT", "/api/phone/public", string(settings)); code != 200 {
		t.Fatalf("phone B: %d %s", code, body)
	}
	refresh(b)
	st := b.current().Status()
	var sent bool
	for _, m := range st.Messages {
		sent = sent || m.Subject == "From the phone"
	}
	if !sent {
		t.Error("phone B doesn't have the sent message")
	}
	if !st.Marks[got].Starred {
		t.Errorf("phone B doesn't have the star: %+v", st.Marks[got])
	}
	if len(st.Drafts) != 1 || st.Drafts[0].Text != "finish this later" {
		t.Errorf("phone B's drafts: %+v", st.Drafts)
	}

	// Of a replaceable event the relays disagree on, the newest counts
	signer, _ := ona.TestKeySigner(sk)
	for i, h := range []relay.Home{home1, home2} {
		ev := nostr.Event{Kind: 30078, CreatedAt: nostr.Timestamp(1000 + i), Tags: nostr.Tags{{"d", "ona/test"}}, Content: fmt.Sprint("version ", i)}
		if err := signer.Sign(ctx, &ev); err != nil {
			t.Fatal(err)
		}
		if err := h.Store.SaveEvent(ctx, &ev); err != nil {
			t.Fatal(err)
		}
	}
	ph := ona.NewPublicHome(nil, []string{r1, r2}, func() ona.Signer { return signer })
	defer ph.Close()
	ch, err := ph.QueryEvents(ctx, nostr.Filter{Kinds: []int{30078}, Authors: []string{me}, Tags: nostr.TagMap{"d": {"ona/test"}}})
	if err != nil {
		t.Fatal(err)
	}
	var versions []string
	for ev := range ch {
		versions = append(versions, ev.Content)
	}
	if len(versions) != 1 || versions[0] != "version 1" {
		t.Errorf("the replaceable event: %v", versions)
	}

	// The choice is kept
	if data, _ := os.ReadFile(filepath.Join(dirA, "phone.json")); !strings.Contains(string(data), `"usePublic": true`) {
		t.Errorf("phone.json: %s", data)
	}
	// Your own relay again
	if code, _ := callA("PUT", "/api/phone/relay", `{"relay":"`+r1+`"}`); code != 200 {
		t.Errorf("back to a relay: %d", code)
	}
	if a.settings.Relay != r1 || a.settings.UsePublic {
		t.Errorf("back to a relay: %+v", a.settings)
	}
}

// An app's pages say which app they're in; the Windows app's are the desktop's.
func TestAppPages(t *testing.T) {
	lookup := func(context.Context, string) (ona.TXTAnswer, error) { return ona.TXTAnswer{}, nil }
	e, err := New(Config{DataDir: t.TempDir(), Lookup: lookup, CacheKey: make([]byte, 32), Token: token, App: "desktop"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	for _, path := range []string{"/", "/setup"} {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("X-Ona-Token", token)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if body := rec.Body.String(); rec.Code != 200 || !strings.Contains(body, `<html lang="en" data-app="desktop">`) {
			t.Errorf("GET %s: %d, not the desktop's page", path, rec.Code)
		}
	}
	if _, err := New(Config{DataDir: t.TempDir(), Lookup: lookup, CacheKey: make([]byte, 16), Token: token}); err == nil {
		t.Error("a short cache key was taken")
	}
}

// An app's own page takes the inbox's place, which stays at /inbox.html;
// without one there's nothing there.
func TestOwnPage(t *testing.T) {
	lookup := func(context.Context, string) (ona.TXTAnswer, error) { return ona.TXTAnswer{}, nil }
	get := func(e *Engine, path string) (int, string) {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("X-Ona-Token", token)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	c := Config{DataDir: t.TempDir(), Lookup: lookup, CacheKey: make([]byte, 32), Token: token, App: "desktop", Head: []byte("<!--app-->")}
	e, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	if code, _ := get(e, "/inbox.html"); code != 404 {
		t.Errorf("no page of its own, and /inbox.html is there: %d", code)
	}
	if code, _ := get(e, "/write"); code != 404 {
		t.Errorf("no write window, and /write is there: %d", code)
	}
	c.DataDir, c.Page = t.TempDir(), []byte(`<html lang="en"><head></head>mine</html>`)
	c.Write = []byte(`<html lang="en"><head></head>writing</html>`)
	own, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(own.Close)
	if _, body := get(own, "/"); body != `<html lang="en" data-app="desktop"><head><!--app--></head>mine</html>` {
		t.Errorf("its own page: %s", body)
	}
	if _, body := get(own, "/write"); body != `<html lang="en" data-app="desktop"><head><!--app--></head>writing</html>` {
		t.Errorf("its write window: %s", body)
	}
	_, was := get(e, "/")
	if code, body := get(own, "/inbox.html"); code != 200 || body != was {
		t.Errorf("/inbox.html isn't the inbox page: %d", code)
	}
	// Settings' choice: the inbox page at / too, until it's changed again
	mine, use := func() string { _, body := get(own, "/"); return body }(), false
	c.DataDir, c.UsePage = t.TempDir(), func() bool { return use }
	chosen, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(chosen.Close)
	if _, body := get(chosen, "/"); body != was {
		t.Errorf("the inbox page chosen, / isn't it: %.80s", body)
	}
	if code, _ := get(chosen, "/write"); code != 200 {
		t.Errorf("a write window left open can't load: %d", code)
	}
	use = true
	if _, body := get(chosen, "/"); body != mine {
		t.Errorf("its own page chosen, / isn't it: %.80s", body)
	}
	// As every page, only with the engine's token
	rec := httptest.NewRecorder()
	own.ServeHTTP(rec, httptest.NewRequest("GET", "/inbox.html", nil))
	if rec.Code != 403 {
		t.Errorf("without the token: %d", rec.Code)
	}
}

// Settings shows the Handshake chain's headers once the engine has them
func TestHandshakeState(t *testing.T) {
	lookup := func(context.Context, string) (ona.TXTAnswer, error) { return ona.TXTAnswer{}, nil }
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "phone.json"), []byte(`{"relay": "ws://127.0.0.1:9"}`), 0o600)
	e, err := New(Config{DataDir: dir, Lookup: lookup, CacheKey: make([]byte, 32), Token: token, App: "desktop"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	get := func() string {
		req := httptest.NewRequest("GET", "/api/phone", nil)
		req.Header.Set("X-Ona-Token", token)
		req.Header.Set("X-Ona", "1")
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec.Body.String()
	}
	if body := get(); strings.Contains(body, "handshake") {
		t.Errorf("no Handshake engine, but: %s", body)
	}
	defer func(old func() (int, bool)) { handshakeTip = old }(handshakeTip)
	handshakeTip = func() (int, bool) { return 0, false }
	if body := get(); !strings.Contains(body, `"handshake":{"synced":false}`) {
		t.Errorf("syncing: %s", body)
	}
	handshakeTip = func() (int, bool) { return 312345, true }
	if body := get(); !strings.Contains(body, `"handshake":{"synced":true,"height":312345}`) {
		t.Errorf("synced: %s", body)
	}
}
