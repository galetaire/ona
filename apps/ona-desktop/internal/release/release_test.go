package release

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
)

func testKey(t *testing.T) (pub, seed string) {
	p, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(p), base64.StdEncoding.EncodeToString(k.Seed())
}

func TestSignOpen(t *testing.T) {
	pub, seed := testKey(t)
	m := Manifest{Version: "0.1.1", Installer: "Ona-0.1.1-setup.exe", SHA256: strings.Repeat("a", 64), Size: 10}
	data, sig, err := Windows.Sign(m, seed)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Windows.Open(data, sig, pub)
	if err != nil || got.Version != "0.1.1" || got.App != "ona-windows" {
		t.Fatalf("open: %+v %v", got, err)
	}
	// Changed by a byte: refused
	bad := []byte(strings.Replace(string(data), "0.1.1", "0.1.2", 1))
	if _, err := Windows.Open(bad, sig, pub); err == nil {
		t.Error("a changed manifest opened")
	}
	// Another key's signature: refused
	other, _ := testKey(t)
	if _, err := Windows.Open(data, sig, other); err == nil {
		t.Error("opened with another key")
	}
	// Signed, but not a manifest Ona takes
	for _, m := range []Manifest{
		{Version: "0.1", Installer: "Ona-0.1-setup.exe", SHA256: strings.Repeat("a", 64), Size: 1},
		{Version: "0.1.1", Installer: `..\evil.exe`, SHA256: strings.Repeat("a", 64), Size: 1},
		{Version: "0.1.1", Installer: "Ona-0.1.1-setup.exe", SHA256: "abc", Size: 1},
	} {
		data, sig, _ := Windows.Sign(m, seed)
		if _, err := Windows.Open(data, sig, pub); err == nil {
			t.Errorf("took %+v", m)
		}
	}
}

// One system's release is never taken for the other's, though one key signs both
func TestSystems(t *testing.T) {
	pub, seed := testKey(t)
	m := Manifest{Version: "0.1.1", Installer: Linux.Installer("0.1.1"), SHA256: strings.Repeat("a", 64), Size: 10}
	data, sig, err := Linux.Sign(m, seed)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Linux.Open(data, sig, pub); err != nil || got.App != "ona-linux" || got.Installer != "Ona-0.1.1-x86_64.AppImage" {
		t.Fatalf("Linux: %+v %v", got, err)
	}
	if _, err := Windows.Open(data, sig, pub); err == nil {
		t.Error("Windows took Linux's release")
	}
	m.Installer = Windows.Installer("0.1.1")
	data, sig, _ = Windows.Sign(m, seed)
	if _, err := Linux.Open(data, sig, pub); err == nil {
		t.Error("Linux took Windows' release")
	}
	if _, err := Mac.Open(data, sig, pub); err == nil {
		t.Error("Mac took Windows' release")
	}
	m.Installer = Mac.Installer("0.1.1")
	data, sig, _ = Mac.Sign(m, seed)
	if got, err := Mac.Open(data, sig, pub); err != nil || got.App != "ona-mac" || got.Installer != "Ona-0.1.1-mac.zip" {
		t.Errorf("Mac: %+v %v", got, err)
	}
	if _, err := Linux.Open(data, sig, pub); err == nil {
		t.Error("Linux took the Mac's release")
	}
	// Linux's manifest naming Windows' file, or a path: refused
	for _, name := range []string{"Ona-0.1.1-setup.exe", "../Ona-0.1.1-x86_64.AppImage"} {
		m.Installer = name
		data, sig, _ = Linux.Sign(m, seed)
		if _, err := Linux.Open(data, sig, pub); err == nil {
			t.Errorf("Linux took %s", name)
		}
	}
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"0.1.10", "0.1.9", true}, {"0.2.0", "0.1.99", true}, {"0.1.0", "0.1.0", false}, {"0.1.0", "0.1.1", false}, {"1.0.0", "0.9.9", true}} {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%s, %s) = %v", c.a, c.b, got)
		}
	}
}

func TestPublicKey(t *testing.T) {
	b, err := base64.StdEncoding.DecodeString(PublicKey)
	if err != nil || len(b) != ed25519.PublicKeySize {
		t.Fatalf("PublicKey: %v", err)
	}
}
