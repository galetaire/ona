// Spike: Ona for Windows (docs/ona-desktop.md, phase 1). A Wails v3 window
// (WebView2) showing Ona's inbox page, its API answered by the app's engine
// (packages/ona-app, the same as the phone's) in the same process: no port
// is opened for the page.
//
// To stay off the real network, it runs in a world of its own by default
// (-offline): a relay on 127.0.0.1, two throwaway keys and two made-up
// Handshake names, "me" and "pal", resolved from a map. -selftest sends
// between them without a window and prints the times; -hns syncs Handshake
// headers from peers (reading the chain, no name looked up).
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	onaapp "github.com/galetaire/ona/packages/ona-app"
)

var started = time.Now()

func main() {
	log.SetFlags(0)
	dataDir := flag.String("data", filepath.Join(os.Getenv("LOCALAPPDATA"), "Ona-spike"), "where the spike keeps its files")
	selftest := flag.Bool("selftest", false, "send between the two test names without a window, print the times, and quit")
	hnsSync := flag.Bool("hns", false, "sync Handshake headers from peers, print how long it took, and quit")
	tlds := flag.String("tlds", filepath.Join("..", "ona-android", "app", "src", "main", "assets", "icann-tlds.txt"), "IANA's TLD list")
	flag.Parse()

	if *hnsSync {
		syncHandshake(*dataDir, *tlds)
		return
	}

	w, err := newWorld(*dataDir)
	if err != nil {
		log.Fatal(err)
	}
	defer w.Close()
	log.Printf("world ready in %v: relay %s", since(), w.relayURL)

	if *selftest {
		if err := w.selftest(context.Background()); err != nil {
			log.Fatal(err)
		}
		return
	}
	// Some mail waiting, from pal
	if err := w.palWrites(context.Background(), "Hello from the spike", "Ona on Windows: this came from pal, through the relay on 127.0.0.1."); err != nil {
		log.Printf("pal couldn't write: %v", err)
	}
	w.me.StartRefresh(true)
	showWindow(w)
}

func since() time.Duration { return time.Since(started).Round(time.Millisecond) }

// handler: the engine, for the window's asset server. It notes when the
// page first asks for the inbox, and logs the API's slow answers and
// changes.
func handler(e http.Handler) http.Handler {
	var first atomic.Bool
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		if strings.HasPrefix(r.URL.Path, "/api/inbox") && first.CompareAndSwap(false, true) {
			log.Printf("the page first asked for the inbox at %v", since())
		}
		e.ServeHTTP(w, r)
		if d := time.Since(start); d > 300*time.Millisecond || r.Method != http.MethodGet {
			log.Printf("%s %s: %v", r.Method, r.URL.Path, d.Round(time.Millisecond))
		}
	})
}

func showWindow(w *world) {
	app := application.New(application.Options{
		Name:   "Ona",
		Assets: application.AssetOptions{Handler: handler(w.engine), DisableLogging: true},
	})
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  "Ona (spike)",
		Width:  1280,
		Height: 820,
		// The engine's token, once: the page keeps it as a cookie
		URL: "/?t=" + w.token,
	})
	log.Printf("window opening at %v", since())
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

func syncHandshake(dataDir, tldFile string) {
	dir := filepath.Join(dataDir, "hns")
	os.MkdirAll(dir, 0o700)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if _, err := onaapp.StartHandshake(ctx, dir, tldFile); err != nil {
		log.Fatal(err)
	}
	for !onaapp.HandshakeSynced() {
		select {
		case <-ctx.Done():
			log.Fatalf("not synced after %v", since())
		case <-time.After(250 * time.Millisecond):
		}
	}
	fmt.Printf("Handshake headers synced in %v\n", since())
}
