// Command updatekey makes the key that signs Ona for Windows' releases:
// an Ed25519 key, its private half written to a file (never printed), its
// public half printed for update.go. Once; the release job then has the
// private half as the ONA_WINDOWS_UPDATE_KEY secret.
//
//	go run ./build/updatekey -out %USERPROFILE%\.ona-release\windows-update.key
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
)

func main() {
	out := flag.String("out", "", "where to write the private key (not inside the repo)")
	flag.Parse()
	log.SetFlags(0)
	if *out == "" {
		log.Fatal("-out: where to write the private key")
	}
	if _, err := os.Stat(*out); err == nil {
		log.Fatalf("%s is already there: a new key would orphan every Ona that trusts the old one", *out)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o700); err != nil {
		log.Fatal(err)
	}
	// The seed, which is all of the private key
	seed := base64.StdEncoding.EncodeToString(priv.Seed())
	if err := os.WriteFile(*out, []byte(seed+"\n"), 0o600); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Private key written to %s\nPublic key, for update.go: %s\n", *out, base64.StdEncoding.EncodeToString(pub))
}
