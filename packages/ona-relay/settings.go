package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"

	"github.com/galetaire/ona/packages/ona-relay/ona"
)

// Settings are what the setup page changes, kept in <data>/settings.json.
// Without that file, the ONA_* environment variables are the starting point.
type Settings struct {
	Owners   []string `json:"owners"`   // hex public keys
	RelayURL string   `json:"relayUrl"` // wss://ona.<name>; "" = not set yet
	MinPow   int      `json:"minPow"`
	// Public relays instead of this relay reached from outside: mail
	// arrives on them, the inbox keeps everything on them as well as here,
	// and the files you send go to public Blossom servers. Empty lists mean
	// the defaults (ona.DefaultPublicRelays, ona.DefaultFileServers).
	UsePublic    bool     `json:"usePublic,omitempty"`
	PublicRelays []string `json:"publicRelays,omitempty"`
	FileServers  []string `json:"fileServers,omitempty"`
}

// Relays and file servers used in public mode: the ones given, else the defaults.
func (s Settings) publicRelays() []string {
	if len(s.PublicRelays) > 0 {
		return s.PublicRelays
	}
	return ona.DefaultPublicRelays
}

func (s Settings) fileServers() []string {
	if len(s.FileServers) > 0 {
		return s.FileServers
	}
	return ona.DefaultFileServers
}

// sameHome: would the inbox run the same way? (otherwise Ona restarts)
func (s Settings) sameHome(o Settings) bool {
	if s.RelayURL != o.RelayURL || s.UsePublic != o.UsePublic {
		return false
	}
	return !s.UsePublic || (strings.Join(s.publicRelays(), " ") == strings.Join(o.publicRelays(), " ") &&
		strings.Join(s.fileServers(), " ") == strings.Join(o.fileServers(), " "))
}

// ParseOwners: npubs or 64-hex keys, separated by commas, spaces or lines.
// An empty list is allowed (the relay then accepts no messages).
func ParseOwners(text string) ([]string, error) {
	owners := []string{}
	seen := map[string]bool{}
	for _, item := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\r' || r == '\t' }) {
		item = strings.TrimSpace(strings.TrimPrefix(item, "nostr:"))
		if strings.HasPrefix(strings.ToLower(item), "nsec1") {
			return nil, errors.New("that's a secret key (nsec): enter the public one, npub1…, and keep the nsec private")
		}
		if strings.HasPrefix(strings.ToLower(item), "npub1") {
			prefix, value, err := nip19.Decode(strings.ToLower(item))
			if err != nil || prefix != "npub" {
				return nil, fmt.Errorf("%q isn't a valid npub", item)
			}
			item = value.(string)
		}
		item = strings.ToLower(item)
		if !nostr.IsValid32ByteHex(item) {
			return nil, fmt.Errorf("%q isn't an npub or 64 hex characters", item)
		}
		if !seen[item] {
			seen[item] = true
			owners = append(owners, item)
		}
	}
	return owners, nil
}

// CleanRelayURL: "" or wss://host (ws:// is allowed for testing), without a trailing slash.
func CleanRelayURL(text string) (string, error) {
	url := strings.TrimRight(strings.TrimSpace(text), "/")
	if url == "" {
		return "", nil
	}
	if !strings.HasPrefix(url, "wss://") && !strings.HasPrefix(url, "ws://") {
		return "", errors.New("the relay address starts with wss://, e.g. wss://ona.galetaire")
	}
	if strings.ContainsAny(strings.TrimPrefix(strings.TrimPrefix(url, "wss://"), "ws://"), " /?#") {
		return "", errors.New("the relay address is just wss:// and a host name, e.g. wss://ona.galetaire")
	}
	return url, nil
}

func (s Settings) validate() (Settings, error) {
	var err error
	if s.RelayURL, err = CleanRelayURL(s.RelayURL); err != nil {
		return s, err
	}
	if s.MinPow < 0 || s.MinPow > 32 {
		return s, errors.New("proof of work goes from 0 (none) to 32")
	}
	if s.Owners == nil {
		s.Owners = []string{}
	}
	if s.PublicRelays, s.FileServers, err = ona.CleanPublicLists(s.PublicRelays, s.FileServers); err != nil {
		return s, err
	}
	return s, nil
}

func settingsFromEnv() (Settings, error) {
	owners, err := ParseOwners(os.Getenv("ONA_OWNERS"))
	if err != nil {
		return Settings{}, fmt.Errorf("ONA_OWNERS: %w", err)
	}
	s := Settings{Owners: owners, RelayURL: os.Getenv("ONA_RELAY_URL")}
	if pow := os.Getenv("ONA_MIN_POW"); pow != "" {
		if s.MinPow, err = strconv.Atoi(pow); err != nil {
			return Settings{}, errors.New("ONA_MIN_POW must be a number")
		}
	}
	return s.validate()
}

// SettingsStore reads and writes settings.json.
type SettingsStore struct {
	path string
	mu   sync.Mutex
	cur  Settings
}

func OpenSettings(dataDir string) (*SettingsStore, error) {
	store := &SettingsStore{path: filepath.Join(dataDir, "settings.json")}
	data, err := os.ReadFile(store.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if store.cur, err = settingsFromEnv(); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(data, &store.cur); err != nil {
			return nil, fmt.Errorf("%s: %w", store.path, err)
		}
		if store.cur, err = store.cur.validate(); err != nil {
			return nil, fmt.Errorf("%s: %w", store.path, err)
		}
	}
	return store, nil
}

func (s *SettingsStore) Get() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.cur
	cur.Owners = append([]string{}, s.cur.Owners...)
	cur.PublicRelays = append([]string(nil), s.cur.PublicRelays...)
	cur.FileServers = append([]string(nil), s.cur.FileServers...)
	return cur
}

// Save validates and writes the settings (atomically), and returns them as saved.
func (s *SettingsStore) Save(next Settings) (Settings, error) {
	next, err := next.validate()
	if err != nil {
		return Settings{}, err
	}
	data, _ := json.MarshalIndent(next, "", "  ")
	s.mu.Lock()
	defer s.mu.Unlock()
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return Settings{}, err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return Settings{}, err
	}
	s.cur = next
	return next, nil
}
