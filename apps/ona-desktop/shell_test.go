package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	saveTo string // the path the Save dialog "chooses"
	starts bool
}

func (f *fakeSystem) saveAs(name string) (string, error) {
	f.calls = append(f.calls, "save as "+name)
	return f.saveTo, nil
}
func (f *fakeSystem) startsUp() bool { return f.starts }
func (f *fakeSystem) setStartUp(on bool) error {
	f.starts = on
	f.calls = append(f.calls, map[bool]string{true: "start up", false: "don't start up"}[on])
	return nil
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
	sh := &shell{token: randomHex(32), native: randomHex(32), sys: sys, prefs: openPrefs(dir)}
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
	// Not without the page's cookie (where the shell doesn't vouch for the
	// window itself), nor from a form (no X-Ona), nor a GET
	if code, _ := do(sh, "POST", "/app/key/show", ""); followsRedirects && code != http.StatusForbidden {
		t.Errorf("without the cookie: %d", code)
	}
	// (Where the shell vouches for the window, that one went through)
	sys.asked, sys.calls = 0, nil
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
	// Not set up (no Windows Hello): the system's own words, never the key
	sys.result = helloNotConfigured
	if _, body := do(sh, "POST", "/app/key/show", "", page...); helloSays(helloNotConfigured) == "" || !strings.Contains(body, helloSays(helloNotConfigured)) || strings.Contains(body, "nsec1") {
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
	if code, _ := do(sh, "POST", "/app/open", `{"url": "https://example.com"}`); followsRedirects && code != http.StatusForbidden {
		t.Errorf("without the cookie: %d", code)
	}
}

func TestPlace(t *testing.T) {
	dir := t.TempDir()
	everywhere := func(x, y int) bool { return true }
	if _, ok := loadPlace(dir, placeFile, everywhere); ok {
		t.Error("a place before any was saved")
	}
	want := place{X: 100, Y: 80, Width: 1100, Height: 700, Maximised: true}
	if err := savePlace(dir, placeFile, want); err != nil {
		t.Fatal(err)
	}
	if got, ok := loadPlace(dir, placeFile, everywhere); !ok || got != want {
		t.Errorf("got %+v %v", got, ok)
	}
	// Its monitor unplugged: forgotten
	if _, ok := loadPlace(dir, placeFile, func(x, y int) bool { return false }); ok {
		t.Error("a place off every screen")
	}
	// Too small, or not JSON
	savePlace(dir, placeFile, place{Width: 100, Height: 50})
	if _, ok := loadPlace(dir, placeFile, everywhere); ok {
		t.Error("a window too small to use")
	}
	os.WriteFile(filepath.Join(dir, placeFile), []byte("{"), 0o600)
	if _, ok := loadPlace(dir, placeFile, everywhere); ok {
		t.Error("a broken file")
	}
}

func TestNewMail(t *testing.T) {
	me, ana, bo := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	id := func(c string) string { return strings.Repeat(c, 64) }
	st := ona.InboxStatus{Connected: true, PubKey: me,
		Contacts: map[string]string{ana: "Ana Puig"}, Known: map[string]bool{ana: true},
		Blocked: map[string]bool{}, Marks: map[string]ona.Mark{}}
	st.Messages = []ona.Message{
		{ID: id("1"), From: ana, Subject: "Old", CreatedAt: 100},
	}
	// The first check only sets the mark, at least now
	notes, seen := newMail(st, 0, true, 150)
	if len(notes) != 0 || seen != 150 {
		t.Fatalf("first check: %v %d", notes, seen)
	}
	st.Messages = append(st.Messages,
		ona.Message{ID: id("2"), From: ana, Subject: "Lunch", CreatedAt: 200},
		ona.Message{ID: id("3"), From: ana, Content: "And bring the map\nplease", CreatedAt: 210},
		ona.Message{ID: id("4"), From: bo, Subject: "Hello", CreatedAt: 220},
		ona.Message{ID: id("5"), From: me, Subject: "Mine", CreatedAt: 230},
		ona.Message{ID: id("6"), From: bo, Subject: "Read already", CreatedAt: 240},
	)
	st.Marks[id("6")] = ona.Mark{Read: true}
	notes, seen = newMail(st, 150, true, 300)
	if seen != 240 || len(notes) != 2 {
		t.Fatalf("notes: %+v, mark %d", notes, seen)
	}
	if n := notes[0]; n.Title != "Ana Puig" || n.Body != "2 new messages: And bring the map" || n.MessageID != id("3") {
		t.Errorf("Ana's: %+v", n)
	}
	if n := notes[1]; !strings.HasPrefix(n.Title, "Request from npub1") || n.Body != "Hello" || n.MessageID != id("4") {
		t.Errorf("a request: %+v", n)
	}
	// Without the sender: one notification that says only how many
	notes, _ = newMail(st, 150, false, 300)
	if len(notes) != 1 || notes[0].Title != "New mail" || notes[0].Body != "3 new messages" || notes[0].From != "" || notes[0].MessageID != id("4") {
		t.Errorf("without the sender: %+v", notes)
	}
	// Seen before: nothing again
	if notes, _ := newMail(st, 240, true, 300); len(notes) != 0 {
		t.Errorf("again: %+v", notes)
	}
	// A blocked sender's, and a filed one, aren't news
	st.Blocked[bo] = true
	st.Marks[id("2")] = ona.Mark{Folder: "archive"}
	st.Marks[id("3")] = ona.Mark{Folder: "trash"}
	if notes, _ := newMail(st, 150, true, 300); len(notes) != 0 {
		t.Errorf("blocked and filed: %+v", notes)
	}
}

func TestFileName(t *testing.T) {
	for in, want := range map[string]string{
		"report.pdf":          "report.pdf",
		`..\..\Windows\x.exe`: "x.exe",
		"../../etc/passwd":    "passwd",
		`a<b>c:"d|e?f*.txt`:   "a_b_c__d_e_f_.txt",
		"CON.txt":             "_CON.txt",
		"nul":                 "_nul",
		"name. ":              "name",
		"":                    "File",
		"tab\there":           "tab_here",
	} {
		if got := fileName(in); got != want {
			t.Errorf("fileName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDesktopPrefs(t *testing.T) {
	sh, sys, _ := newShell(t)
	ask := func(body string) map[string]bool {
		code, out := do(sh, "POST", "/app/prefs", body, "X-Ona-Token", sh.token)
		if code != 200 {
			t.Fatalf("prefs: %d %s", code, out)
		}
		var all map[string]any
		json.Unmarshal([]byte(out), &all)
		p := map[string]bool{}
		for k, v := range all {
			if on, ok := v.(bool); ok {
				p[k] = on
			}
		}
		return p
	}
	if p := ask(`{}`); !p["closeToTray"] || !p["notify"] || !p["showSender"] || p["startWithWindows"] {
		t.Errorf("the first choices: %v", p)
	}
	if p := ask(`{"closeToTray": false, "showSender": false, "startWithWindows": true}`); p["closeToTray"] || p["showSender"] || !p["notify"] || !p["startWithWindows"] {
		t.Errorf("changed: %v", p)
	}
	if again := openPrefs(filepath.Dir(sh.prefs.file)).get(); again.CloseToTray || again.ShowSender || !again.Notify {
		t.Errorf("kept: %+v", again)
	}
	// The new window's look: kept whole, without what the page doesn't know,
	// and left alone by the other choices
	ask(`{"look": {"layout": "below", "list": "tiles", "spacing": "compact", "hideFolders": true, "foldersWidth": 260, "listWidth": -5, "hideFilter": true, "sort": "who", "reverse": true}}`)
	ask(`{"notify": true}`)
	if again, want := openPrefs(filepath.Dir(sh.prefs.file)).get().Look, (look{Layout: "below", Spacing: "compact", HideFolders: true, HideFilter: true, Sort: "who", Reverse: true, FoldersWidth: 260}); again != want {
		t.Errorf("the look kept: %+v, want %+v", again, want)
	}
	if _, out := do(sh, "POST", "/app/prefs", `{}`, "X-Ona-Token", sh.token); !strings.Contains(out, `"look":{"layout":"below","spacing":"compact","hideFolders":true,"hideFilter":true,"sort":"who","reverse":true,"foldersWidth":260}`) {
		t.Errorf("the look told to the page: %s", out)
	}
	// The interface: the default until you choose, and then your choice,
	// whatever the default is
	shown := func() string {
		_, out := do(sh, "POST", "/app/prefs", `{}`, "X-Ona-Token", sh.token)
		var p struct{ Interface string }
		json.Unmarshal([]byte(out), &p)
		return p.Interface
	}
	if got := shown(); got != "classic" {
		t.Errorf("nothing chosen: %q", got)
	}
	sh.newByDefault = true
	if got := shown(); got != "new" || !sh.showsNew() {
		t.Errorf("nothing chosen, the new one the default: %q", got)
	}
	ask(`{"interface": "classic"}`)
	if got := shown(); got != "classic" || sh.showsNew() {
		t.Errorf("today's chosen, the new one the default: %q", got)
	}
	sh.newByDefault = false
	ask(`{"interface": "new"}`)
	if code, _ := do(sh, "POST", "/app/prefs", `{"interface": "newer"}`, "X-Ona-Token", sh.token); code != http.StatusBadRequest {
		t.Errorf("no such interface: %d", code)
	}
	if again := openPrefs(filepath.Dir(sh.prefs.file)).get(); again.Interface != "new" || again.Look.Layout != "below" {
		t.Errorf("the interface kept: %+v", again)
	}
	ask(`{"startWithWindows": true}`)
	if strings.Join(sys.calls, ",") != "start up" {
		t.Errorf("Windows asked: %v", sys.calls)
	}
	// Only the page: without its token, nothing
	if code, _ := do(sh, "POST", "/app/prefs", `{"notify": false}`); followsRedirects && code != http.StatusForbidden {
		t.Errorf("without the token: %d", code)
	}
}

func TestSaveFile(t *testing.T) {
	sh, sys, _ := newShell(t)
	sys.saveTo = filepath.Join(t.TempDir(), "x")
	if code, _ := do(sh, "POST", "/app/save", `{"id": "../../secret", "name": "a"}`, "X-Ona-Token", sh.token); code != http.StatusBadRequest {
		t.Errorf("a made-up id: %d", code)
	}
	// A file the engine doesn't have: its error, and no dialog
	code, out := do(sh, "POST", "/app/save", `{"id": "`+strings.Repeat("e", 64)+`", "name": "a.txt"}`, "X-Ona-Token", sh.token)
	if code == 200 || !strings.Contains(out, "error") || len(sys.calls) != 0 {
		t.Errorf("no such file: %d %s %v", code, out, sys.calls)
	}
	if _, err := os.Stat(sys.saveTo); err == nil {
		t.Error("something was written")
	}

	// A file the engine opens: the dialog suggests a safe name, and the
	// file is written where it says
	id := strings.Repeat("f", 64)
	sh.files = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/inbox/files/"+id || r.Header.Get("X-Ona-Token") != sh.token {
			http.Error(w, `{"error": "no"}`, http.StatusNotFound)
			return
		}
		w.Write([]byte("the file's bytes"))
	})
	code, out = do(sh, "POST", "/app/save", `{"id": "`+id+`", "name": "../notes:1.txt"}`, "X-Ona-Token", sh.token)
	if data, _ := os.ReadFile(sys.saveTo); code != 200 || string(data) != "the file's bytes" || !strings.Contains(out, `"saved":true`) {
		t.Errorf("saved: %d %s %q", code, out, data)
	}
	if strings.Join(sys.calls, ",") != "save as notes_1.txt" {
		t.Errorf("the dialog: %v", sys.calls)
	}
	// Cancelled: nothing written, nothing wrong
	os.Remove(sys.saveTo)
	sys.saveTo = ""
	if code, out := do(sh, "POST", "/app/save", `{"id": "`+id+`", "name": "a"}`, "X-Ona-Token", sh.token); code != 200 || !strings.Contains(out, `"saved":false`) {
		t.Errorf("cancelled: %d %s", code, out)
	}
}

func TestLaunchArgs(t *testing.T) {
	got := strings.Join(launchArgs([]string{"-Embedding", "-tray", "-data", `C:\x`, "/ToastActivated"}), " ")
	if got != `-tray -data C:\x` {
		t.Errorf("launchArgs: %q", got)
	}
}

// Where the web view doesn't follow redirects (Linux): the window's first
// request gets the page and the cookie at once, and only with the token
func TestSignIn(t *testing.T) {
	sh, _, _ := newShell(t)
	rec := httptest.NewRecorder()
	sh.signIn(rec, httptest.NewRequest("GET", "/?t="+sh.token, nil))
	res := rec.Result()
	if res.StatusCode != 200 || !strings.Contains(rec.Body.String(), "<html") || len(res.Cookies()) != 1 {
		t.Fatalf("signing in: %d, %d cookies, %.80q", res.StatusCode, len(res.Cookies()), rec.Body.String())
	}
	// The cookie opens the API
	req := httptest.NewRequest("GET", "/api/phone", nil)
	req.Header.Set("X-Ona", "1")
	req.AddCookie(res.Cookies()[0])
	rec = httptest.NewRecorder()
	sh.engine.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Errorf("the API with the cookie: %d", rec.Code)
	}
	// A wrong token: refused, no cookie
	rec = httptest.NewRecorder()
	sh.signIn(rec, httptest.NewRequest("GET", "/?t="+randomHex(32), nil))
	if rec.Code != 403 || len(rec.Result().Cookies()) != 0 {
		t.Errorf("a wrong token: %d, %d cookies", rec.Code, len(rec.Result().Cookies()))
	}
}

// The system's words reach the pages as data, never as markup
func TestSystemHead(t *testing.T) {
	head := systemHead(systemInfo{Name: "Linux", Kept: "</script><b>x</b>", Tray: false})
	if strings.Count(head, "</script>") != 1 || !strings.Contains(head, `"name":"Linux"`) || !strings.Contains(head, `"tray":false`) {
		t.Errorf("systemHead: %s", head)
	}
	s := thisSystem()
	if s.Name == "" || s.Unlock == "" || s.Kept == "" || s.Start == "" || s.SignIn == "" {
		t.Errorf("thisSystem leaves words out: %+v", s)
	}
}

// The page asks for write windows and says what they did, like its other
// calls; only with the new window
func TestWriteRoutes(t *testing.T) {
	sh, _, _ := newShell(t)
	page := []string{"Cookie", "ona=" + sh.token}
	if code, _ := do(sh, "POST", "/app/write", `{"what": "new"}`, page...); code != http.StatusNotFound {
		t.Errorf("without the new window: %d", code)
	}
	var asked []writing
	var said []wrote
	sh.write = func(w writing) error {
		asked = append(asked, w)
		if !w.valid() {
			return errors.New("what?")
		}
		return nil
	}
	sh.wrote = func(m wrote) error { said = append(said, m); return nil }
	id := strings.Repeat("ab", 32)
	if code, body := do(sh, "POST", "/app/write", `{"what": "reply", "id": "`+id+`"}`, page...); code != 200 || len(asked) != 1 || asked[0] != (writing{"reply", id}) {
		t.Errorf("a reply: %d %s %v", code, body, asked)
	}
	if code, body := do(sh, "POST", "/app/write", `{"what": "reply", "id": "x');"}`, page...); code != http.StatusBadRequest || !strings.Contains(body, "what?") {
		t.Errorf("not a message: %d %s", code, body)
	}
	if code, _ := do(sh, "POST", "/app/wrote", `{"window": 3, "did": "sent", "to": "ana@faro"}`, page...); code != 200 || len(said) != 1 || said[0] != (wrote{Window: 3, Did: "sent", To: "ana@faro"}) {
		t.Errorf("what it did: %d %v", code, said)
	}
	if code, _ := do(sh, "GET", "/app/write", "", page...); code != http.StatusForbidden {
		t.Errorf("a GET: %d", code)
	}
}

func TestWriting(t *testing.T) {
	id := strings.Repeat("ab", 32)
	for _, c := range []struct {
		w            writing
		valid        bool
		key, address string
	}{
		{writing{"new", ""}, true, "", "/write#new&w=7"},
		{writing{"reply", id}, true, "reply " + id, "/write#reply=" + id + "&w=7"},
		// Reply and Reply all are one answer
		{writing{"all", id}, true, "reply " + id, "/write#all=" + id + "&w=7"},
		{writing{"draft", "d1d1d1d1"}, true, "draft d1d1d1d1", "/write#draft=d1d1d1d1&w=7"},
		// To a person: their key
		{writing{"to", id}, true, "to " + id, "/write#to=" + id + "&w=7"}, {w: writing{"to", "ana@faro"}},
		{w: writing{"draft", ""}}, {w: writing{"reply", "d1d1d1d1"}}, {w: writing{"new", id}}, {w: writing{"", ""}}, {w: writing{"forward", id + "&w=1"}},
	} {
		if c.w.valid() != c.valid || c.valid && (c.w.key() != c.key || c.w.address(7) != c.address) {
			t.Errorf("%v: %v %q %q", c.w, c.w.valid(), c.w.key(), c.w.address(7))
		}
	}
}

// A write window closes once its page has kept the draft; at once if the
// page isn't there, or has stopped answering
func TestWriterCloses(t *testing.T) {
	var ws writers
	now := time.Now()
	n, _ := ws.add("")
	other, _ := ws.add("reply x")
	if ask, left := ws.closing(n, now); ask || left != 1 {
		t.Errorf("a page that never loaded: asked %v, %d left", ask, left)
	}
	if ws.said(wrote{Window: n, Did: "ready"}) != nil || len(ws.open) != 1 {
		t.Error("a closed window answered")
	}
	ws.said(wrote{Window: other, Did: "ready"})
	if ask, _ := ws.closing(other, now); !ask {
		t.Error("closed without asking its page")
	}
	// It's saving: however long it takes, it isn't cut off
	ws.said(wrote{Window: other, Did: "busy"})
	if ask, _ := ws.closing(other, now.Add(time.Minute)); !ask {
		t.Error("closed while its page was saving")
	}
	if ask, _ := ws.closing(other, now.Add(time.Minute+time.Second)); !ask {
		t.Error("closed on an impatient second click")
	}
	if ws.silent(other, now.Add(time.Minute+time.Second)) || !ws.silent(other, now.Add(time.Minute+closePatience)) {
		t.Error("given up on too soon, or never")
	}
	if ask, _ := ws.closing(other, now.Add(time.Minute+closePatience)); ask || len(ws.open) != 0 {
		t.Error("a page that stopped answering keeps its window")
	}
	// The draft it keeps is what it's found by
	n, _ = ws.add("reply x")
	ws.said(wrote{Window: n, Did: "saved", Draft: "d1d1d1d1"})
	if a, _ := ws.find("draft d1d1d1d1"); !a {
		t.Error("not found by its draft")
	}
	if a, _ := ws.find("reply x"); a {
		t.Error("still found by what it answered")
	}
	if a, _ := ws.find(""); a {
		t.Error("a new message found another's window")
	}
	ws.said(wrote{Window: n, Did: "close"})
	if ask, left := ws.closing(n, now); ask || left != 0 {
		t.Error("asked again once done")
	}
}
