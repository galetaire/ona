package ona

// Custom emoji (NIP-30): ":name:" in a message or a reaction, with an
// ["emoji", name, url] tag giving its picture. Ona fetches the pictures
// itself (on the Umbrel, the relay; on a phone, the engine), never the page,
// and so that fetching tells their hosts as little as possible:
//
//   - only from people you know (you, people you've written to or accepted),
//     never for Requests, Unverified or blocked senders: a picture can't be
//     used to learn that a stranger's mail arrived;
//   - when the mail arrives (each refresh), not when you read it, so the
//     host doesn't learn when you read;
//   - only from public addresses, over https, at most 256 KB, and only
//     PNG, GIF, WebP or JPEG, by their bytes (never SVG, which can hold
//     scripts);
//   - kept in memory, and on disk only in the encrypted cache of an app
//     that has one (cache.go), like the opened mail.
//
// The page gets a picture by its id (the sha256 of its address), once it's
// here; until then the ":name:" shows as text.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

const (
	maxPicture      = 256 << 10
	maxPictures     = 32 << 20 // in memory, for every picture
	maxEmojiTags    = 64       // per message
	pictureWait     = 15 * time.Second
	pictureRetry    = time.Hour
	picturesAtOnce  = 4
	picturesPerTurn = 64
)

// Replaceable in tests, which serve pictures over plain http on localhost
var (
	pictureAllow    = publicIP
	pictureNeedsTLS = true
)

var emojiNameRE = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type picture struct {
	url  string
	typ  string
	data []byte
}

// pictureID: how the page names a picture
func pictureID(url string) string { return sha256Hex([]byte(url)) }

// validPictureURL: an https address (http too in tests), short enough
func validPictureURL(u string) bool {
	if len(u) > 2048 || strings.ContainsAny(u, " \t\r\n") {
		return false
	}
	return strings.HasPrefix(u, "https://") || (!pictureNeedsTLS && strings.HasPrefix(u, "http://"))
}

// emojiTags: a rumor's custom emoji, name -> picture address
func emojiTags(tags nostr.Tags) map[string]string {
	var out map[string]string
	for _, tag := range tags {
		if len(tag) < 3 || tag[0] != "emoji" || !emojiNameRE.MatchString(tag[1]) || !validPictureURL(tag[2]) {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		if len(out) < maxEmojiTags {
			out[tag[1]] = tag[2]
		}
	}
	return out
}

// pictureType: what the bytes are, if they're a picture Ona shows
func pictureType(data []byte) string {
	switch t := http.DetectContentType(data); t {
	case "image/png", "image/gif", "image/webp", "image/jpeg":
		return t
	}
	return ""
}

// pictureSenders: the senders whose pictures Ona fetches. Callers hold mu.
func (in *Inbox) pictureSenders(me string) map[string]bool {
	ok := in.knownSenders(me)
	ok[me] = true
	return ok
}

// wantedPictures: the pictures Ona should have and hasn't, id -> address.
// Callers hold mu.
func (in *Inbox) wantedPictures(me string) map[string]string {
	senders := in.pictureSenders(me)
	want := map[string]string{}
	add := func(u string) {
		id := pictureID(u)
		if _, have := in.pictures[id]; !have && time.Since(in.pictureTried[id]) > pictureRetry && len(want) < picturesPerTurn {
			want[id] = u
		}
	}
	for id, m := range in.messages {
		if senders[m.From] && in.state.Marks[id].Folder != "deleted" {
			for _, u := range m.emoji {
				add(u)
			}
		}
	}
	for _, r := range in.liveReactions(me) {
		if r.Image != "" && senders[r.From] {
			add(r.Image)
		}
	}
	for _, u := range in.avatarURLs(senders) {
		add(u)
	}
	return want
}

// fetchPictures gets the custom emoji pictures that are missing: from the
// encrypted cache if there's one, else from their hosts.
func (in *Inbox) fetchPictures(ctx context.Context, signer Signer) {
	in.mu.Lock()
	if in.signer != signer {
		in.mu.Unlock()
		return
	}
	want := in.wantedPictures(signer.PublicKey())
	key := in.cacheKey
	in.mu.Unlock()
	if len(want) == 0 {
		return
	}
	jobs := make(chan string)
	var wg sync.WaitGroup
	for i := 0; i < picturesAtOnce; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for id := range jobs {
				u := want[id]
				p, fromCache, err := in.loadPicture(ctx, key, id, u)
				in.mu.Lock()
				if in.signer != signer {
					in.mu.Unlock()
					continue
				}
				if err != nil {
					in.pictureTried[id] = time.Now()
					in.mu.Unlock()
					log.Printf("A picture (%s): %v", u, err)
					continue
				}
				if in.pictureBytes+len(p.data) > maxPictures {
					in.pictureTried[id] = time.Now()
					in.mu.Unlock()
					continue
				}
				in.pictures[id], in.pictureBytes = p, in.pictureBytes+len(p.data)
				in.mu.Unlock()
				if key != nil && !fromCache {
					in.savePicture(key, id, p)
				}
			}
		}()
	}
	for id := range want {
		jobs <- id
	}
	close(jobs)
	wg.Wait()
}

func (in *Inbox) picturePath(id string) string {
	return filepath.Join(in.dataDir, "emoji", id+".bin")
}

// loadPicture: from the encrypted cache, else downloaded
func (in *Inbox) loadPicture(ctx context.Context, key []byte, id, u string) (picture, bool, error) {
	if key != nil {
		if sealed, err := os.ReadFile(in.picturePath(id)); err == nil {
			if data, err := openWith(key, sealed); err == nil {
				if t := pictureType(data); t != "" {
					return picture{url: u, typ: t, data: data}, true, nil
				}
			}
		}
	}
	data, err := downloadPicture(ctx, u)
	if err != nil {
		return picture{}, false, err
	}
	return picture{url: u, typ: pictureType(data), data: data}, false, nil
}

func (in *Inbox) savePicture(key []byte, id string, p picture) {
	sealed, err := sealWith(key, p.data)
	if err == nil {
		err = os.MkdirAll(filepath.Join(in.dataDir, "emoji"), 0o700)
	}
	if err == nil {
		err = writeFileAtomic(in.picturePath(id), sealed)
	}
	if err != nil {
		log.Printf("Keeping a custom emoji's picture: %v", err)
	}
}

func downloadPicture(ctx context.Context, u string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, pictureWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	res, err := Net.httpClient(u, pictureWait, pictureAllow).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %s", req.URL.Host, res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxPicture+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxPicture {
		return nil, fmt.Errorf("it's larger than %d KB", maxPicture>>10)
	}
	if pictureType(data) == "" {
		return nil, errors.New("it isn't a PNG, GIF, WebP or JPEG picture")
	}
	if h := pictureHash(u); h != "" && sha256Hex(data) != h {
		return nil, errors.New("it doesn't match the sha256 its address ends with")
	}
	return data, nil
}

// readyPictures: name -> picture id, for the pictures Ona has, of a
// sender whose pictures it shows. Callers hold mu.
func (in *Inbox) readyPictures(emoji map[string]string, from string, senders map[string]bool) map[string]string {
	if !senders[from] {
		return nil
	}
	var out map[string]string
	for name, u := range emoji {
		id := pictureID(u)
		if _, ok := in.pictures[id]; ok {
			if out == nil {
				out = map[string]string{}
			}
			out[name] = id
		}
	}
	return out
}

// Picture: a custom emoji's picture by its id, if Ona has it.
func (in *Inbox) Picture(id string) (data []byte, typ string, ok bool) {
	in.mu.Lock()
	defer in.mu.Unlock()
	p, ok := in.pictures[id]
	return p.data, p.typ, ok
}

// pictureURL: the address of a picture Ona has, by its id ("" if none).
// Callers hold mu.
func (in *Inbox) pictureURL(id string) string {
	return in.pictures[id].url
}
