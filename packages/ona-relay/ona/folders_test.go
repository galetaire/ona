package ona

import (
	"context"
	"net/http"
	"testing"

	"github.com/nbd-wtf/go-nostr"
)

// Folders inside Archive: made, renamed, filled, emptied by moving mail
// out, deleted (their mail stays in Archive), kept across a restart.
func TestFolders(t *testing.T) {
	ctx := context.Background()
	me, pal := newKey(), newKey()
	here := startOna(t, 0, me.pk)
	in, err := NewInbox(t.TempDir(), mapLookup(nil), here.home(), here.url)
	if err != nil {
		t.Fatal(err)
	}
	in.UseSigner(signerFor(t, me))
	post := func(at nostr.Timestamp) nostr.Event {
		rumor := NewRumor(pal.pk, []Recipient{{PubKey: me.pk}}, "hola", "bills", "")
		rumor.CreatedAt = at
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
	a, b := post(nostr.Now()-10), post(nostr.Now()-9)
	waitRefresh(t, in, false)

	bills, err := in.Folder(FolderRequest{Name: "  Bills   2026 "})
	if err != nil {
		t.Fatal(err)
	}
	if s := in.Status(); s.Folders[bills] != "Bills 2026" {
		t.Fatalf("made: %v", s.Folders)
	}
	for _, bad := range []FolderRequest{{Name: " "}, {Name: "bills 2026"}, {ID: "0000000000000000", Name: "Trips"}, {Name: string(make([]rune, 61))}} {
		if _, err := in.Folder(bad); err == nil {
			t.Errorf("made %+v", bad)
		}
	}
	trips, err := in.Folder(FolderRequest{Name: "Trips"})
	if err != nil {
		t.Fatal(err)
	}

	box := func(id string) *string { return &id }
	if err := in.Mark(MarkRequest{IDs: []string{a.ID, b.ID}, Box: box(bills)}); err != nil {
		t.Fatal(err)
	}
	if m := in.Status().Marks[a.ID]; m.Folder != "archive" || m.Box != bills {
		t.Fatalf("filed: %+v", m)
	}
	trash := "trash"
	if err := in.Mark(MarkRequest{IDs: []string{a.ID}, Folder: &trash, Box: box(bills)}); err == nil {
		t.Error("put a message in Trash and a folder at once")
	}
	if err := in.Mark(MarkRequest{IDs: []string{a.ID}, Box: box("0000000000000000")}); err == nil {
		t.Error("filed a message in a folder that isn't there")
	}
	// Archive itself, and out of Archive: no folder any more
	if err := in.Mark(MarkRequest{IDs: []string{a.ID}, Box: box("")}); err != nil {
		t.Fatal(err)
	}
	if m := in.Status().Marks[a.ID]; m.Folder != "archive" || m.Box != "" {
		t.Fatalf("to Archive itself: %+v", m)
	}
	if err := in.Mark(MarkRequest{IDs: []string{a.ID}, Box: box(trips)}); err != nil {
		t.Fatal(err)
	}
	if err := in.Mark(MarkRequest{IDs: []string{a.ID}, Folder: &trash}); err != nil {
		t.Fatal(err)
	}
	if m := in.Status().Marks[a.ID]; m.Folder != "trash" || m.Box != "" {
		t.Fatalf("to Trash: %+v", m)
	}

	if _, err := in.Folder(FolderRequest{ID: bills, Name: "Paid"}); err != nil {
		t.Fatal(err)
	}
	// Kept across a restart, and synced as entries
	again, err := NewInbox(in.dataDir, mapLookup(nil), here.home(), here.url)
	if err != nil {
		t.Fatal(err)
	}
	again.UseSigner(signerFor(t, me))
	s := waitRefresh(t, again, false)
	if s.Folders[bills] != "Paid" || s.Folders[trips] != "Trips" || s.Marks[b.ID].Box != bills {
		t.Fatalf("after a restart: %v %+v", s.Folders, s.Marks[b.ID])
	}

	// Deleting a folder keeps its mail in Archive
	if _, err := again.Folder(FolderRequest{ID: bills, Delete: true}); err != nil {
		t.Fatal(err)
	}
	if s := again.Status(); s.Folders[bills] != "" || s.Marks[b.ID].Folder != "archive" || s.Marks[b.ID].Box != "" {
		t.Fatalf("after deleting: %v %+v", s.Folders, s.Marks[b.ID])
	}

	// Through the API
	f := apiOf{again}
	xona := map[string]string{"X-Ona": "1"}
	code, out := f.do("POST", "/api/inbox/folders", `{"name": "Work"}`, xona)
	work, _ := out["folder"].(string)
	if code != http.StatusOK || out["folders"].(map[string]any)[work] != "Work" {
		t.Fatalf("make: %d %v", code, out)
	}
	if code, out := f.do("POST", "/api/inbox/marks", `{"ids": ["`+b.ID+`"], "box": "`+work+`"}`, xona); code != http.StatusOK ||
		out["marks"].(map[string]any)[b.ID].(map[string]any)["box"] != work {
		t.Fatalf("file: %d %v", code, out)
	}
	if code, _ := f.do("POST", "/api/inbox/folders", `{"name": "work"}`, xona); code != http.StatusBadRequest {
		t.Fatalf("a second Work: %d", code)
	}
}

// An archived message's folder syncs as its own entry, so an older Ona still
// reads the mark; a folder that's gone leaves the message in Archive.
func TestFoldersSync(t *testing.T) {
	id, other := sha256Hex([]byte("a")), sha256Hex([]byte("b"))
	box := "0123456789abcdef"
	flat := flatten(inboxState{Folders: map[string]string{box: "Bills"}, Marks: map[string]Mark{
		id: {Folder: "archive", At: 7, Box: box}, other: {Folder: "trash", At: 8, Box: box}}})
	if flat["m:"+id] != `["archive",7,0]` || flat["box:"+id] != `"`+box+`"` || flat["box:"+other] != "" {
		t.Fatalf("flattened: %v", flat)
	}
	s := unflatten(flat, nil)
	if s.Folders[box] != "Bills" || s.Marks[id].Box != box || s.Marks[other].Box != "" || len(s.Extra) != 0 {
		t.Fatalf("round trip: %v %v extra %v", s.Folders, s.Marks, s.Extra)
	}
	delete(flat, "folder:"+box)
	if s := unflatten(flat, nil); s.Marks[id].Box != "" || s.Marks[id].Folder != "archive" {
		t.Fatalf("folder gone: %+v", s.Marks[id])
	}
}
