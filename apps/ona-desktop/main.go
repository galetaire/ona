// Ona for Windows and Linux (docs/ona-desktop.md, docs/ona-linux.md): a
// Wails v3 window (WebView2, or WebKitGTK on Linux) showing Ona's inbox page, its API answered by the app's engine
// (packages/ona-app, the same as the phone's) in the same process: no port
// is opened for the page. The cache key is sealed with DPAPI on Windows,
// Handshake names are proven here (ShakePortal's hns), and your secret key
// is shown only after Windows Hello. What differs on each system is in its
// *_windows.go and *_linux.go files.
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
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	onaapp "github.com/galetaire/ona/packages/ona-app"
	"github.com/galetaire/ona/packages/ona-relay/web"
)

// IANA's TLD list: names under these are the ordinary DNS's, the rest
// Handshake's. The Android app's build refreshes its copy; this is the same
// list.
//
//go:embed icann-tlds.txt
var icannTLDs []byte

var started = time.Now()

// dataFlag: -data, when given, for starting Ona at sign-in with it
var dataFlag string

func main() {
	home := defaultDataDir()
	dataDir := flag.String("data", home, "where Ona keeps your mail, its keys and the Handshake headers")
	offline := flag.Bool("offline", false, "a world of its own: a relay on 127.0.0.1 and two made-up names, nothing on the real network")
	selftest := flag.Bool("selftest", false, "with -offline: send between the two test names without a window, print the times, and quit")
	inTray := flag.Bool("tray", false, "start in the tray, without the window (as the system starts it at sign-in)")
	notify := flag.Bool("notify", false, "with -offline: the system's notifications too, as Ona has without -offline")
	tour := flag.Bool("tour", false, "with -offline: show the window's main views one after another, saying each on standard output (for screenshots), and quit")
	newUI := flag.Bool("newui", web.NewByDefault, "the new interface (docs/ona-desktop-ui.md) if none is chosen yet in Settings, Appearance; -newui=false for the classic one")
	quit := flag.Bool("quit", false, "quit the Ona running for this data folder (the installer, before it replaces Ona)")
	flag.CommandLine.Parse(launchArgs(os.Args[1:]))
	if *dataDir != home {
		dataFlag = *dataDir
	}
	if *offline && *dataDir == home {
		*dataDir += "-offline"
	}
	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		fail(err)
	}

	// One copy at a time for a data folder: opening Ona again brings its
	// window forward (Wails ends the second copy here)
	d := &desktop{dataDir: *dataDir}
	sh := &shell{token: randomHex(32), native: randomHex(32), prefs: openPrefs(*dataDir), newByDefault: *newUI, write: d.write, wrote: d.wrote}
	d.sh = sh
	// Notifications register Ona with Windows (HKCU), so the offline test
	// has them only when asked
	var services []application.Service
	if !*offline || *notify {
		d.toasts = notifications.New()
		d.toasts.OnNotificationResponse(d.onToastClick)
		services = append(services, application.NewService(d.toasts))
	}
	folder := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(*dataDir))))
	instance := hex.EncodeToString(folder[:8])
	if runtime.GOOS != "windows" {
		// A D-Bus name there, whose parts can't start with a digit. Windows
		// keeps its own, which installers before this one ask to quit.
		instance = "d" + instance
	}
	app := application.New(application.Options{
		Name:     "Ona",
		Icon:     appIcon,
		Services: services,
		Assets:   application.AssetOptions{Handler: sh, DisableLogging: true},
		Windows: application.WindowsOptions{
			WebviewUserDataPath: filepath.Join(*dataDir, "webview"),
		},
		// As on the other systems: Ona quits when its window closes, unless
		// Settings keeps it in the menu bar. For macOS a hidden window is
		// closed, and write windows may be open, so Ona decides by itself
		// (keepOnClose)
		Mac: application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: false},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "io.github.galetaire.ona." + instance,
			OnSecondInstanceLaunch: func(second application.SecondInstanceData) {
				if slices.Contains(second.Args, "-quit") {
					log.Print("quitting, as asked by another copy (the installer)")
					d.quit()
					return
				}
				if d.window != nil {
					d.bringBack()
				}
			},
		},
	})
	d.app = app
	// -quit and no Ona running: nothing to do
	if *quit {
		return
	}
	// Only now, as the one copy: a second one would take the first's log
	startLog(*dataDir)

	key, err := cacheKey(*dataDir)
	if err != nil {
		fail(err)
	}
	var startTour func() // -tour, once the window is there
	cfg := onaapp.Config{DataDir: *dataDir, CacheKey: key, Token: sh.token, NativeToken: sh.native, App: "desktop", Head: []byte(pageHead + systemHead(thisSystem())),
		// Both interfaces are there; Settings' choice says which opens
		Page: web.Desktop(), Write: web.Write(), UsePage: sh.showsNew}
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
		if err := w.palWrites(context.Background(), "Hello from pal", "Ona on "+systemName+": this came from pal, through the relay on 127.0.0.1."); err != nil {
			log.Printf("pal couldn't write: %v", err)
		}
		sh.engine = w.engine
		if *tour {
			startTour = func() { go d.tour(w) }
		}
		// To see a notification: pal writes again once you've had time to
		// close the window
		if *notify {
			go func() {
				time.Sleep(45 * time.Second)
				if err := w.palWrites(context.Background(), "Lunch on Friday?", "pal again, a while later: this one should come as a notification."); err != nil {
					log.Printf("pal couldn't write again: %v", err)
				}
			}()
		}
	} else {
		ctx, stop := context.WithCancel(context.Background())
		defer stop()
		hdir := filepath.Join(*dataDir, "hns")
		os.MkdirAll(hdir, 0o700)
		onaapp.NetworkResolvers = networkResolvers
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
		// In the tray, if there's one to come back from; else minimised
		Hidden: *inTray && hasTray(),
		// The engine's token, once: the page keeps it as a cookie
		URL: "/?t=" + sh.token,
	}
	start, ok := loadPlace(*dataDir, placeFile, onScreen)
	if *inTray && !hasTray() {
		opts.StartState = application.WindowStateMinimised
	}
	if ok {
		applyPlace(&opts, start)
	} else {
		opts.InitialPosition = application.WindowCentered
		start = place{Width: opts.Width, Height: opts.Height}
	}
	window := app.Window.NewWithOptions(opts)
	d.window = window
	if startTour != nil {
		startTour()
	}
	keepPlace(*dataDir, placeFile, window, start)
	sh.sys = windowSystem{
		hwnd:     func() uintptr { return uintptr(window.NativeWindow()) },
		onWindow: application.InvokeSyncWithError,
		save: func(name string) (string, error) {
			return app.Dialog.SaveFile().SetFilename(name).CanCreateDirectories(true).AttachToWindow(window).PromptForSingleSelection()
		},
	}
	d.tray()
	d.systemMenus()
	d.keepOnClose()
	// Updates, never in the offline test (it stays off the real network)
	if !*offline && canUpdate() {
		sh.updates = newUpdater(func(path string) error {
			return installUpdate(path, func() { application.InvokeSync(d.quit) })
		})
		ctx, stop := context.WithCancel(context.Background())
		defer stop()
		go sh.updates.watch(ctx, func() bool { return sh.prefs.get().CheckUpdates })
	}
	if d.toasts != nil {
		ctx, stop := context.WithCancel(context.Background())
		defer stop()
		go watchMail(ctx, sh.engine, sh.prefs, d.notify)
	}
	log.Printf("window opening at %v", since())
	if err := app.Run(); err != nil {
		fail(err)
	}
}

// launchArgs: Ona's own flags, without what Windows adds when a
// notification's click starts it (-Embedding, -ToastActivated), or the
// Mac when Finder does (-psn_…)
func launchArgs(args []string) []string {
	var keep []string
	for _, a := range args {
		switch strings.ToLower(strings.TrimLeft(a, "-/")) {
		case "embedding", "toastactivated":
			continue
		}
		// What older Macs add when Finder opens an app
		if strings.HasPrefix(a, "-psn_") {
			continue
		}
		keep = append(keep, a)
	}
	return keep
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

// fail: a window may have no console to print to, so the system's own
// message too (showFailure)
func fail(err error) {
	log.Print(err)
	showFailure("Ona couldn't start.\n\n" + err.Error())
	os.Exit(1)
}
