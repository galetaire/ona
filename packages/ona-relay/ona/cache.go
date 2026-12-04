package ona

// Opened mail kept between runs, for an app that starts often (Ona on your
// phone): opening a message costs the signer two decryptions, and with Clau
// each is a request. Messages opened are kept in <data>/opened-<key>.bin,
// encrypted with AES-256-GCM under a key the app keeps (on Android, one
// the Keystore protects). Ona on the Umbrel doesn't use it.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"

	"github.com/nbd-wtf/go-nostr"
)

const cacheVersion = 1

type openedCache struct {
	V int `json:"v"`
	// Wrap id -> the message inside
	Rumors map[string]nostr.Event `json:"rumors"`
}

// SetCache keeps opened mail between runs, encrypted with key (32 bytes).
// Call it before UseSigner.
func (in *Inbox) SetCache(key []byte) error {
	if len(key) != 32 {
		return errors.New("the cache key must be 32 bytes")
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	in.cacheKey = slices.Clone(key)
	in.loadCache()
	return nil
}

func (in *Inbox) cachePath(pubkey string) string {
	return filepath.Join(in.dataDir, "opened-"+pubkey[:16]+".bin")
}

func sealWith(key, plain []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, plain, nil), nil
}

func openWith(key, sealed []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(sealed) < gcm.NonceSize() {
		return nil, errors.New("too short")
	}
	return gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], nil)
}

// loadCache reads the signer's opened mail. Callers hold mu.
func (in *Inbox) loadCache() {
	in.cache, in.cacheDirty = map[string]nostr.Event{}, false
	if in.cacheKey == nil || in.signer == nil {
		return
	}
	data, err := os.ReadFile(in.cachePath(in.signer.PublicKey()))
	if err != nil {
		return
	}
	plain, err := openWith(in.cacheKey, data)
	var c openedCache
	if err == nil {
		err = json.Unmarshal(plain, &c)
	}
	if err != nil || c.V != cacheVersion {
		log.Printf("The opened-mail cache couldn't be read (%v): messages will be opened again", err)
		return
	}
	for id, rumor := range c.Rumors {
		if rumor.ID == rumor.GetID() {
			in.cache[id] = rumor
		}
	}
}

// saveCache writes the cache if it changed, without the messages deleted
// for good.
func (in *Inbox) saveCache(signer Signer) {
	in.mu.Lock()
	if !in.cacheDirty || in.cacheKey == nil || in.signer != signer {
		in.mu.Unlock()
		return
	}
	for id, rumor := range in.cache {
		if in.state.Marks[rumor.ID].Folder == "deleted" {
			delete(in.cache, id)
		}
	}
	plain, err := json.Marshal(openedCache{V: cacheVersion, Rumors: in.cache})
	key, path := in.cacheKey, in.cachePath(signer.PublicKey())
	in.cacheDirty = false
	in.mu.Unlock()
	var sealed []byte
	if err == nil {
		sealed, err = sealWith(key, plain)
	}
	if err == nil {
		err = writeFileAtomic(path, sealed)
	}
	if err != nil {
		log.Printf("Saving the opened-mail cache: %v", err)
	}
}
