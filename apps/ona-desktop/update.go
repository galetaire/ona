package main

// Updates: Ona asks GitHub's releases for a newer Ona for its system
// (thisRelease: Windows' or Linux's), reads its manifest only if Ona's key
// signed it (internal/release), and on your click downloads its installer,
// checks its SHA-256 and size, and hands it to installUpdate: on Windows
// the installer runs and Ona quits so it can replace it; on Linux the new
// AppImage replaces this one and Ona restarts. Asked a minute after start
// and then daily, while Settings' "Check for updates" is on; never offline.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	onarelease "github.com/galetaire/ona/apps/ona-desktop/internal/release"
)

// Where a downloaded installer waits to run, in the temporary folder
const updateDirPrefix = "ona-update-"

const releasesURL = "https://api.github.com/repos/galetaire/ona/releases?per_page=30"

type updater struct {
	api     string // GitHub's releases (a test's stand-in otherwise)
	key     string // the release key (a test's own otherwise)
	rel     onarelease.System
	current string
	client  *http.Client
	// Runs the installer downloaded to path (then Ona quits)
	run func(path string) error

	mu    sync.Mutex
	state updateState
	// The newest release's installer, once its manifest checked out
	manifest     onarelease.Manifest
	installerURL string
}

// updateState: what Settings shows
type updateState struct {
	Current    string `json:"current"`
	Latest     string `json:"latest,omitempty"`
	Available  bool   `json:"available"`
	Notes      string `json:"notes,omitempty"` // the release's page
	Checked    int64  `json:"checked,omitempty"`
	Checking   bool   `json:"checking,omitempty"`
	Installing bool   `json:"installing,omitempty"`
	Error      string `json:"error,omitempty"`
}

func newUpdater(run func(string) error) *updater {
	return &updater{api: releasesURL, key: onarelease.PublicKey, rel: thisRelease, current: version, run: run,
		client: &http.Client{Timeout: 2 * time.Minute}, state: updateState{Current: version}}
}

func (u *updater) get() updateState {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.state
}

type ghRelease struct {
	Tag    string `json:"tag_name"`
	Draft  bool   `json:"draft"`
	Page   string `json:"html_url"`
	Assets []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

// check asks GitHub for the newest Ona for this system.
func (u *updater) check(ctx context.Context) updateState {
	u.mu.Lock()
	if u.state.Checking || u.state.Installing {
		defer u.mu.Unlock()
		return u.state
	}
	u.state.Checking = true
	u.mu.Unlock()

	m, installer, page, err := u.newest(ctx)
	u.mu.Lock()
	defer u.mu.Unlock()
	u.state.Checking, u.state.Checked, u.state.Error = false, time.Now().Unix(), ""
	if err != nil {
		u.state.Error = err.Error()
		log.Printf("Checking for updates: %v", err)
		return u.state
	}
	if m == nil {
		u.state.Latest, u.state.Available, u.state.Notes = u.current, false, ""
		return u.state
	}
	u.manifest, u.installerURL = *m, installer
	u.state.Latest, u.state.Notes = m.Version, page
	u.state.Available = onarelease.Newer(m.Version, u.current)
	return u.state
}

// newest: the newest release's signed manifest, if it's newer than this Ona
func (u *updater) newest(ctx context.Context) (*onarelease.Manifest, string, string, error) {
	var list []ghRelease
	if err := u.getJSON(ctx, u.api, &list); err != nil {
		return nil, "", "", fmt.Errorf("GitHub's releases: %w", err)
	}
	var best *ghRelease
	for i, r := range list {
		v, ok := strings.CutPrefix(r.Tag, u.rel.TagPrefix)
		if !ok || r.Draft || !validVersion(v) {
			continue
		}
		if best == nil || onarelease.Newer(v, strings.TrimPrefix(best.Tag, u.rel.TagPrefix)) {
			best = &list[i]
		}
	}
	if best == nil || !onarelease.Newer(strings.TrimPrefix(best.Tag, u.rel.TagPrefix), u.current) {
		return nil, "", "", nil
	}
	assets := map[string]string{}
	for _, a := range best.Assets {
		assets[a.Name] = a.URL
	}
	data, err := u.download(ctx, assets[u.rel.ManifestName], 64<<10)
	if err != nil {
		return nil, "", "", fmt.Errorf("the release's manifest: %w", err)
	}
	sig, err := u.download(ctx, assets[u.rel.SignatureName], 4<<10)
	if err != nil {
		return nil, "", "", fmt.Errorf("the release's signature: %w", err)
	}
	m, err := u.rel.Open(data, sig, u.key)
	if err != nil {
		return nil, "", "", err
	}
	if m.Version != strings.TrimPrefix(best.Tag, u.rel.TagPrefix) {
		return nil, "", "", errors.New("the release's manifest is for another version")
	}
	if assets[m.Installer] == "" {
		return nil, "", "", errors.New("the release has no installer")
	}
	return &m, assets[m.Installer], best.Page, nil
}

// install downloads the installer the manifest names, checks it, and runs it.
func (u *updater) install(ctx context.Context) error {
	u.mu.Lock()
	if !u.state.Available || u.state.Installing {
		u.mu.Unlock()
		return errors.New("there's no update to install")
	}
	m, from := u.manifest, u.installerURL
	u.state.Installing = true
	u.mu.Unlock()
	done := func(err error) error {
		u.mu.Lock()
		defer u.mu.Unlock()
		u.state.Installing = false
		if err != nil {
			u.state.Error = err.Error()
		}
		return err
	}

	data, err := u.download(ctx, from, m.Size)
	if err != nil {
		return done(fmt.Errorf("downloading Ona %s: %w", m.Version, err))
	}
	sum := sha256.Sum256(data)
	if int64(len(data)) != m.Size || hex.EncodeToString(sum[:]) != m.SHA256 {
		return done(errors.New("the download isn't the installer the release signed; nothing was run"))
	}
	dir, err := os.MkdirTemp("", updateDirPrefix)
	if err != nil {
		return done(err)
	}
	path := filepath.Join(dir, m.Installer)
	if err := os.WriteFile(path, data, 0o700); err != nil {
		return done(err)
	}
	if err := u.run(path); err != nil {
		return done(fmt.Errorf("starting the installer: %w", err))
	}
	return done(nil)
}

// validVersion: three numbers, as release tags have
// removeOldInstallers: the installers updates left in the temporary folder
// (by now they've run, and the installer has long closed)
func removeOldInstallers(tmp string) {
	old, _ := filepath.Glob(filepath.Join(tmp, updateDirPrefix+"*"))
	for _, dir := range old {
		if err := os.RemoveAll(dir); err != nil {
			log.Printf("Removing an old update: %v", err)
		}
	}
}

func validVersion(v string) bool {
	p := strings.Split(v, ".")
	if len(p) != 3 {
		return false
	}
	for _, s := range p {
		if s == "" || len(s) > 4 || strings.Trim(s, "0123456789") != "" {
			return false
		}
	}
	return true
}

func (u *updater) getJSON(ctx context.Context, from string, v any) error {
	data, err := u.download(ctx, from, 4<<20)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// download: at most limit bytes, over https only (or a test's http on
// 127.0.0.1)
func (u *updater) download(ctx context.Context, from string, limit int64) ([]byte, error) {
	p, err := url.Parse(from)
	if err != nil || from == "" || !(p.Scheme == "https" || (p.Scheme == "http" && p.Hostname() == "127.0.0.1")) {
		return nil, errors.New("not a download Ona takes")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, from, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Ona-"+u.rel.Name+"/"+u.current)
	req.Header.Set("Accept", "application/vnd.github+json, application/octet-stream")
	res, err := u.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s", res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("larger than expected")
	}
	return data, nil
}

// watch checks a minute after start, then daily, while allowed says so.
func (u *updater) watch(ctx context.Context, allowed func() bool) {
	wait := time.Minute
	for first := true; ; first = false {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if first {
			removeOldInstallers(os.TempDir())
		}
		if allowed() {
			u.check(ctx)
		}
		wait = 24 * time.Hour
	}
}
