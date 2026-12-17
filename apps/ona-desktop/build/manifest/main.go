// Command manifest writes the release's manifest (ona-windows.json, or with
// -system linux ona-linux.json, -system mac ona-mac.json) and its signature
// into dist/ (internal/release), for the installer build/release.sh made
// (the AppImage build/linux/release.sh made, the zip build/mac/build.sh
// made).
// The private key comes from ONA_WINDOWS_UPDATE_KEY (the release job's
// secret); the signature is checked against Ona's public key before it's
// kept, so a wrong secret fails here, not in everyone's Ona.
//
//	go run ./build/manifest -dist dist [-system linux|mac]
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"

	"github.com/galetaire/ona/apps/ona-desktop/internal/release"
)

func main() {
	dist := flag.String("dist", "dist", "the release's folder")
	system := flag.String("system", "windows", "windows, linux or mac")
	flag.Parse()
	rel := map[string]release.System{"windows": release.Windows, "linux": release.Linux, "mac": release.Mac}[*system]
	if rel.App == "" {
		log.Fatalf("-system %s: windows, linux or mac", *system)
	}
	log.SetFlags(0)

	src, err := os.ReadFile("version.go")
	if err != nil {
		log.Fatal(err)
	}
	v := regexp.MustCompile(`(?m)^var version = "([0-9.]+)"$`).FindSubmatch(src)
	if v == nil {
		log.Fatal("version.go: no version")
	}
	m := release.Manifest{Version: string(v[1]), Installer: rel.Installer(string(v[1]))}
	data, err := os.ReadFile(filepath.Join(*dist, m.Installer))
	if err != nil {
		log.Fatal(err)
	}
	sum := sha256.Sum256(data)
	m.SHA256, m.Size = hex.EncodeToString(sum[:]), int64(len(data))

	key := os.Getenv("ONA_WINDOWS_UPDATE_KEY")
	if key == "" {
		log.Fatal("ONA_WINDOWS_UPDATE_KEY: the signing key isn't set")
	}
	manifest, sig, err := rel.Sign(m, key)
	if err != nil {
		log.Fatal(err)
	}
	if _, err := rel.Open(manifest, sig, release.PublicKey); err != nil {
		log.Fatalf("checking the signature with Ona's key: %v (is ONA_WINDOWS_UPDATE_KEY the right key?)", err)
	}
	for name, b := range map[string][]byte{rel.ManifestName: manifest, rel.SignatureName: sig} {
		if err := os.WriteFile(filepath.Join(*dist, name), b, 0o644); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Printf("%s", manifest)
}
