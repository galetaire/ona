package ona

// Your own folders, inside Archive: an archived message can sit in Archive
// itself or in one of them. They're part of the state your devices share:
// "folder:<id>" is a folder's name, and "box:<message id>" the folder an
// archived message is in, kept apart from its marks so that an older Ona
// still sees the message as archived.

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	maxFolders    = 200
	maxFolderName = 60
)

var folderIDRE = regexp.MustCompile(`^[0-9a-f]{16}$`)

// FolderRequest makes a folder (no id), renames one, or deletes it; what was
// in a deleted folder stays in Archive.
type FolderRequest struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Delete bool   `json:"delete"`
}

// Folder makes, renames or deletes a folder, returning its id.
func (in *Inbox) Folder(req FolderRequest) (string, error) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if req.ID != "" {
		if _, ok := in.state.Folders[req.ID]; !ok {
			return "", errors.New("that folder isn't here any more")
		}
	}
	if req.Delete {
		if req.ID == "" {
			return "", errors.New("which folder? None was given")
		}
		delete(in.state.Folders, req.ID)
		for id, m := range in.state.Marks {
			if m.Box == req.ID {
				m.Box = ""
				in.state.Marks[id] = m
			}
		}
		return req.ID, in.saveState()
	}
	name := strings.Join(strings.Fields(req.Name), " ")
	switch {
	case name == "":
		return "", errors.New("give the folder a name")
	case utf8.RuneCountInString(name) > maxFolderName:
		return "", fmt.Errorf("that name is too long: at most %d characters", maxFolderName)
	}
	for id, other := range in.state.Folders {
		if id != req.ID && strings.EqualFold(other, name) {
			return "", fmt.Errorf("there's already a folder called %s", other)
		}
	}
	id := req.ID
	if id == "" {
		if len(in.state.Folders) >= maxFolders {
			return "", fmt.Errorf("that's %d folders already, the most Ona keeps", maxFolders)
		}
		b := make([]byte, 8)
		rand.Read(b)
		id = hex.EncodeToString(b)
	}
	in.state.Folders[id] = name
	return id, in.saveState()
}
