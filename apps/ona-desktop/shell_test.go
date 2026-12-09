package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"

	onaapp "github.com/galetaire/ona/packages/ona-app"
	"github.com/galetaire/ona/packages/ona-relay/ona"
)

// fakeSystem: Windows Hello answers what the test says, and the window's
// and the clipboard's calls are noted
type fakeSystem struct {
	result int32
	asked  int
	calls  []string
}

func (f *fakeSystem) hello(string) (int32, error) { f.asked++; return f.result, nil }
func (f *fakeSystem) openURL(u string) error      { f.calls = append(f.calls, "open "+u); return nil }
func (f *fakeSystem) protect(on bool) error {
	f.calls = append(f.calls, map[bool]string{true: "protect", false: "unprotect"}[on])
	return nil
}
func (f *fakeSystem) copySecret(text string) error {
	f.calls = append(f.calls, "copy "+text)
	return nil
}

// newShell: the app's engine with a throwaway key kept as yours, and the
// shell around it. Its relay is a closed port: nothing leaves the machine.
func newShell(t *testing.T) (*shell, *fakeSystem, string) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "phone.json"), []byte(`{"relay": "ws://127.0.0.1:9"}`), 0o600)
	lookup := func(context.Context, string) (ona.TXTAnswer, error) { return ona.TXTAnswer{RCode: "NXDOMAIN"}, nil }
	sys := &fakeSystem{}
	sh := &shell{token: randomHex(32), native: randomHex(32), sys: sys}
	var err error
	sh.engine, err = onaapp.New(onaapp.Config{DataDir: dir, Lookup: lookup, CacheKey: bytes.Repeat([]byte{7}, 32),
		Token: sh.token, NativeToken: sh.native, App: "desktop", Head: []byte(pageHead)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sh.engine.Close)
	nsec, _ := nip19.EncodePrivateKey(nostr.GeneratePrivateKey())
	if code, body := do(sh, "POST", "/api/phone/key", `{"nsec": "`+nsec+`"}`, "X-Ona-Token", sh.token); code != 200 {
		t.Fatalf("keeping the key: %d %s", code, body)
	}
	return sh, sys, nsec
}

func do(h http.Handler, method, path, body string, headers ...string) (int, string) {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("X-Ona", "1")
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestShowYourSecretKey(t *testing.T) {
	sh, sys, nsec := newShell(t)
	page := []string{"Cookie", "ona=" + sh.token} // what the page sends

	// The pages: the desktop's, with the shell's script
	for _, path := range []string{"/", "/setup"} {
		if code, body := do(sh, "GET", path, "", page...); code != 200 || !strings.Contains(body, `data-app="desktop"`) || !strings.Contains(body, "window.OnaSecret = ") {
			t.Errorf("GET %s: %d, not the desktop's page with OnaSecret", path, code)
		}
	}
	// Not without the page's cookie, nor from a form (no X-Ona), nor a GET
	if code, _ := do(sh, "POST", "/app/key/show", ""); code != http.StatusForbidden {
		t.Errorf("without the cookie: %d", code)
	}
	req := httptest.NewRequest("POST", "/app/key/show", nil)
	req.Header.Set("Cookie", "ona="+sh.token)
	rec := httptest.NewRecorder()
	sh.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("without X-Ona: %d", rec.Code)
	}
	if code, _ := do(sh, "GET", "/app/key/show", "", page...); code != http.StatusForbidden {
		t.Errorf("a GET: %d", code)
	}
	if sys.asked != 0 {
		t.Fatal("Windows Hello was asked for a refused request")
	}
	// The page can't ask the engine itself
	if code, body := do(sh, "POST", "/api/phone/key/show", "", page...); code != http.StatusForbidden || strings.Contains(body, "nsec1") || !strings.Contains(body, "Windows Hello") {
		t.Errorf("the engine, from the page: %d %s", code, body)
	}

	// Cancelled: nothing shown, nothing said
	sys.result = helloCanceled
	code, body := do(sh, "POST", "/app/key/show", "", page...)
	if code != 200 || strings.Contains(body, "nsec1") || !strings.Contains(body, `"error":""`) || len(sys.calls) != 0 {
		t.Errorf("cancelled: %d %s %v", code, body, sys.calls)
	}
	// No Windows Hello: how to set it up
	sys.result = helloNotConfigured
	if _, body := do(sh, "POST", "/app/key/show", "", page...); !strings.Contains(body, "Set up Windows Hello") || strings.Contains(body, "nsec1") {
		t.Errorf("not set up: %s", body)
	}
	// Verified: the window is guarded first, then the key
	sys.result = helloVerified
	code, body = do(sh, "POST", "/app/key/show", "", page...)
	var got struct{ Nsec string }
	json.Unmarshal([]byte(body), &got)
	if code != 200 || got.Nsec != nsec {
		t.Fatalf("verified: %d, not the key", code)
	}
	if len(sys.calls) != 1 || sys.calls[0] != "protect" {
		t.Errorf("the window wasn't guarded first: %v", sys.calls)
	}
	if sys.asked != 3 {
		t.Errorf("Windows Hello asked %d times, not 3", sys.asked)
	}

	// Guarding and copying
	sys.calls = nil
	do(sh, "POST", "/app/protect", `{"on": false}`, page...)
	if code, _ := do(sh, "POST", "/app/copy", `{"text": "abc"}`, page...); code != 200 {
		t.Errorf("copy: %d", code)
	}
	if code, _ := do(sh, "POST", "/app/copy", `{}`, page...); code != http.StatusBadRequest {
		t.Errorf("copying nothing: %d", code)
	}
	if strings.Join(sys.calls, ",") != "unprotect,copy abc" {
		t.Errorf("calls: %v", sys.calls)
	}
}

// The engine's messages name the computer, not a phone
func TestSaysComputer(t *testing.T) {
	sh, _, _ := newShell(t)
	do(sh, "POST", "/api/phone/disconnect", "", "X-Ona-Token", sh.token)
	sys := sh.sys.(*fakeSystem)
	sys.result = helloVerified
	if _, body := do(sh, "POST", "/app/key/show", "", "Cookie", "ona="+sh.token); !strings.Contains(body, "this computer") {
		t.Errorf("no key kept: %s", body)
	}
}

// WinRT's IID for IAsyncOperation<Boolean>, as Windows' headers give it
func TestPinterfaceIID(t *testing.T) {
	got := pinterfaceIID("pinterface({9fc2b0bb-e446-44e2-aa61-9cab8f636af2};b1)").String()
	if want := "{CDB5EFB3-5788-509D-9BE1-71CCB8A3362A}"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestCacheKey(t *testing.T) {
	dir := t.TempDir()
	key, err := cacheKey(dir)
	if err != nil || len(key) != 32 {
		t.Fatal(key, err)
	}
	sealed, _ := os.ReadFile(filepath.Join(dir, cacheKeyFile))
	if bytes.Contains(sealed, key) {
		t.Fatal("the key is in the file in the clear")
	}
	again, err := cacheKey(dir)
	if err != nil || !bytes.Equal(again, key) {
		t.Fatalf("reopened: %v", err)
	}
	// Sealed elsewhere: refused, and the file kept
	damaged := bytes.Clone(sealed)
	damaged[len(damaged)-1] ^= 0xff
	os.WriteFile(filepath.Join(dir, cacheKeyFile), damaged, 0o600)
	if _, err := cacheKey(dir); err == nil || !strings.Contains(err.Error(), "another Windows account") {
		t.Errorf("a damaged seal: %v", err)
	}
	if after, _ := os.ReadFile(filepath.Join(dir, cacheKeyFile)); !bytes.Equal(after, damaged) {
		t.Error("the damaged file was replaced")
	}
}

// Only web and mail links leave Ona, rebuilt before Windows sees them
func TestLinksOut(t *testing.T) {
	sh, sys, _ := newShell(t)
	page := []string{"Cookie", "ona=" + sh.token}
	for _, c := range []struct {
		url  string
		code int
	}{
		{"https://example.com/a?b=c#d", 200},
		{"http://example.com", 200},
		{"mailto:ana@example.com", 200},
		{"file:///C:/Windows/System32/calc.exe", 400},
		{`C:\Windows\System32\calc.exe`, 400},
		{"javascript:alert(1)", 400},
		{"ms-settings:privacy", 400},
		{"nostr:npub1x", 400},
		{"https:///nohost", 400},
		{"https://example.com/a b", 400},
		{"", 400},
	} {
		body, _ := json.Marshal(map[string]string{"url": c.url})
		if code, _ := do(sh, "POST", "/app/open", string(body), page...); code != c.code {
			t.Errorf("%q: %d, want %d", c.url, code, c.code)
		}
	}
	if got := strings.Join(sys.calls, ","); got != "open https://example.com/a?b=c#d,open http://example.com,open mailto:ana@example.com" {
		t.Errorf("opened: %s", got)
	}
	if code, _ := do(sh, "POST", "/app/open", `{"url": "https://example.com"}`); code != http.StatusForbidden {
		t.Errorf("without the cookie: %d", code)
	}
}

func TestPlace(t *testing.T) {
	dir := t.TempDir()
	everywhere := func(x, y int) bool { return true }
	if _, ok := loadPlace(dir, everywhere); ok {
		t.Error("a place before any was saved")
	}
	want := place{X: 100, Y: 80, Width: 1100, Height: 700, Maximised: true}
	if err := savePlace(dir, want); err != nil {
		t.Fatal(err)
	}
	if got, ok := loadPlace(dir, everywhere); !ok || got != want {
		t.Errorf("got %+v %v", got, ok)
	}
	// Its monitor unplugged: forgotten
	if _, ok := loadPlace(dir, func(x, y int) bool { return false }); ok {
		t.Error("a place off every screen")
	}
	// Too small, or not JSON
	savePlace(dir, place{Width: 100, Height: 50})
	if _, ok := loadPlace(dir, everywhere); ok {
		t.Error("a window too small to use")
	}
	os.WriteFile(filepath.Join(dir, placeFile), []byte("{"), 0o600)
	if _, ok := loadPlace(dir, everywhere); ok {
		t.Error("a broken file")
	}
	// This screen's middle is on a screen; far away isn't
	if !onScreen(10, 10) || onScreen(-1000000, -1000000) {
		t.Error("onScreen")
	}
}
