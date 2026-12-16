// Package release: what a release of Ona for Windows, Linux or Mac says about
// itself, signed, so an Ona only installs an update this project's key
// signed.
//
// Each release on GitHub carries ona-windows.json (ona-linux.json,
// ona-mac.json: the
// version, its installer's name, SHA-256 and size) and its .sig, an Ed25519
// signature of the file's exact bytes, made by the release job with the
// ONA_WINDOWS_UPDATE_KEY secret (build/manifest). Ona checks the signature
// with PublicKey before reading the file, and the installer's SHA-256
// before running it. One key signs them all; the manifest names its system,
// so one system's release is never taken for another's.
package release

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// PublicKey checks releases; its private half is the release job's secret
// (made once by build/updatekey).
const PublicKey = "YXqLBi386gznsZS24TTV5oSMGFEawo7MzSHeZfCrme8="

// System: one system's releases, their files' names and tag
type System struct {
	Name          string // "Windows", "Linux"
	App           string // what its manifest says it's for
	ManifestName  string
	SignatureName string
	TagPrefix     string
	installer     *regexp.Regexp
	installerName string // with %s for the version
}

var (
	Windows = System{Name: "Windows", App: "ona-windows", ManifestName: "ona-windows.json", SignatureName: "ona-windows.json.sig",
		TagPrefix: "windows-v", installer: regexp.MustCompile(`^Ona-[0-9.]+-setup\.exe$`), installerName: "Ona-%s-setup.exe"}
	// Linux's release is the AppImage itself: the update replaces it
	Linux = System{Name: "Linux", App: "ona-linux", ManifestName: "ona-linux.json", SignatureName: "ona-linux.json.sig",
		TagPrefix: "linux-v", installer: regexp.MustCompile(`^Ona-[0-9.]+-x86_64\.AppImage$`), installerName: "Ona-%s-x86_64.AppImage"}
	// The Mac's update is Ona.app zipped (the .dmg is for people)
	Mac = System{Name: "Mac", App: "ona-mac", ManifestName: "ona-mac.json", SignatureName: "ona-mac.json.sig",
		TagPrefix: "mac-v", installer: regexp.MustCompile(`^Ona-[0-9.]+-mac\.zip$`), installerName: "Ona-%s-mac.zip"}
)

// Installer: the file a release of this version carries
func (s System) Installer(version string) string { return fmt.Sprintf(s.installerName, version) }

type Manifest struct {
	App       string `json:"app"` // "ona-windows", "ona-linux": not another app's signed file
	Version   string `json:"version"`
	Installer string `json:"installer"` // its file name on the release
	SHA256    string `json:"sha256"`
	Size      int64  `json:"size"`
}

var (
	versionRE = regexp.MustCompile(`^[0-9]{1,4}\.[0-9]{1,4}\.[0-9]{1,4}$`)
	shaRE     = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Open checks sig (base64) over data with key (base64), then reads it.
func (s System) Open(data, sig []byte, key string) (Manifest, error) {
	var m Manifest
	pub, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return m, errors.New("the release key is malformed")
	}
	signature, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil || !ed25519.Verify(pub, data, signature) {
		return m, errors.New("the release's signature doesn't match Ona's key")
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return m, fmt.Errorf("the release's manifest: %w", err)
	}
	if m.App != s.App || !versionRE.MatchString(m.Version) || !s.installer.MatchString(m.Installer) || !shaRE.MatchString(m.SHA256) || m.Size <= 0 {
		return m, fmt.Errorf("the release's manifest isn't one of Ona for %s's", s.Name)
	}
	return m, nil
}

// Sign makes the manifest's bytes and their signature with seed (base64,
// the private key's seed).
func (s System) Sign(m Manifest, seed string) (data, sig []byte, err error) {
	k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(seed))
	if err != nil || len(k) != ed25519.SeedSize {
		return nil, nil, errors.New("the signing key is malformed")
	}
	m.App = s.App
	data, err = json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, nil, err
	}
	data = append(data, '\n')
	priv := ed25519.NewKeyFromSeed(k)
	return data, []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, data)) + "\n"), nil
}

// Newer: a is a later version than b ("0.1.10" after "0.1.9")
func Newer(a, b string) bool {
	pa, pb := parts(a), parts(b)
	for i := range 3 {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return false
}

func parts(v string) [3]int {
	var p [3]int
	for i, s := range strings.SplitN(v, ".", 3) {
		p[i], _ = strconv.Atoi(s)
	}
	return p
}
