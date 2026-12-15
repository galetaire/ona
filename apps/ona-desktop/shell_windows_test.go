package main

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// WinRT's IID for IAsyncOperation<Boolean>, as Windows' headers give it
func TestPinterfaceIID(t *testing.T) {
	got := pinterfaceIID("pinterface({9fc2b0bb-e446-44e2-aa61-9cab8f636af2};b1)").String()
	if want := "{CDB5EFB3-5788-509D-9BE1-71CCB8A3362A}"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestCacheKey(t *testing.T) {
	dir := t.TempDir()
	key, err := cacheKey(dir)
	if err != nil || len(key) != 32 {
		t.Fatal(key, err)
	}
	sealed, _ := os.ReadFile(filepath.Join(dir, cacheKeyFile))
	if bytes.Contains(sealed, key) {
		t.Fatal("the key is in the file in the clear")
	}
	again, err := cacheKey(dir)
	if err != nil || !bytes.Equal(again, key) {
		t.Fatalf("reopened: %v", err)
	}
	// Sealed elsewhere: refused, and the file kept
	damaged := bytes.Clone(sealed)
	damaged[len(damaged)-1] ^= 0xff
	os.WriteFile(filepath.Join(dir, cacheKeyFile), damaged, 0o600)
	if _, err := cacheKey(dir); err == nil || !strings.Contains(err.Error(), "another Windows account") {
		t.Errorf("a damaged seal: %v", err)
	}
	if after, _ := os.ReadFile(filepath.Join(dir, cacheKeyFile)); !bytes.Equal(after, damaged) {
		t.Error("the damaged file was replaced")
	}
}

func TestStartWithWindows(t *testing.T) {
	// A key of the test's own, never Windows' Run key
	was := runKey
	runKey = `Software\OnaTest-` + randomHex(4)
	t.Cleanup(func() {
		registry.DeleteKey(registry.CURRENT_USER, runKey)
		runKey = was
	})
	if startsWithWindows() {
		t.Fatal("on before it was set")
	}
	if err := setStartWithWindows(true); err != nil {
		t.Fatal(err)
	}
	if !startsWithWindows() || !strings.Contains(startCommand(), `" -tray`) {
		t.Errorf("on: %v %q", startsWithWindows(), startCommand())
	}
	if err := setStartWithWindows(false); err != nil {
		t.Fatal(err)
	}
	if startsWithWindows() {
		t.Error("still on")
	}
	if err := setStartWithWindows(false); err != nil {
		t.Errorf("off twice: %v", err)
	}
}

// This computer's DNS servers, as the Handshake engine's fallback sees them
func TestNetworkResolvers(t *testing.T) {
	got := readResolvers()
	t.Logf("network resolvers: %v", got)
	for _, s := range got {
		host, port, err := net.SplitHostPort(s)
		if err != nil || port != "53" || !usableResolver(net.ParseIP(host)) {
			t.Errorf("%q isn't a usable resolver address", s)
		}
	}
	for ip, want := range map[string]bool{"192.168.1.27": true, "127.0.0.1": false, "fe80::1": false, "fec0:0:0:ffff::1": false, "2001:db8::53": true} {
		if usableResolver(net.ParseIP(ip)) != want {
			t.Errorf("usableResolver(%s) != %v", ip, want)
		}
	}
}

// This screen's middle is on a screen; far away isn't
func TestOnScreen(t *testing.T) {
	if !onScreen(10, 10) || onScreen(-1000000, -1000000) {
		t.Error("onScreen")
	}
}
