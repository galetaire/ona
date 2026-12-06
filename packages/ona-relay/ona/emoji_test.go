package ona

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/nbd-wtf/go-nostr"
)

// Custom emoji pictures: fetched by Ona, only for people you know, once,
// and only real pictures.
func TestCustomEmoji(t *testing.T) {
	ctx := context.Background()
	var pic bytes.Buffer
	png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	var mu sync.Mutex
	asked := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked[r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/ok.png":
			w.Header().Set("Content-Type", "text/html") // its bytes count, not this
			w.Write(pic.Bytes())
		case "/big.png":
			w.Write(append(pic.Bytes(), make([]byte, maxPicture)...))
		case "/x.svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	times := func(path string) int {
		mu.Lock()
		defer mu.Unlock()
		return asked[path]
	}
	// Plain http on localhost, for this test only
	pictureNeedsTLS, pictureAllow = false, nil
	t.Cleanup(func() { pictureNeedsTLS, pictureAllow = true, publicIP })

	me, pal := newKey(), newKey()
	here, theirs := startOna(t, 0, me.pk), startOna(t, 0, pal.pk)
	lookup := mapLookup(map[string][]string{
		"_nostr.mine": {"v=nostr1;pk=" + me.pk + ";inbox=" + here.url},
		"_nostr.pal":  {"v=nostr1;pk=" + pal.pk + ";inbox=" + theirs.url},
	})
	dir, cacheKey := t.TempDir(), bytes.Repeat([]byte{7}, 32)
	open := func() *Inbox {
		t.Helper()
		in, err := NewInbox(dir, lookup, here.home(), here.url)
		if err != nil {
			t.Fatal(err)
		}
		in.SetCache(cacheKey) // as on a phone: pictures kept, encrypted
		in.UseSigner(signerFor(t, me))
		if _, err := in.SetAddress(ctx, "mine"); err != nil {
			t.Fatal(err)
		}
		return in
	}
	in := open()
	post := func(rumor nostr.Event) nostr.Event {
		t.Helper()
		rumor.PubKey, rumor.CreatedAt = pal.pk, nostr.Now()
		rumor.Tags = append(rumor.Tags, nostr.Tag{"p", me.pk})
		rumor.ID = rumor.GetID()
		wrap, err := SealAndWrap(ctx, signerFor(t, pal), rumor, me.pk, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := connect(t, here.url, nil).publish(wrap); err != nil {
			t.Fatal(err)
		}
		return rumor
	}
	msg := post(nostr.Event{Kind: kindPrivateMessage, Content: "hola :ok: :big: :svg: :gone: :nope:", Tags: nostr.Tags{
		{"emoji", "ok", server.URL + "/ok.png"}, {"emoji", "big", server.URL + "/big.png"},
		{"emoji", "svg", server.URL + "/x.svg"}, {"emoji", "gone", server.URL + "/gone.png"},
		{"emoji", "bad name!", server.URL + "/ok.png"}, {"emoji", "js", "javascript:alert(1)"}}})

	// A stranger's: nothing fetched, nothing shown
	s := waitRefresh(t, in, false)
	if len(s.Messages) != 1 || s.Messages[0].Emoji != nil || times("/ok.png") != 0 {
		t.Fatalf("a stranger's custom emoji: %+v, fetched %v", s.Messages, asked)
	}
	if len(in.messages[msg.ID].emoji) != 4 {
		t.Fatalf("the emoji tags read: %v", in.messages[msg.ID].emoji)
	}

	// Accepted: fetched once, when the mail is refreshed, and only the real picture kept
	if err := in.Accept([]string{pal.pk}, true); err != nil {
		t.Fatal(err)
	}
	s = waitRefresh(t, in, false)
	id := pictureID(server.URL + "/ok.png")
	if got := s.Messages[0].Emoji; len(got) != 1 || got["ok"] != id {
		t.Fatalf("the pictures shown: %v", got)
	}
	if times("/ok.png") != 1 || times("/big.png") != 1 || times("/x.svg") != 1 || times("/gone.png") != 1 {
		t.Fatalf("fetched %v", asked)
	}
	waitRefresh(t, in, false)
	if times("/ok.png") != 1 || times("/big.png") != 1 || times("/gone.png") != 1 {
		t.Fatalf("fetched again: %v", asked)
	}

	// Through the API, only with the header; never the address itself
	get := func(path string, header bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		if header {
			req.Header.Set("X-Ona", "1")
		}
		rec := httptest.NewRecorder()
		in.ServeAPI(rec, req)
		return rec
	}
	if rec := get("/api/inbox/emoji/"+id, true); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" || !bytes.Equal(rec.Body.Bytes(), pic.Bytes()) {
		t.Fatalf("the picture: %d %v", rec.Code, rec.Header())
	}
	if rec := get("/api/inbox/emoji/"+id, false); rec.Code != http.StatusForbidden {
		t.Fatalf("without the header: %d", rec.Code)
	}
	if rec := get("/api/inbox/emoji/"+pictureID(server.URL+"/x.svg"), true); rec.Code != http.StatusNotFound {
		t.Fatalf("the svg: %d", rec.Code)
	}
	if rec := get("/api/inbox", true); strings.Contains(rec.Body.String(), server.URL) {
		t.Fatal("the status gives a picture's address")
	}

	// A reaction with it; joining it sends the same picture
	post(nostr.Event{Kind: kindReaction, Content: ":ok:", Tags: nostr.Tags{{"e", msg.ID}, {"emoji", "ok", server.URL + "/ok.png"}}})
	s = waitRefresh(t, in, false)
	if len(s.Reactions) != 1 || s.Reactions[0].Picture != id {
		t.Fatalf("a custom reaction: %+v", s.Reactions)
	}
	if _, err := in.React(ctx, ReactRequest{Target: msg.ID, Emoji: ":ok:", Picture: strings.Repeat("0", 64)}); err == nil {
		t.Error("reacted with a picture Ona doesn't have")
	}
	if _, err := in.NameContact(ctx, pal.pk, "pal"); err != nil {
		t.Fatal(err)
	}
	if _, err := in.React(ctx, ReactRequest{Target: msg.ID, Emoji: ":ok:", Picture: id}); err != nil {
		t.Fatal(err)
	}
	in.mu.Lock()
	var mine Reaction
	for _, r := range in.liveReactions(me.pk) {
		if r.From == me.pk {
			mine = r
		}
	}
	in.mu.Unlock()
	if mine.Image != server.URL+"/ok.png" {
		t.Fatalf("my reaction's picture: %+v", mine)
	}

	// Kept encrypted, and read from there after a restart
	sealed, err := os.ReadFile(in.picturePath(id))
	if err != nil || bytes.Contains(sealed, pic.Bytes()[:16]) {
		t.Fatalf("the kept picture: %v", err)
	}
	server.Close()
	if s := waitRefresh(t, open(), false); s.Messages[0].Emoji["ok"] != id {
		t.Fatalf("after a restart: %v", s.Messages[0].Emoji)
	}

	// Blocked: not shown
	in.Block([]string{pal.pk}, true)
	if s := in.Status(); s.Messages[0].Emoji != nil || s.Reactions[0].Picture != "" && s.Reactions[0].From == pal.pk {
		t.Fatalf("a blocked sender's pictures: %+v %+v", s.Messages[0].Emoji, s.Reactions)
	}

	// From public addresses only: never your network
	pictureAllow = publicIP
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(pic.Bytes()) }))
	defer local.Close()
	if _, err := downloadPicture(ctx, local.URL+"/ok.png"); err == nil {
		t.Error("fetched a picture from this machine")
	}
	pictureNeedsTLS = true
	if validPictureURL(local.URL+"/ok.png") || !validPictureURL("https://example.com/a.png") {
		t.Error("plain http allowed")
	}
}
