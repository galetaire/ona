package ona

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

func TestBlossomUpload(t *testing.T) {
	ctx := context.Background()
	me, stranger := newKey(), newKey()
	here := startOna(t, 0, me.pk)
	base := "http" + strings.TrimPrefix(here.url, "ws")
	blob := []byte("an encrypted file, as far as the relay knows")
	id := sha256Hex(blob)

	authFor := func(k key, edit func(*nostr.Event)) string {
		ev := nostr.Event{Kind: KindBlossomAuth, CreatedAt: nostr.Now(), Content: "Upload a file", Tags: nostr.Tags{
			{"t", "upload"}, {"x", id}, {"expiration", strconv.FormatInt(time.Now().Add(time.Minute).Unix(), 10)}}}
		if edit != nil {
			edit(&ev)
		}
		ev.Sign(k.sk)
		b, _ := json.Marshal(ev)
		return "Nostr " + base64.StdEncoding.EncodeToString(b)
	}
	put := func(method, auth string, body []byte, headers ...string) *http.Response {
		req, _ := http.NewRequest(method, base+"/upload", bytes.NewReader(body))
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res
	}
	// Signed, then changed
	var ev nostr.Event
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(authFor(me, nil), "Nostr "))
	json.Unmarshal(raw, &ev)
	ev.Content = "Upload another file"
	raw, _ = json.Marshal(ev)
	tampered := "Nostr " + base64.StdEncoding.EncodeToString(raw)
	for _, c := range []struct {
		name   string
		auth   string
		status int
	}{
		{"no authorization", "", http.StatusUnauthorized},
		{"a stranger", authFor(stranger, nil), http.StatusForbidden},
		{"another file", authFor(me, func(ev *nostr.Event) { ev.Tags[1][1] = strings.Repeat("0", 64) }), http.StatusForbidden},
		{"expired", authFor(me, func(ev *nostr.Event) { ev.Tags[2][1] = "1000" }), http.StatusUnauthorized},
		{"not an upload", authFor(me, func(ev *nostr.Event) { ev.Tags[0][1] = "delete" }), http.StatusUnauthorized},
		{"another kind", authFor(me, func(ev *nostr.Event) { ev.Kind = 1 }), http.StatusUnauthorized},
		{"from the future", authFor(me, func(ev *nostr.Event) { ev.CreatedAt = nostr.Now() + 3600 }), http.StatusUnauthorized},
		{"tampered", tampered, http.StatusUnauthorized},
	} {
		if res := put(http.MethodPut, c.auth, blob); res.StatusCode != c.status || res.Header.Get("X-Reason") == "" {
			t.Errorf("%s: %s (%q), want %d", c.name, res.Status, res.Header.Get("X-Reason"), c.status)
		}
	}
	if _, err := os.Stat(filepath.Join(here.dir, "files", "sent", id)); err == nil {
		t.Fatal("a refused upload was kept")
	}
	// The preflight (BUD-06)
	if res := put(http.MethodHead, authFor(me, nil), nil, "X-SHA-256", id, "X-Content-Length", "45"); res.StatusCode != http.StatusOK {
		t.Errorf("preflight: %s", res.Status)
	}
	if res := put(http.MethodHead, authFor(me, nil), nil, "X-SHA-256", id, "X-Content-Length", "999999999"); res.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("preflight of a huge file: %s", res.Status)
	}
	if res := put(http.MethodOptions, "", nil); res.StatusCode != http.StatusNoContent || !strings.Contains(res.Header.Get("Access-Control-Allow-Headers"), "Authorization") {
		t.Errorf("CORS preflight: %s %v", res.Status, res.Header)
	}

	// The owner uploads, and it's served
	link, err := UploadBlob(ctx, base, signerFor(t, me), blob)
	if err != nil {
		t.Fatal(err)
	}
	if link != base+"/"+id {
		t.Errorf("link %s", link)
	}
	res, err := http.Get(link)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !bytes.Equal(got, blob) {
		t.Errorf("served %q", got)
	}
	if _, err := UploadBlob(ctx, base, signerFor(t, stranger), blob); err == nil || !strings.Contains(err.Error(), "owner") {
		t.Errorf("a stranger's upload: %v", err)
	}

	// An inbox elsewhere (the phone) sends files this way
	in, err := NewInbox(t.TempDir(), mapLookup(nil, func(a *TXTAnswer) {}), here.home(), here.url)
	if err != nil {
		t.Fatal(err)
	}
	in.UseSigner(signerFor(t, me))
	in.UploadToRelay()
	plain := []byte("hola from the phone")
	a, err := in.Upload("note.txt", "text/plain", plain)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(filepath.Join(here.dir, "files", "sent", a.ID))
	if err != nil {
		t.Fatalf("the relay doesn't have the phone's file: %v", err)
	}
	in.mu.Lock()
	meta := in.uploads[a.ID]
	in.mu.Unlock()
	if opened, err := decryptFile(stored, meta.Key, meta.Nonce); err != nil || !bytes.Equal(opened, plain) {
		t.Errorf("the phone's file: %q, %v", opened, err)
	}
	if meta.URL != base+"/"+a.ID {
		t.Errorf("its address: %s", meta.URL)
	}
}
