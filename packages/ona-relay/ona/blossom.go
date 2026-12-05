package ona

// Uploads to your relay, as Blossom (BUD-02) does: an app that isn't on the
// relay's machine, such as Ona on your phone, puts the encrypted files you
// send with PUT /upload, authorized by a kind 24242 event signed by an owner
// key. They join the files sent from the Umbrel, served at /<sha256>.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

const (
	KindBlossomAuth = 24242
	uploadPath      = "/upload"
	// How long an upload's authorization lasts, and the clock skew allowed
	uploadAuthLife = 5 * time.Minute
	clockSkew      = time.Minute
	// An encrypted file is a little larger than the file (the GCM tag)
	maxBlobSize = maxFileSize + 1024
)

// blobDescriptor is Blossom's answer to an upload.
type blobDescriptor struct {
	URL      string `json:"url"`
	SHA256   string `json:"sha256"`
	Size     int64  `json:"size"`
	Type     string `json:"type"`
	Uploaded int64  `json:"uploaded"`
}

// fileURL: where a file is served, at the relay whose address is relayURL.
func fileURL(relayURL, id string) (string, error) {
	u, err := url.Parse(relayURL)
	if relayURL == "" || err != nil || u.Host == "" {
		return "", errors.New("set this relay's public address in Settings first: people download the files you send from there")
	}
	scheme := "https"
	if u.Scheme == "ws" {
		scheme = "http"
	}
	return scheme + "://" + u.Host + "/" + id, nil
}

// checkUploadAuth: is header (Authorization) a Blossom upload authorization
// for a file with this sha256 ("" = not known yet), signed by an owner?
func checkUploadAuth(header, sha string, isOwner func(string) bool) (int, error) {
	raw, ok := strings.CutPrefix(header, "Nostr ")
	if !ok {
		return http.StatusUnauthorized, errors.New("sign the upload: an Authorization header with a kind 24242 event (Blossom) is needed")
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil {
		if data, err = base64.RawURLEncoding.DecodeString(strings.TrimRight(strings.TrimSpace(raw), "=")); err != nil {
			return http.StatusUnauthorized, errors.New("the authorization isn't base64")
		}
	}
	var ev nostr.Event
	if err := json.Unmarshal(data, &ev); err != nil {
		return http.StatusUnauthorized, errors.New("the authorization isn't a Nostr event")
	}
	if ev.Kind != KindBlossomAuth {
		return http.StatusUnauthorized, fmt.Errorf("the authorization is kind %d, not %d", ev.Kind, KindBlossomAuth)
	}
	if ok, err := ev.CheckSignature(); !ok || err != nil {
		return http.StatusUnauthorized, errors.New("the authorization's signature is wrong")
	}
	now := time.Now()
	if ev.CreatedAt.Time().After(now.Add(clockSkew)) {
		return http.StatusUnauthorized, errors.New("the authorization is from the future")
	}
	exp := ev.Tags.GetFirst([]string{"expiration", ""})
	at, err := strconv.ParseInt(func() string {
		if exp == nil {
			return ""
		}
		return (*exp)[1]
	}(), 10, 64)
	if err != nil || time.Unix(at, 0).Before(now) {
		return http.StatusUnauthorized, errors.New("the authorization has expired (or has no expiration)")
	}
	if verb := ev.Tags.GetFirst([]string{"t", ""}); verb == nil || (*verb)[1] != "upload" {
		return http.StatusUnauthorized, errors.New("the authorization isn't for an upload")
	}
	if !isOwner(ev.PubKey) {
		return http.StatusForbidden, errors.New("only this relay's owner can upload here")
	}
	if sha != "" {
		match := false
		for _, tag := range ev.Tags {
			if len(tag) >= 2 && tag[0] == "x" && tag[1] == sha {
				match = true
			}
		}
		if !match {
			return http.StatusForbidden, errors.New("the authorization is for another file (its x tag)")
		}
	}
	return http.StatusOK, nil
}

func uploadRefused(w http.ResponseWriter, status int, err error) bool {
	w.Header().Set("X-Reason", err.Error())
	http.Error(w, err.Error(), status)
	return true
}

// ServeUpload answers Blossom's PUT /upload on the relay (and its HEAD
// /upload preflight, BUD-06): files for dir, from an owner (isOwner), served
// at relayURL.
func ServeUpload(dir, relayURL string, isOwner func(string) bool, w http.ResponseWriter, r *http.Request) bool {
	if dir == "" || r.URL.Path != uploadPath {
		return false
	}
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	switch r.Method {
	case http.MethodOptions:
		h.Set("Access-Control-Allow-Methods", "PUT, HEAD")
		h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Content-Length, X-SHA-256, X-Content-Length, X-Content-Type")
		h.Set("Access-Control-Max-Age", "86400")
		w.WriteHeader(http.StatusNoContent)
		return true
	case http.MethodHead:
		sha := strings.ToLower(r.Header.Get("X-SHA-256"))
		if sha != "" && !sha256RE.MatchString(sha) {
			return uploadRefused(w, http.StatusBadRequest, errors.New("X-SHA-256 isn't a sha256"))
		}
		if n, err := strconv.ParseInt(r.Header.Get("X-Content-Length"), 10, 64); err == nil && n > maxBlobSize {
			return uploadRefused(w, http.StatusRequestEntityTooLarge, fmt.Errorf("files are at most %d MB", maxFileSize>>20))
		}
		if status, err := checkUploadAuth(r.Header.Get("Authorization"), sha, isOwner); err != nil {
			return uploadRefused(w, status, err)
		}
		w.WriteHeader(http.StatusOK)
		return true
	case http.MethodPut:
	default:
		h.Set("Allow", "PUT, HEAD, OPTIONS")
		return uploadRefused(w, http.StatusMethodNotAllowed, errors.New("upload with PUT"))
	}
	// Who before what: the body isn't read for strangers
	if status, err := checkUploadAuth(r.Header.Get("Authorization"), "", isOwner); err != nil {
		return uploadRefused(w, status, err)
	}
	if r.ContentLength > maxBlobSize {
		return uploadRefused(w, http.StatusRequestEntityTooLarge, fmt.Errorf("files are at most %d MB", maxFileSize>>20))
	}
	blob, err := io.ReadAll(io.LimitReader(r.Body, maxBlobSize+1))
	if err != nil {
		return uploadRefused(w, http.StatusBadRequest, err)
	}
	if len(blob) > maxBlobSize {
		return uploadRefused(w, http.StatusRequestEntityTooLarge, fmt.Errorf("files are at most %d MB", maxFileSize>>20))
	}
	if len(blob) == 0 {
		return uploadRefused(w, http.StatusBadRequest, errors.New("the file is empty"))
	}
	id := sha256Hex(blob)
	if status, err := checkUploadAuth(r.Header.Get("Authorization"), id, isOwner); err != nil {
		return uploadRefused(w, status, err)
	}
	link, err := fileURL(relayURL, id)
	if err != nil {
		return uploadRefused(w, http.StatusServiceUnavailable, err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return uploadRefused(w, http.StatusInternalServerError, errors.New("the file couldn't be kept"))
	}
	if err := writeFileAtomic(filepath.Join(dir, id), blob); err != nil {
		return uploadRefused(w, http.StatusInternalServerError, errors.New("the file couldn't be kept"))
	}
	h.Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(blobDescriptor{URL: link, SHA256: id, Size: int64(len(blob)), Type: "application/octet-stream", Uploaded: time.Now().Unix()})
	return true
}

// UploadBlob puts an encrypted file on the Blossom server at server (such as
// https://ona.example), signing the upload with signer; it returns the
// file's address there.
func UploadBlob(ctx context.Context, server string, signer Signer, blob []byte) (string, error) {
	id := sha256Hex(blob)
	auth := nostr.Event{Kind: KindBlossomAuth, CreatedAt: nostr.Now(), Content: "Upload a file", Tags: nostr.Tags{
		{"t", "upload"},
		{"x", id},
		{"expiration", strconv.FormatInt(time.Now().Add(uploadAuthLife).Unix(), 10)},
	}}
	if err := signer.Sign(ctx, &auth); err != nil {
		return "", fmt.Errorf("signing the upload: %w", err)
	}
	authJSON, _ := json.Marshal(auth)
	target := strings.TrimSuffix(server, "/") + uploadPath
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, target, bytes.NewReader(blob))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Nostr "+base64.StdEncoding.EncodeToString(authJSON))
	req.Header.Set("Content-Type", "application/octet-stream")
	res, err := Net.httpClient(target, fileFetchWait, nil).Do(req)
	if err != nil {
		return "", fmt.Errorf("couldn't upload the file: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 { // 200, or 201 from some public servers
		reason := res.Header.Get("X-Reason")
		if reason == "" {
			reason = res.Status
		}
		return "", fmt.Errorf("couldn't upload the file: %s answered: %s", req.URL.Host, reason)
	}
	var d blobDescriptor
	if err := json.NewDecoder(io.LimitReader(res.Body, 64*1024)).Decode(&d); err != nil {
		return "", fmt.Errorf("couldn't upload the file: an unreadable answer: %w", err)
	}
	if d.SHA256 != id {
		return "", errors.New("couldn't upload the file: the server kept something else")
	}
	return d.URL, nil
}
