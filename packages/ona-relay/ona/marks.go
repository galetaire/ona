package ona

// Folders, as in email: Archive and Trash, plus read and starred. They're
// kept per message (by rumor id) in inbox.json, so every device that opens
// this inbox sees the same thing.
//
// Deleting for good ("Empty trash", or 30 days in Trash) removes the copy in
// this relay's store. Copies on other relays, such as nos.lol, can't be
// deleted (each gift wrap is signed by a one-time key, not by you), so the
// message keeps a "deleted" mark that hides them from then on.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

const (
	trashFor    = 30 * 24 * time.Hour
	expireEvery = time.Hour
)

type Mark struct {
	Folder  string `json:"folder,omitempty"` // "", "archive", "trash" or "deleted"
	At      int64  `json:"at,omitempty"`     // when it went to that folder
	Read    bool   `json:"read,omitempty"`
	Starred bool   `json:"starred,omitempty"`
	// Kept at the top of its folder's list
	Pinned bool `json:"pinned,omitempty"`
	// The folder inside Archive it's in, if any (folders.go)
	Box string `json:"box,omitempty"`
}

// MarkRequest changes the given messages; fields left out stay as they are.
type MarkRequest struct {
	IDs     []string `json:"ids"`
	Folder  *string  `json:"folder"` // "inbox" takes them out of Archive or Trash
	Read    *bool    `json:"read"`
	Starred *bool    `json:"starred"`
	Pinned  *bool    `json:"pinned"`
	// A folder inside Archive, or "" for Archive itself; it archives them
	Box *string `json:"box"`
}

func (in *Inbox) Mark(req MarkRequest) error {
	if len(req.IDs) == 0 {
		return errors.New("which messages? None were given")
	}
	if req.Folder != nil {
		switch *req.Folder {
		case "inbox", "archive", "trash":
		default:
			return fmt.Errorf(`"%s" isn't a folder: use inbox, archive or trash`, *req.Folder)
		}
	}
	box := ""
	if req.Box != nil {
		if req.Folder != nil && *req.Folder != "archive" {
			return errors.New("only archived mail goes in a folder")
		}
		archive := "archive"
		req.Folder, box = &archive, *req.Box
	}
	now := time.Now().Unix()
	in.mu.Lock()
	defer in.mu.Unlock()
	if _, ok := in.state.Folders[box]; box != "" && !ok {
		return errors.New("that folder isn't here any more")
	}
	changed := 0
	for _, id := range req.IDs {
		if _, ok := in.messages[id]; !ok {
			continue // deleted meanwhile, or never here
		}
		m := in.state.Marks[id]
		if req.Folder != nil {
			if *req.Folder == "inbox" {
				m.Folder, m.At = "", 0
			} else if m.Folder != *req.Folder {
				m.Folder, m.At = *req.Folder, now
			}
			m.Box = ""
			if m.Folder == "archive" {
				m.Box = box
			}
		}
		if req.Read != nil {
			m.Read = *req.Read
		}
		if req.Starred != nil {
			m.Starred = *req.Starred
		}
		if req.Pinned != nil {
			m.Pinned = *req.Pinned
		}
		if m == (Mark{}) {
			delete(in.state.Marks, id)
		} else {
			in.state.Marks[id] = m
		}
		changed++
	}
	if changed == 0 {
		return errors.New("those messages aren't here any more")
	}
	return in.saveState()
}

// EmptyTrash deletes everything in Trash for good, returning how many.
func (in *Inbox) EmptyTrash(ctx context.Context) (int, error) {
	return in.purgeTrash(ctx, time.Now())
}

// purgeTrash deletes for good what went to Trash before cutoff.
func (in *Inbox) purgeTrash(ctx context.Context, cutoff time.Time) (int, error) {
	in.mu.Lock()
	var wraps []nostr.Event
	var files []fileMeta
	n := 0
	for id, m := range in.state.Marks {
		if m.Folder != "trash" || m.At > cutoff.Unix() {
			continue
		}
		in.state.Marks[id] = Mark{Folder: "deleted", At: time.Now().Unix()}
		wraps = append(wraps, in.localWraps[id]...)
		wraps = append(wraps, in.dropReactions(id)...)
		if f := in.messages[id].file; f != nil {
			files = append(files, *f)
		}
		delete(in.localWraps, id)
		delete(in.messages, id)
		delete(in.state.Bcc, id)
		n++
	}
	var err error
	if n > 0 {
		err = in.saveState()
	}
	in.mu.Unlock()
	in.forgetFiles(files)
	for i := range wraps {
		if e := in.home.DeleteEvent(ctx, &wraps[i]); e != nil && err == nil {
			err = e
		}
	}
	return n, err
}

// expireTrash empties what has been in Trash for 30 days, at most hourly.
func (in *Inbox) expireTrash() {
	in.mu.Lock()
	due := time.Since(in.lastExpire) > expireEvery
	if due {
		in.lastExpire = time.Now()
	}
	in.mu.Unlock()
	if !due {
		return
	}
	go func() {
		if n, err := in.purgeTrash(context.Background(), time.Now().Add(-trashFor)); err != nil {
			log.Printf("Emptying old mail from Trash: %v", err)
		} else if n > 0 {
			log.Printf("Deleted %d message(s) that were in Trash for 30 days.", n)
		}
	}()
}
