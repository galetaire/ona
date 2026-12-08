package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"

	"github.com/galetaire/ona/packages/ona-relay/ona"
	"github.com/galetaire/ona/packages/ona-relay/relay"
)

// Signing in on the Umbrel with your secret key instead of Clau: it's kept
// in key.json, used again after a restart, and forgotten when you sign out.
func TestSignInWithSecretKey(t *testing.T) {
	f := newAdmin(t, true)
	dir := t.TempDir()
	noNames := func(context.Context, string) (ona.TXTAnswer, error) {
		return ona.TXTAnswer{}, errors.New("no names here")
	}
	rules := relay.NewRules(nil, 0)
	inbox, err := ona.NewInbox(dir, noNames, relay.Home{Store: relay.NewMemoryStore(), Relay: relay.Build("", rules, nil), Rules: rules}, "")
	if err != nil {
		t.Fatal(err)
	}
	f.admin.inbox, f.admin.dataDir = inbox, dir
	sk := nostr.GeneratePrivateKey()
	pk, _ := nostr.GetPublicKey(sk)
	nsec, _ := nip19.EncodePrivateKey(sk)
	npub, _ := nip19.EncodePublicKey(pk)
	xOna := map[string]string{"X-Ona": "1"}
	signing := func() string {
		t.Helper()
		code, out := f.do("GET", "/api/inbox/signing", "", nil)
		if code != http.StatusOK {
			t.Fatalf("signing: %d %v", code, out)
		}
		return out["with"].(string)
	}

	if code, _ := f.do("POST", "/api/inbox/key", `{"nsec":"`+nsec+`"}`, nil); code != http.StatusForbidden {
		t.Fatalf("without X-Ona: %d", code)
	}
	for value, want := range map[string]string{npub: "public key", "nsec1abc": "valid nsec", "": "paste your secret key"} {
		code, out := f.do("POST", "/api/inbox/key", `{"nsec":"`+value+`"}`, xOna)
		if code != http.StatusBadRequest || !strings.Contains(out["error"].(string), want) {
			t.Fatalf("%q: %d %v", value, code, out)
		}
	}
	if signing() != "" {
		t.Fatal("signed in before using a key")
	}

	// A Clau session from before: using the key replaces it
	os.WriteFile(dir+"/signer.json", []byte(`{}`), 0o600)
	code, out := f.do("POST", "/api/inbox/key", `{"nsec":"`+nsec+`"}`, xOna)
	if code != http.StatusOK || out["connected"] != true || out["pubkey"] != pk {
		t.Fatalf("using the key: %d %v", code, out)
	}
	if raw, _ := json.Marshal(out); strings.Contains(string(raw), nsec) || strings.Contains(string(raw), sk) {
		t.Fatal("the answer repeats the secret key")
	}
	if signing() != "key" {
		t.Fatalf("signing with %q", signing())
	}
	if _, err := os.Stat(dir + "/signer.json"); !os.IsNotExist(err) {
		t.Fatalf("Clau's old session is still kept: %v", err)
	}
	info, err := os.Stat(keyPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("key.json is %v, not readable only by Ona", info.Mode().Perm())
	}

	// After a restart, the same key
	again, err := loadKey(dir)
	if err != nil || again == nil || again.PublicKey() != pk {
		t.Fatalf("after a restart: %v %v", again, err)
	}

	// Signing out forgets it
	if code, _ := f.do("POST", "/api/inbox/disconnect", `{}`, nil); code != http.StatusForbidden {
		t.Fatalf("signing out without X-Ona: %d", code)
	}
	code, out = f.do("POST", "/api/inbox/disconnect", `{}`, xOna)
	if code != http.StatusOK || out["connected"] == true {
		t.Fatalf("signing out: %d %v", code, out)
	}
	if _, err := os.Stat(keyPath(dir)); !os.IsNotExist(err) {
		t.Fatalf("key.json is still there: %v", err)
	}
	if s, err := loadKey(dir); s != nil || err != nil {
		t.Fatalf("after signing out, a restart finds %v %v", s, err)
	}
	if signing() != "" {
		t.Fatalf("still signing with %q", signing())
	}
}
