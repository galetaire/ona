package ona

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func testPNG(c color.Color) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for i := 0; i < 16; i++ {
		img.Set(i%4, i/4, c)
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

// People's pictures, from pic= in their records.
func TestAvatars(t *testing.T) {
	ctx := context.Background()
	red, blue, green := testPNG(color.RGBA{255, 0, 0, 255}), testPNG(color.RGBA{0, 0, 255, 255}), testPNG(color.RGBA{0, 255, 0, 255})
	files := map[string][]byte{"/" + sha256Hex(red) + ".png": red, "/" + sha256Hex(blue): blue, "/x/" + sha256Hex(red) + ".png": green, "/plain.png": green}
	var mu sync.Mutex
	asked := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked[r.URL.Path]++
		data, ok := files[r.URL.Path]
		mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(data)
	}))
	defer server.Close()
	times := func(path string) int {
		mu.Lock()
		defer mu.Unlock()
		return asked[path]
	}
	pictureNeedsTLS, pictureAllow = false, nil
	t.Cleanup(func() { pictureNeedsTLS, pictureAllow = true, publicIP })

	me, pal, liar := newKey(), newKey(), newKey()
	here := startOna(t, 0, me.pk)
	redURL, blueURL := server.URL+"/"+sha256Hex(red)+".png", server.URL+"/"+sha256Hex(blue)
	var rmu sync.Mutex
	records := map[string][]string{
		"_nostr.mine": {"v=nostr1;pk=" + me.pk + ";inbox=" + here.url + ";pic=" + server.URL + "/plain.png"},
		"_nostr.pal":  {"v=nostr1;pk=" + pal.pk + ";inbox=" + here.url + ";pic=" + redURL},
		// A picture that isn't the one its address names
		"_nostr.liar": {"v=nostr1;pk=" + liar.pk + ";inbox=" + here.url + ";pic=" + server.URL + "/x/" + sha256Hex(red) + ".png"},
	}
	lookup := func(ctx context.Context, owner string) (TXTAnswer, error) {
		rmu.Lock()
		l := mapLookup(records)
		rmu.Unlock()
		return l(ctx, owner)
	}
	in, err := NewInbox(t.TempDir(), lookup, here.home(), here.url)
	if err != nil {
		t.Fatal(err)
	}
	in.UseSigner(signerFor(t, me))
	if _, err := in.SetAddress(ctx, "mine"); err != nil {
		t.Fatal(err)
	}
	post := func(from key, address string) {
		t.Helper()
		rumor := withAddress(NewRumor(from.pk, []Recipient{{PubKey: me.pk}}, "hola", "hi", ""), address)
		wrap, err := SealAndWrap(ctx, signerFor(t, from), rumor, me.pk, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := connect(t, here.url, nil).publish(wrap); err != nil {
			t.Fatal(err)
		}
	}
	post(pal, "pal")
	post(liar, "liar")

	// Yours shows; strangers' pictures aren't fetched, though their names are checked
	s := waitRefresh(t, in, false)
	if s.Contacts[pal.pk] != "pal" || s.Contacts[liar.pk] != "liar" {
		t.Fatalf("names: %v", s.Contacts)
	}
	if s.Avatars[me.pk] != pictureID(server.URL+"/plain.png") || s.Picture != server.URL+"/plain.png" {
		t.Fatalf("your picture: %v %q", s.Avatars, s.Picture)
	}
	if len(s.Avatars) != 1 || times("/"+sha256Hex(red)+".png") != 0 {
		t.Fatalf("a stranger's picture: %v, fetched %v", s.Avatars, asked)
	}
	if !strings.Contains(string(mustJSON(t, s)), `"avatars"`) || strings.Contains(string(mustJSON(t, s)), redURL) {
		t.Fatal("the status gives a picture's address")
	}

	// Accepted: theirs is fetched and checked against its sha256
	in.Accept([]string{pal.pk, liar.pk}, true)
	s = waitRefresh(t, in, false)
	if s.Avatars[pal.pk] != pictureID(redURL) {
		t.Fatalf("pal's picture: %v", s.Avatars)
	}
	if _, ok := s.Avatars[liar.pk]; ok || times("/x/"+sha256Hex(red)+".png") != 1 {
		t.Fatalf("a picture that doesn't match its sha256: %v", s.Avatars)
	}

	// A changed record is read again a day later
	rmu.Lock()
	records["_nostr.pal"] = []string{"v=nostr1;pk=" + pal.pk + ";inbox=" + here.url + ";pic=" + blueURL}
	rmu.Unlock()
	if s := waitRefresh(t, in, false); s.Avatars[pal.pk] != pictureID(redURL) {
		t.Fatalf("read again too soon: %v", s.Avatars)
	}
	in.mu.Lock()
	in.avatars[pal.pk] = avatarSeen{URL: redURL, At: 1}
	in.mu.Unlock()
	if s := waitRefresh(t, in, false); s.Avatars[pal.pk] != pictureID(blueURL) {
		t.Fatalf("after a day: %v", s.Avatars)
	}
	// Kept in avatars.json
	if data, err := os.ReadFile(in.avatarsPath()); err != nil || !strings.Contains(string(data), blueURL) {
		t.Fatalf("avatars.json: %v %s", err, data)
	}

	// The address check fetches yours
	var step *CheckStep
	rep := in.Check(ctx)
	for i := range rep.Steps {
		if rep.Steps[i].Title == "Your picture" {
			step = &rep.Steps[i]
		}
	}
	if step == nil || step.Status != "ok" {
		t.Fatalf("the check's picture step: %+v", rep.Steps)
	}

	// Uploading yours: kept here, served by the relay, and the field to add
	up, err := in.UploadPicture(red)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(up.URL, "/"+sha256Hex(red)) || up.Field != ";pic="+up.URL || up.Record != "_nostr.mine" {
		t.Fatalf("upload: %+v", up)
	}
	// Put at a record's end, it gives the picture and keeps the rest
	before := "v=nostr1;pk=" + me.pk + ";inbox=wss://nos.lol"
	if r, ok := ParseRecord(before + up.Field); !ok || r.PubKey != me.pk || r.Picture != up.URL || len(r.Inbox) != 1 || r.Inbox[0] != "wss://nos.lol" {
		t.Errorf("the record with the picture: %v %+v", ok, r)
	}
	if kept, err := os.ReadFile(filepath.Join(in.filesDir("sent"), sha256Hex(red))); err != nil || !bytes.Equal(kept, red) {
		t.Fatalf("kept: %v", err)
	}
	if _, err := in.UploadPicture([]byte("<svg></svg>")); err == nil {
		t.Error("uploaded an svg")
	}
	if _, err := in.UploadPicture(append(red, make([]byte, maxPicture)...)); err == nil {
		t.Error("uploaded a picture that's too large")
	}
	req := httptest.NewRequest("POST", "/api/inbox/picture", bytes.NewReader(blue))
	req.Header.Set("X-Ona", "1")
	rec := httptest.NewRecorder()
	in.ServeAPI(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "pic=") {
		t.Fatalf("upload through the API: %d %s", rec.Code, rec.Body)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	rec := httptest.NewRecorder()
	writeJSON(rec, http.StatusOK, v)
	return rec.Body.Bytes()
}
