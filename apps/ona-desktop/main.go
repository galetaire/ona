// Ona for Windows (docs/ona-desktop.md): a Wails v3 window (WebView2)
// showing Ona's inbox page, its API answered by the app's engine
// (packages/ona-app, the same as the phone's) in the same process: no port
// is opened for the page. The cache key is sealed with DPAPI, Handshake
// names are proven here (ShakePortal's hns), and your secret key is shown
// only after Windows Hello.
//
// -offline runs it in a world of its own instead, to try it without the
// real network: a relay on 127.0.0.1, two throwaway keys and two made-up
// Handshake names, "me" and "pal". -selftest sends between them without a
// window and prints the times.
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"

	onaapp "github.com/galetaire/ona/packages/ona-app"
)

// IANA's TLD list: names under these are the ordinary DNS's, the rest
// Handshake's. The Android app's build refreshes its copy; this is the same
// list.
//
//go:embed icann-tlds.txt
var icannTLDs []byte

var started = time.Now()

func main() {
	home := filepath.Join(os.Getenv("LOCALAPPDATA"), "Ona")
	dataDir := flag.String("data", home, "where Ona keeps your mail, its keys and the Handshake headers")
	offline := flag.Bool("offline", false, "a world of its own: a relay on 127.0.0.1 and two made-up names, nothing on the real network")
	selftest := flag.Bool("selftest", false, "with -offline: send between the two test names without a window, print the times, and quit")
	flag.Parse()
	if *offline && *dataDir == home {
		*dataDir += "-offline"
	}
	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		fail(err)
	}
	startLog(*dataDir)

	// One copy at a time for a data folder: opening Ona again brings its
	// window forward (Wails ends the second copy here)
	var window *application.WebviewWindow
	sh := &shell{token: randomHex(32), native: randomHex(32)}
	folder := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(*dataDir))))
	app := application.New(application.Options{
		Name:   "Ona",
		Assets: application.AssetOptions{Handler: sh, DisableLogging: true},
		Windows: application.WindowsOptions{
			WebviewUserDataPath: filepath.Join(*dataDir, "webview"),
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "io.github.galetaire.ona." + hex.EncodeToString(folder[:8]),
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				if window != nil {
					window.Restore()
					window.Show()
					window.Focus()
				}
			},
		},
	})

	key, err := cacheKey(*dataDir)
	if err != nil {
		fail(err)
	}
	cfg := onaapp.Config{DataDir: *dataDir, CacheKey: key, Token: sh.token, NativeToken: sh.native, App: "desktop", Head: []byte(pageHead)}
	if *offline {
		w, err := newWorld(*dataDir, cfg)
		if err != nil {
			fail(err)
		}
		defer w.Close()
		log.Printf("world ready in %v: relay %s", since(), w.relayURL)
		if *selftest {
			if err := w.selftest(context.Background()); err != nil {
				fail(err)
			}
			return
		}
		if err := w.palWrites(context.Background(), "Hello from pal", "Ona on Windows: this came from pal, through the relay on 127.0.0.1."); err != nil {
			log.Printf("pal couldn't write: %v", err)
		}
		sh.engine = w.engine
	} else {
		ctx, stop := context.WithCancel(context.Background())
		defer stop()
		hdir := filepath.Join(*dataDir, "hns")
		os.MkdirAll(hdir, 0o700)
		if cfg.Lookup, err = onaapp.StartHandshakeTLDs(ctx, hdir, icannTLDs); err != nil {
			fail(err)
		}
		if sh.engine, err = onaapp.New(cfg); err != nil {
			fail(err)
		}
		defer sh.engine.Close()
	}
	sh.engine.Inbox().StartRefresh(true)

	title := "Ona"
	if *offline {
		title = "Ona (offline test)"
	}
	opts := application.WebviewWindowOptions{
		Title:    title,
		Width:    1280,
		Height:   820,
		MinWidth: minWidth, MinHeight: minHeight,
		// The engine's token, once: the page keeps it as a cookie
		URL: "/?t=" + sh.token,
	}
	start, ok := loadPlace(*dataDir, onScreen)
	if ok {
		applyPlace(&opts, start)
	} else {
		opts.InitialPosition = application.WindowCentered
		start = place{Width: opts.Width, Height: opts.Height}
	}
	window = app.Window.NewWithOptions(opts)
	keepPlace(*dataDir, window, start)
	sh.sys = windowSystem{
		hwnd:     func() uintptr { return uintptr(window.NativeWindow()) },
		onWindow: application.InvokeSyncWithError,
	}
	log.Printf("window opening at %v", since())
	if err := app.Run(); err != nil {
		fail(err)
	}
}

func since() time.Duration { return time.Since(started).Round(time.Millisecond) }

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// startLog: ona.log in the data folder (the last run's kept as
// ona.old.log), and the console when there is one. Never keys or mail.
func startLog(dataDir string) {
	log.SetFlags(log.Ldate | log.Ltime)
	file := filepath.Join(dataDir, "ona.log")
	os.Rename(file, filepath.Join(dataDir, "ona.old.log"))
	f, err := os.OpenFile(file, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return
	}
	log.SetOutput(io.MultiWriter(f, os.Stderr))
}

// fail: a window has no console to print to, so Windows' own message box
func fail(err error) {
	log.Print(err)
	text, _ := windows.UTF16PtrFromString(fmt.Sprintf("Ona couldn't start.\n\n%v", err))
	title, _ := windows.UTF16PtrFromString("Ona")
	windows.MessageBox(0, text, title, windows.MB_OK|windows.MB_ICONERROR)
	os.Exit(1)
}
