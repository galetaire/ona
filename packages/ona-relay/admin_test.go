package main

import (
	"context"
	"encoding/json"
	"fmt"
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
	"github.com/galetaire/ona/packages/ona-relay/relay"
	"github.com/galetaire/ona/packages/ona-relay/web"
)

func TestSettingsStore(t *testing.T) {
	dir := t.TempDir()
	owner := newKey()
	t.Setenv("ONA_OWNERS", owner.pk)
	t.Setenv("ONA_RELAY_URL", "wss://ona.example/")
	t.Setenv("ONA_MIN_POW", "")
	// No settings.json yet: the environment is the starting point
	store, err := OpenSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s := store.Get(); len(s.Owners) != 1 || s.Owners[0] != owner.pk || s.RelayURL != "wss://ona.example" {
		t.Fatalf("from the environment: %+v", s)
	}
	for _, bad := range []Settings{{RelayURL: "https://ona.example"}, {RelayURL: "wss://ona.example/path"}, {MinPow: 40}} {
		if _, err := store.Save(bad); err == nil {
			t.Errorf("Save(%+v): want an error", bad)
		}
	}
	if _, err := store.Save(Settings{Owners: []string{owner.pk}, RelayURL: "wss://ona.galetaire", MinPow: 12}); err != nil {
		t.Fatal(err)
	}
	// Once saved, the file wins over the environment
	t.Setenv("ONA_RELAY_URL", "wss://elsewhere")
	again, err := OpenSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s := again.Get(); s.RelayURL != "wss://ona.galetaire" || s.MinPow != 12 {
		t.Fatalf("reopened: %+v", s)
	}
	if info, err := os.Stat(filepath.Join(dir, "settings.json")); err != nil || info.Size() == 0 {
		t.Fatalf("settings.json: %v", err)
	}
}

type adminFixture struct {
	admin    *Admin
	rules    *relay.Rules
	restarts atomic.Int32
}

func newAdmin(t *testing.T, trusted bool) *adminFixture {
	t.Helper()
	t.Setenv("ONA_OWNERS", "")
	t.Setenv("ONA_RELAY_URL", "")
	t.Setenv("ONA_MIN_POW", "")
	t.Setenv("ONA_ALLOW_ANY_SOURCE", "")
	t.Setenv("ONA_TRUSTED_IPS", "")
	dir := t.TempDir()
	store, err := OpenSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	f := &adminFixture{rules: relay.NewRules(nil, 0)}
	source := NewSourceCheck()
	if !trusted {
		// Only a made-up address counts as Umbrel's
		source = &SourceCheck{static: map[string]bool{"10.99.99.99": true}, proxyIPs: map[string]bool{}, logged: map[string]bool{}}
	}
	f.admin = &Admin{settings: store, ui: openUI(dir, false), rules: f.rules, source: source, hostPort: "4848",
		count:   func(context.Context, nostr.Filter) (int64, error) { return 2, nil },
		restart: func() { f.restarts.Add(1) }}
	return f
}

func (f *adminFixture) do(method, path, body string, headers map[string]string) (int, map[string]any) {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:5555"
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	f.admin.ServeHTTP(rec, req)
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// Which page is at / is Settings' choice (docs/ona-desktop-ui.md), kept
// after a restart. Today's is always at /inbox.html too: for phones, and for
// Settings' signature and picture
func TestAdminNewUI(t *testing.T) {
	f := newAdmin(t, true)
	f.admin.inbox = &ona.Inbox{}
	get := func(path string) (int, string) {
		req := httptest.NewRequest("GET", path, nil)
		req.RemoteAddr = "127.0.0.1:5555"
		rec := httptest.NewRecorder()
		f.admin.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	shows := func(when, want string) {
		t.Helper()
		page := map[string]string{"classic": string(web.Inbox), "new": string(web.Desktop())}[want]
		if code, got := get("/"); code != http.StatusOK || got != page {
			t.Errorf("%s, /: %d, and not the %s page", when, code, want)
		}
		if _, status := f.do("GET", "/api/status", "", nil); status["interface"] != want {
			t.Errorf("%s, the settings page hears %v, want %s", when, status["interface"], want)
		}
		if code, got := get("/inbox.html"); code != http.StatusOK || got != string(web.Inbox) {
			t.Errorf("%s, /inbox.html: %d, and not today's page", when, code)
		}
		if code, got := get("/write"); code != http.StatusOK || got != string(web.Write()) {
			t.Errorf("%s, /write: %d, and not the write window", when, code)
		}
	}
	dir := filepath.Dir(f.admin.ui.path)
	choose := func(name string, headers map[string]string) int {
		code, _ := f.do("PUT", "/api/interface", `{"interface": "`+name+`"}`, headers)
		return code
	}
	ours := map[string]string{"X-Ona": "1"}

	shows("nothing chosen", "classic")
	if code := choose("new", nil); code != http.StatusForbidden {
		t.Errorf("without X-Ona: %d", code)
	}
	if code := choose("newer", ours); code != http.StatusBadRequest {
		t.Errorf("no such interface: %d", code)
	}
	shows("refused", "classic")
	if code := choose("new", ours); code != http.StatusOK {
		t.Fatalf("choosing: %d", code)
	}
	shows("the new one chosen", "new")
	f.admin.ui = openUI(dir, false)
	shows("after a restart", "new")
	// The relay's settings are kept apart: neither touches the other
	if _, err := os.Stat(filepath.Join(dir, "settings.json")); !os.IsNotExist(err) {
		t.Errorf("choosing wrote settings.json: %v", err)
	}
	if code, _ := f.do("PUT", "/api/settings", `{"minPow": 3}`, ours); code != http.StatusOK {
		t.Fatalf("saving the relay's: %d", code)
	}
	shows("the relay's settings saved", "new")

	// Once the new one is the default: who chose today's keeps it
	choose("classic", ours)
	f.admin.ui = openUI(dir, true)
	shows("today's chosen, the new one the default", "classic")
	f.admin.ui = openUI(t.TempDir(), true)
	shows("nothing chosen, the new one the default", "new")
	// A file that can't be read doesn't keep the inbox shut
	os.WriteFile(filepath.Join(dir, "interface.json"), []byte("{"), 0o600)
	f.admin.ui = openUI(dir, false)
	shows("a broken file", "classic")

	// The release's default, which ONA_NEWUI changes
	for env, want := range map[string]bool{"": true, "1": true, "0": false} {
		if got := newByDefault(env); got != want {
			t.Errorf("ONA_NEWUI=%q: %v, want %v", env, got, want)
		}
	}
}

func TestAdminSavesAndAppliesOwners(t *testing.T) {
	f := newAdmin(t, true)
	owner := newKey()
	npub, _ := nip19.EncodePublicKey(owner.pk)
	wrap := wrapFor(t, owner.pk)

	// No owners yet: the relay takes nothing
	if reject, _ := f.rules.RejectEvent(context.Background(), &wrap); !reject {
		t.Fatal("a wrap was accepted before any owner was set")
	}
	body := `{"owners": "` + npub + `", "relayUrl": "", "minPow": 0}`
	if code, out := f.do("PUT", "/api/settings", body, nil); code != http.StatusForbidden {
		t.Fatalf("without X-Ona: %d %v", code, out)
	}
	code, out := f.do("PUT", "/api/settings", body, map[string]string{"X-Ona": "1"})
	if code != http.StatusOK {
		t.Fatalf("save: %d %v", code, out)
	}
	owners := out["owners"].([]any)
	if len(owners) != 1 || owners[0].(map[string]any)["hex"] != owner.pk || owners[0].(map[string]any)["messages"] != float64(2) {
		t.Fatalf("status after saving: %v", out)
	}
	// Applied at once, without a restart
	if reject, msg := f.rules.RejectEvent(context.Background(), &wrap); reject {
		t.Fatalf("a wrap for the new owner was refused: %s", msg)
	}
	time.Sleep(700 * time.Millisecond)
	if f.restarts.Load() != 0 || out["restartNeeded"] != false {
		t.Fatalf("restart for an owner change: %d, %v", f.restarts.Load(), out["restartNeeded"])
	}

	if code, out := f.do("PUT", "/api/settings", `{"owners": "nsec1abc"}`, map[string]string{"X-Ona": "1"}); code != http.StatusBadRequest || !strings.Contains(out["error"].(string), "secret key") {
		t.Fatalf("an nsec: %d %v", code, out)
	}
}

func TestAdminRestartsForANewAddress(t *testing.T) {
	f := newAdmin(t, true)
	code, out := f.do("PUT", "/api/settings", `{"owners": "", "relayUrl": "wss://ona.galetaire", "minPow": 0}`, map[string]string{"X-Ona": "1"})
	if code != http.StatusOK || out["restartNeeded"] != true {
		t.Fatalf("save: %d %v", code, out)
	}
	// The restart runs just after the answer is sent
	for tries := 0; f.restarts.Load() == 0 && tries < 30; tries++ {
		time.Sleep(50 * time.Millisecond)
	}
	if n := f.restarts.Load(); n != 1 {
		t.Fatalf("restarts: %d, want 1", n)
	}
}

// Public relays instead of this relay reached from outside: saved, shown
// with the defaults, and applied by a restart only when the home changes
func TestAdminPublicRelays(t *testing.T) {
	f := newAdmin(t, true)
	f.admin.running = Settings{UsePublic: true}
	hdr := map[string]string{"X-Ona": "1"}
	save := func(body string) (int, map[string]any) {
		t.Helper()
		return f.do("PUT", "/api/settings", `{"owners": "", "relayUrl": "", "minPow": 0, `+body+`}`, hdr)
	}
	strs := func(v any) string { return fmt.Sprint(v) }

	// As it runs: the usual lists, no restart
	code, out := save(`"usePublic": true, "publicRelays": "", "fileServers": ""`)
	if code != http.StatusOK || out["usePublic"] != true || out["defaultPublic"] != true || out["restartNeeded"] != false ||
		strs(out["publicRelays"]) != strs(out["usualRelays"]) || strs(out["fileServers"]) != strs(out["usualServers"]) {
		t.Fatalf("the usual public relays: %d %v", code, out)
	}
	// Lists of your own, one per line or with commas: a restart
	code, out = save(`"usePublic": true, "publicRelays": "wss://a.example/\nwss://b.example, wss://a.example", "fileServers": "https://files.example"`)
	if code != http.StatusOK || out["restartNeeded"] != true || out["defaultPublic"] != false ||
		strs(out["publicRelays"]) != "[wss://a.example wss://b.example]" || strs(out["fileServers"]) != "[https://files.example]" {
		t.Fatalf("your own lists: %d %v", code, out)
	}
	for tries := 0; f.restarts.Load() == 0 && tries < 30; tries++ {
		time.Sleep(50 * time.Millisecond)
	}
	if n := f.restarts.Load(); n != 1 {
		t.Fatalf("restarts: %d, want 1", n)
	}
	// Kept in settings.json
	reopened, err := OpenSettings(filepath.Dir(f.admin.settings.path))
	if err != nil {
		t.Fatal(err)
	}
	if s := reopened.Get(); !s.UsePublic || strs(s.PublicRelays) != "[wss://a.example wss://b.example]" || strs(s.FileServers) != "[https://files.example]" {
		t.Fatalf("settings.json: %+v", s)
	}
	// A wrong address is refused, and nothing changes
	if code, out := save(`"usePublic": true, "publicRelays": "https://nos.lol"`); code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(out["error"]), "relay's address") {
		t.Fatalf("an https relay: %d %v", code, out)
	}
	// Back to this relay: its lists don't matter
	if _, out := save(`"usePublic": false`); out["usePublic"] != false || out["runningPublic"] != true || out["restartNeeded"] != true {
		t.Fatalf("back to this relay: %v", out)
	}
	if !(Settings{RelayURL: "wss://x"}).sameHome(Settings{RelayURL: "wss://x", PublicRelays: []string{"wss://other"}}) {
		t.Error("public lists matter only in public mode")
	}
}

func TestAdminOnlyThroughUmbrel(t *testing.T) {
	f := newAdmin(t, false)
	for _, path := range []string{"/", "/api/status"} {
		if code, _ := f.do("GET", path, "", nil); code != http.StatusForbidden {
			t.Errorf("GET %s from outside Umbrel: %d, want 403", path, code)
		}
	}
	ok := newAdmin(t, true)
	if code, _ := ok.do("GET", "/", "", nil); code != http.StatusOK {
		t.Errorf("GET / through Umbrel: %d", code)
	}
}

// The pages' logo and the empty Inbox's picture are served (the Umbrel
// menu's icon, ona-inbox/ona.svg, is another drawing since 0.2.59)
func TestLogos(t *testing.T) {
	f := newAdmin(t, true)
	req := httptest.NewRequest("GET", "/ona.svg", nil)
	req.RemoteAddr = "127.0.0.1:5555"
	rec := httptest.NewRecorder()
	f.admin.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("GET /ona.svg: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	// The empty Inbox's picture, the logo before 0.2.59
	req = httptest.NewRequest("GET", "/clear.svg", nil)
	req.RemoteAddr = "127.0.0.1:5555"
	rec = httptest.NewRecorder()
	f.admin.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != string(web.Clear) || string(web.Clear) == string(logo) {
		t.Fatalf("GET /clear.svg: %d, %d bytes", rec.Code, rec.Body.Len())
	}
}

func TestOwners(t *testing.T) {
	k := newKey()
	npub, _ := nip19.EncodePublicKey(k.pk)
	other := newKey()
	owners, err := ParseOwners(" " + npub + ",\n" + strings.ToUpper(k.pk) + " nostr:" + npub + "\r\n" + other.pk)
	if err != nil || len(owners) != 2 || owners[0] != k.pk || owners[1] != other.pk {
		t.Fatalf("ParseOwners: %v, %v", owners, err)
	}
	if owners, err := ParseOwners("  "); err != nil || len(owners) != 0 {
		t.Fatalf("ParseOwners of nothing: %v, %v", owners, err)
	}
	for _, bad := range []string{"npub1abc", "123"} {
		if _, err := ParseOwners(bad); err == nil {
			t.Errorf("ParseOwners(%q): want an error", bad)
		}
	}
	nsec, _ := nip19.EncodePrivateKey(k.sk)
	if _, err := ParseOwners(nsec); err == nil || !strings.Contains(err.Error(), "secret key") {
		t.Errorf("an nsec: got %v, want a warning about secret keys", err)
	}
}

// The pages: the inbox at /, the setup page at /setup
// The page shows pictures through blob: links it makes itself (attachments,
// custom emoji, people's pictures); the policy must let them show, and only
// them besides its own files.
func TestPagePolicy(t *testing.T) {
	f := newAdmin(t, true)
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "127.0.0.1:5555"
	rec := httptest.NewRecorder()
	f.admin.ServeHTTP(rec, req)
	csp := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "img-src 'self' blob:;") || !strings.Contains(csp, "default-src 'self';") {
		t.Fatalf("Content-Security-Policy: %q", csp)
	}
}

func TestAdminPages(t *testing.T) {
	f := newAdmin(t, true)
	in, err := ona.NewInbox(t.TempDir(), nil, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	f.admin.inbox = in
	for path, want := range map[string]string{"/": "Welcome to Ona", "/setup": "Owner keys"} {
		code, body := f.page(path)
		if code != http.StatusOK || !strings.Contains(body, want) {
			t.Errorf("GET %s: %d, want a page with %q", path, code, want)
		}
	}
	// The inbox's API goes to the inbox, through the same checks
	if code, out := f.do("GET", "/api/inbox", "", map[string]string{"X-Ona": "1"}); code != http.StatusOK || out["connected"] != false {
		t.Errorf("GET /api/inbox: %d %v", code, out)
	}
	f.admin.inbox = nil
	if code, _ := f.do("GET", "/api/inbox", "", map[string]string{"X-Ona": "1"}); code != http.StatusNotFound {
		t.Errorf("GET /api/inbox without an inbox: %d", code)
	}
}

func (f *adminFixture) page(path string) (int, string) {
	req := httptest.NewRequest("GET", path, nil)
	req.RemoteAddr = "127.0.0.1:5555"
	rec := httptest.NewRecorder()
	f.admin.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}
