package ona

// Attachments, as NIP-17 file messages (kind 15). Each file is encrypted
// with its own random AES-256-GCM key and kept on this relay, which serves
// the encrypted file publicly at its address (https://ona.<name>/<sha256>,
// as Blossom servers do). The key travels only inside the sealed message, so
// the relay, and anyone who finds the link, sees only noise.
//
// Files people send you are downloaded on demand, checked against their
// sha256, kept encrypted in <data>/files/cache and decrypted for the page.
// Keys are never written to disk in the clear: they live in the messages and
// drafts, which are encrypted, and in memory.

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

const (
	kindFileMessage = KindFileMessage
	// The largest file, as in most mail
	maxFileSize = 25 << 20
	// Most files in one message
	maxFiles      = 10
	fileFetchWait = 2 * time.Minute
	// A draft's attachments, with their keys (the draft is encrypted)
	tagDraftFile = "ona-file"
)

var (
	sha256RE = regexp.MustCompile(`^[0-9a-f]{64}$`)
	// A Blossom-style path: /<sha256>, maybe with an extension
	blobPathRE = regexp.MustCompile(`^/([0-9a-f]{64})(\.[A-Za-z0-9]{1,10})?$`)
)

// Attachment is what the page sees of a file: never its key or address.
type Attachment struct {
	ID   string `json:"id"` // the encrypted file's sha256
	Name string `json:"name,omitempty"`
	Type string `json:"type"`
	Size int64  `json:"size"`
}

// fileMeta is everything needed to fetch and open a file.
type fileMeta struct {
	Attachment
	URL   string
	Key   string // hex
	Nonce string // hex
	OX    string // the sha256 of the file before encryption
}

func (in *Inbox) filesDir(sub string) string { return filepath.Join(in.dataDir, "files", sub) }

// publicFileURL: where people download a file you send, at this relay's address.
func (in *Inbox) publicFileURL(id string) (string, error) { return fileURL(in.ownURL, id) }

// UploadToRelay: the files you send are uploaded to your relay with Blossom
// (blossom.go), signed by you, instead of written to its folder. For an app
// that isn't on the relay's machine.
func (in *Inbox) UploadToRelay() {
	in.mu.Lock()
	in.uploadRemote = true
	in.mu.Unlock()
}

// UploadTo: the files you send are uploaded with Blossom to the first of
// these servers that takes them (such as https://blossom.primal.net), for
// an app with no relay of its own. They're encrypted before they leave.
func (in *Inbox) UploadTo(servers ...string) {
	in.mu.Lock()
	in.uploadRemote, in.uploadTo = true, append([]string(nil), servers...)
	in.mu.Unlock()
}

// cleanType: a MIME type without parameters, or a safe default.
func cleanType(t string) string {
	mt, _, err := mime.ParseMediaType(t)
	if err != nil || !strings.Contains(mt, "/") || len(mt) > 100 {
		return "application/octet-stream"
	}
	return mt
}

func cleanName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == '/' || r == '\\' || r == 127 {
			return -1
		}
		return r
	}, name)
	if len(name) > 200 {
		name = name[:200]
	}
	return strings.TrimSpace(name)
}

func encryptFile(plain []byte) (blob []byte, key, nonce []byte, err error) {
	key, nonce = make([]byte, 32), make([]byte, 12)
	rand.Read(key)
	rand.Read(nonce)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, nil, err
	}
	return gcm.Seal(nil, nonce, plain, nil), key, nonce, nil
}

func decryptFile(blob []byte, keyHex, nonceHex string) ([]byte, error) {
	key, err1 := hex.DecodeString(keyHex)
	nonce, err2 := hex.DecodeString(nonceHex)
	if err1 != nil || err2 != nil || len(key) != 32 || len(nonce) < 12 || len(nonce) > 16 {
		return nil, errors.New("the file's key isn't valid")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCMWithNonceSize(block, len(nonce))
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, nonce, blob, nil)
	if err != nil {
		return nil, errors.New("the file doesn't open with its key: it was changed, or isn't this message's file")
	}
	return plain, nil
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Upload encrypts a file you're about to send and keeps it here, ready to
// be served. It returns the attachment to put in a draft or message.
func (in *Inbox) Upload(name, fileType string, data []byte) (Attachment, error) {
	in.mu.Lock()
	signer, remote, servers := in.signer, in.uploadRemote, in.uploadTo
	in.mu.Unlock()
	if signer == nil {
		return Attachment{}, errors.New("connect Clau first")
	}
	if len(data) == 0 {
		return Attachment{}, errors.New("the file is empty")
	}
	if len(data) > maxFileSize {
		return Attachment{}, fmt.Errorf("the file is larger than %d MB", maxFileSize>>20)
	}
	blob, key, nonce, err := encryptFile(data)
	if err != nil {
		return Attachment{}, err
	}
	id := sha256Hex(blob)
	var link string
	if len(servers) == 0 {
		if link, err = in.publicFileURL(id); err != nil {
			return Attachment{}, err
		}
		servers = []string{strings.TrimSuffix(link, "/"+id)}
	}
	if remote {
		var problems []string
		for _, server := range servers {
			ctx, cancel := context.WithTimeout(context.Background(), fileFetchWait)
			link, err = UploadBlob(ctx, server, signer, blob)
			cancel()
			if err == nil {
				break
			}
			problems = append(problems, err.Error())
		}
		if err != nil {
			return Attachment{}, errors.New(strings.Join(problems, "; "))
		}
	} else {
		if err := os.MkdirAll(in.filesDir("sent"), 0o700); err != nil {
			return Attachment{}, err
		}
		if err := writeFileAtomic(filepath.Join(in.filesDir("sent"), id), blob); err != nil {
			return Attachment{}, err
		}
	}
	meta := fileMeta{Attachment: Attachment{ID: id, Name: cleanName(name), Type: cleanType(fileType), Size: int64(len(data))},
		URL: link, Key: hex.EncodeToString(key), Nonce: hex.EncodeToString(nonce), OX: sha256Hex(data)}
	in.mu.Lock()
	in.uploads[id] = meta
	in.mu.Unlock()
	return meta.Attachment, nil
}

func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// uploadsFor: the files with these ids, uploaded or reopened from a draft.
func (in *Inbox) uploadsFor(ids []string) ([]fileMeta, error) {
	if len(ids) > maxFiles {
		return nil, fmt.Errorf("that's more than %d files: send them in a few messages", maxFiles)
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	var out []fileMeta
	for _, id := range ids {
		meta, ok := in.uploads[id]
		if !ok {
			return nil, errors.New("an attachment is missing (was Ona restarted before it was saved in a draft?): attach it again")
		}
		out = append(out, meta)
	}
	return out, nil
}

// fileTags: the kind 15 tags for a file (NIP-17), plus its name.
func fileTags(f fileMeta) nostr.Tags {
	tags := nostr.Tags{
		{"file-type", f.Type},
		{"encryption-algorithm", "aes-gcm"},
		{"decryption-key", f.Key},
		{"decryption-nonce", f.Nonce},
		{"x", f.ID},
		{"ox", f.OX},
		{"size", strconv.FormatInt(f.Size, 10)},
	}
	if f.Name != "" {
		tags = append(tags, nostr.Tag{"name", f.Name})
	}
	return tags
}

// fileFromTags reads a file message's tags (content is its address); ok is
// false if it can't be opened.
func fileFromTags(content string, tags nostr.Tags) (fileMeta, bool) {
	f := fileMeta{URL: strings.TrimSpace(content)}
	algo := ""
	for _, tag := range tags {
		if len(tag) < 2 {
			continue
		}
		switch tag[0] {
		case "file-type":
			f.Type = cleanType(tag[1])
		case "encryption-algorithm":
			algo = tag[1]
		case "decryption-key":
			f.Key = strings.ToLower(tag[1])
		case "decryption-nonce":
			f.Nonce = strings.ToLower(tag[1])
		case "x":
			f.ID = strings.ToLower(tag[1])
		case "ox":
			f.OX = strings.ToLower(tag[1])
		case "size":
			f.Size, _ = strconv.ParseInt(tag[1], 10, 64)
		case "name":
			f.Name = cleanName(tag[1])
		}
	}
	u, err := url.Parse(f.URL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || algo != "aes-gcm" || f.Key == "" || f.Nonce == "" {
		return fileMeta{}, false
	}
	if f.Type == "" {
		f.Type = "application/octet-stream"
	}
	if !sha256RE.MatchString(f.ID) {
		f.ID = "" // no hash to check against: still openable, as the key checks it
	}
	return f, true
}

// newFileRumor: a kind 15 message carrying f.
func newFileRumor(sender string, to []Recipient, f fileMeta, subject, replyTo string, at nostr.Timestamp) nostr.Event {
	rumor := NewRumor(sender, to, f.URL, subject, replyTo)
	rumor.Kind, rumor.CreatedAt = kindFileMessage, at
	rumor.Tags = append(rumor.Tags, fileTags(f)...)
	rumor.ID = rumor.GetID()
	return rumor
}

// OpenFile returns a message's file, decrypted: from this relay if it's
// here, else downloaded (and kept, encrypted) from where the sender put it.
func (in *Inbox) OpenFile(ctx context.Context, messageID string) (Attachment, []byte, error) {
	in.mu.Lock()
	m, ok := in.messages[messageID]
	me := ""
	if in.signer != nil {
		me = in.signer.PublicKey()
	}
	trusted := ok && (m.From == me || in.knownSenders(me)[m.From])
	in.mu.Unlock()
	if !ok || m.file == nil {
		return Attachment{}, nil, errors.New("that message has no file here")
	}
	f := *m.file
	blob, err := in.fileBlob(ctx, f, trusted)
	if err != nil {
		return Attachment{}, nil, err
	}
	plain, err := decryptFile(blob, f.Key, f.Nonce)
	if err != nil {
		return Attachment{}, nil, err
	}
	a := f.Attachment
	a.ID, a.Size = messageID, int64(len(plain))
	return a, plain, nil
}

// ForwardFile attaches a message's file to a new message: opened, then
// encrypted again with a new key and kept here, so it doesn't depend on the
// original sender's server.
func (in *Inbox) ForwardFile(ctx context.Context, messageID string) (Attachment, error) {
	a, data, err := in.OpenFile(ctx, messageID)
	if err != nil {
		return Attachment{}, err
	}
	return in.Upload(a.Name, a.Type, data)
}

func (in *Inbox) fileBlob(ctx context.Context, f fileMeta, trusted bool) ([]byte, error) {
	cacheName := f.ID
	if cacheName == "" {
		cacheName = sha256Hex([]byte(f.URL))
	}
	// Files sent from here (by you, or another owner of this relay), then the cache
	if f.ID != "" {
		if blob, err := os.ReadFile(filepath.Join(in.filesDir("sent"), f.ID)); err == nil {
			return blob, nil
		}
	}
	cached := filepath.Join(in.filesDir("cache"), cacheName)
	if blob, err := os.ReadFile(cached); err == nil {
		return blob, nil
	}
	blob, err := in.download(ctx, f.URL, trusted)
	if err != nil {
		return nil, err
	}
	if f.ID != "" && sha256Hex(blob) != f.ID {
		return nil, errors.New("the downloaded file isn't the one the message names (its sha256 differs)")
	}
	if err := os.MkdirAll(in.filesDir("cache"), 0o700); err == nil {
		writeFileAtomic(cached, blob)
	}
	return blob, nil
}

// errPrivateAddress: files from strangers aren't fetched from your own network.
var errPrivateAddress = errors.New("this file is on a private network address, and Ona fetches those only for people you know: accept the sender first")

// download fetches an encrypted file. For senders you don't know, addresses
// inside your network (your router, other apps) are refused, so a message
// can't make Ona call them.
func (in *Inbox) download(ctx context.Context, link string, trusted bool) ([]byte, error) {
	var allow func(net.IP) bool
	if !trusted {
		allow = publicIP
	}
	client := Net.httpClient(link, fileFetchWait, allow)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		if errors.Is(err, errPrivateAddress) {
			return nil, errPrivateAddress
		}
		return nil, fmt.Errorf("couldn't download the file: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("couldn't download the file: %s answered %s", req.URL.Host, res.Status)
	}
	// The encrypted file is a little larger than the file (the GCM tag)
	blob, err := io.ReadAll(io.LimitReader(res.Body, maxFileSize+1024+1))
	if err != nil {
		return nil, fmt.Errorf("couldn't download the file: %w", err)
	}
	if len(blob) > maxFileSize+1024 {
		return nil, fmt.Errorf("the file is larger than %d MB", maxFileSize>>20)
	}
	return blob, nil
}

func publicIP(ip net.IP) bool {
	return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast()) &&
		// Carrier-grade NAT (Tailscale and the like)
		!(ip.To4() != nil && ip.To4()[0] == 100 && ip.To4()[1]&0xc0 == 64)
}

// forgetFiles removes the cached copies of these messages' files (deleted for good).
func (in *Inbox) forgetFiles(files []fileMeta) {
	for _, f := range files {
		name := f.ID
		if name == "" {
			name = sha256Hex([]byte(f.URL))
		}
		os.Remove(filepath.Join(in.filesDir("cache"), name))
	}
}

// ServeBlob answers GET /<sha256> on the relay: the encrypted files sent from
// here, for the people they were sent to (as Blossom servers do).
func ServeBlob(dir string, w http.ResponseWriter, r *http.Request) bool {
	m := blobPathRE.FindStringSubmatch(r.URL.Path)
	if dir == "" || m == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return false
	}
	f, err := os.Open(filepath.Join(dir, m[1]))
	if err != nil {
		http.NotFound(w, r)
		return true
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return true
	}
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	h.Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", st.ModTime(), f)
	return true
}
