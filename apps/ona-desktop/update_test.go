package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	onarelease "github.com/galetaire/ona/apps/ona-desktop/internal/release"
)

// A stand-in for GitHub's releases: one release for this system (and the
// Umbrel's, a draft, and the other system's, which Ona leaves alone),
// signed with a test key.
func fakeReleases(t *testing.T, ver string, installer []byte, tamper bool) (*httptest.Server, string) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	sum := sha256.Sum256(installer)
	m := onarelease.Manifest{Version: ver, Installer: thisRelease.Installer(ver), SHA256: hex.EncodeToString(sum[:]), Size: int64(len(installer))}
	manifest, sig, err := thisRelease.Sign(m, base64.StdEncoding.EncodeToString(priv.Seed()))
	if err != nil {
		t.Fatal(err)
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asset := func(name string) map[string]string {
			return map[string]string{"name": name, "browser_download_url": srv.URL + "/dl/" + name}
		}
		switch r.URL.Path {
		case "/releases":
			json.NewEncoder(w).Encode([]map[string]any{
				{"tag_name": "v0.2.60", "html_url": "u", "assets": []any{}},
				{"tag_name": thisRelease.TagPrefix + "9.9.9", "draft": true, "assets": []any{}},
				{"tag_name": otherRelease.TagPrefix + "99.0.0", "html_url": "u", "assets": []any{}},
				{"tag_name": thisRelease.TagPrefix + ver, "html_url": srv.URL + "/page", "assets": []any{
					asset(thisRelease.ManifestName), asset(thisRelease.SignatureName), asset(m.Installer)}},
			})
		case "/dl/" + thisRelease.ManifestName:
			w.Write(manifest)
		case "/dl/" + thisRelease.SignatureName:
			w.Write(sig)
		case "/dl/" + m.Installer:
			if tamper {
				w.Write(append([]byte{}, append(installer[:len(installer)-1], 'X')...))
				return
			}
			w.Write(installer)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, base64.StdEncoding.EncodeToString(pub)
}

func TestUpdates(t *testing.T) {
	installer := []byte("an installer's bytes")
	srv, key := fakeReleases(t, "0.1.1", installer, false)
	var ran string
	u := newUpdater(func(path string) error { ran = path; return nil })
	u.api, u.key, u.current = srv.URL+"/releases", key, "0.1.0"
	ctx := context.Background()

	st := u.check(ctx)
	if !st.Available || st.Latest != "0.1.1" || st.Error != "" || st.Notes != srv.URL+"/page" {
		t.Fatalf("check: %+v", st)
	}
	if err := u.install(ctx); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(ran); string(data) != string(installer) || !strings.HasSuffix(ran, thisRelease.Installer("0.1.1")) {
		t.Errorf("ran %q", ran)
	}
	// The next start clears it, and only its own folders
	tmp := t.TempDir()
	os.MkdirAll(filepath.Join(tmp, updateDirPrefix+"123"), 0o700)
	os.WriteFile(filepath.Join(tmp, updateDirPrefix+"123", thisRelease.Installer("0.1.1")), installer, 0o600)
	os.WriteFile(filepath.Join(tmp, "other.txt"), nil, 0o600)
	removeOldInstallers(tmp)
	if left, _ := os.ReadDir(tmp); len(left) != 1 || left[0].Name() != "other.txt" {
		t.Errorf("left %v", left)
	}
	os.RemoveAll(filepath.Dir(ran))

	// Up to date: nothing to install
	u.current = "0.1.1"
	if st := u.check(ctx); st.Available || st.Error != "" {
		t.Errorf("up to date: %+v", st)
	}
	if err := u.install(ctx); err == nil {
		t.Error("installed with nothing newer")
	}

	// Another key: the release isn't believed
	u.current, u.key = "0.1.0", onarelease.PublicKey
	if st := u.check(ctx); st.Available || !strings.Contains(st.Error, "signature") {
		t.Errorf("another key: %+v", st)
	}
}

func TestUpdateTampered(t *testing.T) {
	srv, key := fakeReleases(t, "0.1.1", []byte("an installer's bytes"), true)
	ran := false
	u := newUpdater(func(string) error { ran = true; return nil })
	u.api, u.key, u.current = srv.URL+"/releases", key, "0.1.0"
	if st := u.check(context.Background()); !st.Available {
		t.Fatalf("check: %+v", st)
	}
	if err := u.install(context.Background()); err == nil || ran {
		t.Errorf("a changed installer: %v, ran %v", err, ran)
	}
}

func TestUpdateRoute(t *testing.T) {
	sh, _, _ := newShell(t)
	// Offline: no updates, said plainly
	code, out := do(sh, "POST", "/app/update", `{"check": true}`, "X-Ona-Token", sh.token)
	if code != 200 || !strings.Contains(out, `"current":"`+version+`"`) || !strings.Contains(out, "offline") {
		t.Errorf("offline: %d %s", code, out)
	}
	srv, key := fakeReleases(t, "9.0.0", []byte("x"), false)
	sh.updates = newUpdater(func(string) error { return nil })
	sh.updates.api, sh.updates.key = srv.URL+"/releases", key
	code, out = do(sh, "POST", "/app/update", `{"check": true}`, "X-Ona-Token", sh.token)
	if code != 200 || !strings.Contains(out, `"latest":"9.0.0"`) || !strings.Contains(out, `"available":true`) {
		t.Errorf("check: %d %s", code, out)
	}
	if code, _ := do(sh, "POST", "/app/update", `{"install": true}`); followsRedirects && code != http.StatusForbidden {
		t.Errorf("without the token: %d", code)
	}
}
