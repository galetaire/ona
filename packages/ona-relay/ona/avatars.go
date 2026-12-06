package ona

// People's pictures: the pic= field of their address's record, an https
// address, so a picture is proven by the name the way the address is
// (DNSSEC). When the address ends in a sha256 (as Blossom servers name
// files, https://host/<sha256>, with or without an extension), the
// picture's bytes must match it, so nobody can swap it without changing the
// record.
//
// Ona learns a picture's address whenever it looks up a name for its key:
// checking a sender's name, sending, your own address. For the people you
// know whose record it hasn't read for a day, it reads it again at a
// refresh. The pictures themselves are fetched like custom emoji
// (emoji.go): by Ona, only for you and the people you know, as mail
// arrives, small and only PNG, GIF, WebP or JPEG. Without one, the page
// shows the name's first letter.

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const avatarsPerRefresh = 16

// avatarSeen: the picture a key's record gave when last read, in
// avatars.json (this device's own, like names-checked.json)
type avatarSeen struct {
	URL string `json:"url,omitempty"`
	At  int64  `json:"at"`
}

func (in *Inbox) avatarsPath() string { return filepath.Join(in.dataDir, "avatars.json") }

// loadAvatars reads avatars.json once. Callers hold mu.
func (in *Inbox) loadAvatars() {
	if in.avatars != nil {
		return
	}
	in.avatars = map[string]avatarSeen{}
	if data, err := os.ReadFile(in.avatarsPath()); err == nil {
		json.Unmarshal(data, &in.avatars)
	}
}

// notePicture keeps the picture a lookup gave for pubkey, if the record
// names that key. Callers hold mu.
func (in *Inbox) notePicture(pubkey string, res Resolution) {
	if !res.OK || res.PubKey != pubkey {
		return
	}
	in.loadAvatars()
	in.avatars[pubkey] = avatarSeen{URL: res.Picture, At: time.Now().Unix()}
	in.avatarsDirty = true
}

// noteLookup: notePicture, taking mu
func (in *Inbox) noteLookup(pubkey string, res Resolution) {
	in.mu.Lock()
	in.notePicture(pubkey, res)
	in.mu.Unlock()
}

// pictureHash: the sha256 an address ends with ("" if none)
func pictureHash(u string) string {
	if at := strings.IndexAny(u, "?#"); at >= 0 {
		u = u[:at]
	}
	last := u[strings.LastIndex(u, "/")+1:]
	if dot := strings.Index(last, "."); dot >= 0 {
		last = last[:dot]
	}
	last = strings.ToLower(last)
	if _, err := hex.DecodeString(last); err != nil || len(last) != 64 {
		return ""
	}
	return last
}

// checkAvatars reads again the records of the people you know (and yours)
// whose picture wasn't looked at for a day.
func (in *Inbox) checkAvatars(ctx context.Context, signer Signer) {
	me := signer.PublicKey()
	in.mu.Lock()
	in.loadAvatars()
	names := map[string]string{} // key -> its name, to look up
	for k := range in.pictureSenders(me) {
		name := in.state.Contacts[k]
		if k == me {
			name = in.state.Address
		}
		if name != "" && time.Since(time.Unix(in.avatars[k].At, 0)) > namingRetry && len(names) < avatarsPerRefresh {
			names[k] = name
		}
	}
	in.mu.Unlock()
	var wg sync.WaitGroup
	sem := make(chan struct{}, picturesAtOnce)
	for k, name := range names {
		wg.Add(1)
		go func(k, name string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			res := Resolve(ctx, in.lookup, name)
			if transientLookup(res.Code) {
				return // tried again at the next refresh
			}
			in.mu.Lock()
			defer in.mu.Unlock()
			if res.OK && res.PubKey == k {
				in.notePicture(k, res)
			} else {
				in.avatars[k] = avatarSeen{At: time.Now().Unix()} // no picture for this key
				in.avatarsDirty = true
			}
		}(k, name)
	}
	wg.Wait()
	in.saveAvatars()
}

// saveAvatars writes avatars.json if it changed.
func (in *Inbox) saveAvatars() {
	in.mu.Lock()
	if !in.avatarsDirty {
		in.mu.Unlock()
		return
	}
	data := map[string]avatarSeen{}
	for k, v := range in.avatars {
		data[k] = v
	}
	in.avatarsDirty = false
	in.mu.Unlock()
	if err := writeJSONFile(in.avatarsPath(), data); err != nil {
		log.Printf("Saving people's pictures: %v", err)
	}
}

// avatarURLs: the pictures of the people whose pictures show, by key.
// Callers hold mu.
func (in *Inbox) avatarURLs(senders map[string]bool) map[string]string {
	in.loadAvatars()
	out := map[string]string{}
	for k := range senders {
		if u := in.avatars[k].URL; u != "" {
			out[k] = u
		}
	}
	return out
}

// PictureUpload: your picture, kept where people can fetch it, and what to
// add to your record.
type PictureUpload struct {
	URL    string `json:"url"`
	Field  string `json:"field"`  // pic=<url>
	Record string `json:"record"` // where it goes: your address's record
}

// UploadPicture keeps your picture where your files go (this relay, or the
// Blossom servers an app uses), as it is: a picture anyone may see.
func (in *Inbox) UploadPicture(data []byte) (PictureUpload, error) {
	in.mu.Lock()
	signer, remote, servers := in.signer, in.uploadRemote, in.uploadTo
	in.mu.Unlock()
	if signer == nil {
		return PictureUpload{}, errors.New("connect Clau first")
	}
	if len(data) > maxPicture {
		return PictureUpload{}, fmt.Errorf("the picture is larger than %d KB", maxPicture>>10)
	}
	if pictureType(data) == "" {
		return PictureUpload{}, errors.New("that isn't a PNG, GIF, WebP or JPEG picture")
	}
	id := sha256Hex(data)
	var link string
	var err error
	if len(servers) == 0 {
		if link, err = in.publicFileURL(id); err != nil {
			return PictureUpload{}, err
		}
		servers = []string{strings.TrimSuffix(link, "/"+id)}
	}
	if remote {
		var problems []string
		for _, server := range servers {
			ctx, cancel := context.WithTimeout(context.Background(), fileFetchWait)
			link, err = UploadBlob(ctx, server, signer, data)
			cancel()
			if err == nil {
				break
			}
			problems = append(problems, err.Error())
		}
		if err != nil {
			return PictureUpload{}, errors.New(strings.Join(problems, "; "))
		}
	} else {
		if err := os.MkdirAll(in.filesDir("sent"), 0o700); err != nil {
			return PictureUpload{}, err
		}
		if err := writeFileAtomic(filepath.Join(in.filesDir("sent"), id), data); err != nil {
			return PictureUpload{}, err
		}
	}
	in.mu.Lock()
	record := ""
	if in.selfCheck != nil && in.selfCheck.OK {
		record = in.selfCheck.Owner
	}
	in.mu.Unlock()
	return PictureUpload{URL: link, Field: "pic=" + link, Record: record}, nil
}
