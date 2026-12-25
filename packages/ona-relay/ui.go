package main

// Which interface the inbox shows on a computer: today's, or the new one
// (docs/ona-desktop-ui.md). Chosen in Settings, Appearance, for every
// browser that opens this Umbrel; phones always get today's. It has a file
// of its own, <data>/interface.json: settings.json holds the relay's, and
// once that's there the ONA_* variables no longer count.

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"

	"github.com/galetaire/ona/packages/ona-relay/web"
)

type uiChoice struct {
	path string
	// The new one for whoever hasn't chosen
	newByDefault bool

	mu     sync.Mutex
	chosen string // web.NewUI, web.ClassicUI, or "" until you choose
}

// newByDefault: what ONA_NEWUI says, or else what the release does
func newByDefault(env string) bool {
	if env == "" {
		return web.NewByDefault
	}
	return env == "1"
}

type uiFile struct {
	Interface string `json:"interface"`
}

func openUI(dataDir string, newByDefault bool) *uiChoice {
	c := &uiChoice{path: filepath.Join(dataDir, "interface.json"), newByDefault: newByDefault}
	data, err := os.ReadFile(c.path)
	if errors.Is(err, fs.ErrNotExist) {
		return c
	}
	// A file that can't be read is no reason to keep the inbox shut
	var kept uiFile
	if err == nil {
		err = json.Unmarshal(data, &kept)
	}
	if err != nil {
		log.Printf("Reading which interface was chosen: %v", err)
		return c
	}
	if kept.Interface == web.NewUI || kept.Interface == web.ClassicUI {
		c.chosen = kept.Interface
	}
	return c
}

func (c *uiChoice) isNew() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return web.ShowsNew(c.chosen, c.newByDefault)
}

// choose keeps the choice, and uses it from the next time a page opens.
func (c *uiChoice) choose(name string) error {
	if name != web.NewUI && name != web.ClassicUI {
		return errors.New("Ona has no such interface.")
	}
	data, _ := json.Marshal(uiFile{name})
	c.mu.Lock()
	defer c.mu.Unlock()
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, c.path); err != nil {
		return err
	}
	c.chosen = name
	return nil
}
