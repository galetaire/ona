# Ona for Windows

Ona as a Windows app: a Wails v3 window (WebView2) showing Ona's inbox page,
its API answered in the same process by the apps' engine
(`packages/ona-app`, the same as the phone's), with no port opened. The plan
and its phases are in `docs/ona-desktop.md`.

| File | What it does |
|---|---|
| `main.go` | Start-up: the data folder, one copy at a time, Handshake, the engine, the window |
| `dpapi_windows.go` | The engine's cache key, sealed with DPAPI for your Windows account |
| `hello_windows.go` | Windows Hello's prompt before Ona shows your secret key (WinRT's `UserConsentVerifier`) |
| `secret_windows.go` | The key kept out of screenshots while shown, and out of the clipboard history when copied |
| `shell.go` | The page's `window.OnaSecret`, answered by the app: only it asks the engine for your key, after Windows Hello. Also links out of Ona, opened in your browser |
| `place.go` | The window opens where you left it (`window.json`) |
| `desktop.go` | Ona's icon in the tray and its menu, closing to the tray, notifications' clicks |
| `notify.go` | New mail as Windows notifications, by the phone's rule |
| `prefs.go` | Settings' Notifications tab: the tray, new mail, start with Windows, updates (`desktop.json`) |
| `startup_windows.go` | Start with Windows: Ona's value in your account's Run key |
| `update.go` | Updates: asks GitHub's releases for a newer Ona, believes only a manifest signed with Ona's key, downloads and checks the installer, runs it |
| `version.go` | Ona for Windows' version, read by the build |
| `internal/release` | The release manifest, its Ed25519 signature and Ona's public key |
| `build/` | The release: the `.exe`'s resources (`syso`), the installer (`installer.nsi`), `release.sh`, the manifest's signing (`manifest`), the key maker (`updatekey`), the release notes |
| `icons/` | Ona's icon: the drawing (`icon.svg`), and the PNGs `build/icons.py` makes from it: `icon256.png` for the window, notifications, the `.exe` and the installer, `icon32.png` for the tray |
| `world.go` | `-offline`: a relay on 127.0.0.1 and two made-up names, `me` and `pal`, to try it without the real network |
| `icann-tlds.txt` | IANA's TLD list, built in (the same as the Android app's) |

Ona keeps its files in `%LOCALAPPDATA%\Ona`: the inbox's state, the sealed
cache key (`cachekey.dpapi`), your sealed secret key, the Handshake headers
(`hns\`), the window's place (`window.json`), the app's choices
(`desktop.json`) and `ona.log`.

## Build and run

```
go test ./...
go build -trimpath -ldflags="-s -w -H=windowsgui" -o Ona.exe .
Ona.exe                       # your Ona
Ona.exe -offline              # the world of its own, in %LOCALAPPDATA%\Ona-offline
Ona.exe -offline -selftest    # sends between me and pal without a window
Ona.exe -offline -notify      # with Windows notifications (registers Ona with Windows); pal writes again after 45 s
Ona.exe -tray                 # in the tray, without the window (as Windows starts it)
```

For the `.exe`'s icon and version, run `go run ./build/syso` first (it writes
`rsrc_windows_amd64.syso`, which `go build` links in).

`CGO_ENABLED=0` is enough: no C compiler. The app needs Windows 10 or 11 with
the WebView2 runtime, which Windows 11 has.

## Release

1. Raise `version` in `version.go` and commit.
2. Push a tag `windows-v` plus that version, e.g. `windows-v0.1.1`. The
   workflow tests on Windows, builds on Linux, signs the update manifest with
   the `ONA_WINDOWS_UPDATE_KEY` secret and leaves a draft release.
3. Read the draft and publish it. Installed Onas see it within a day, or at
   once with Settings → Check now.

To build the release yourself (Linux or Docker, with Go and `nsis`):
`sh build/release.sh` writes `dist/` with the installer, the program alone
(`Ona-X.Y.Z-standalone.exe`) and `SHA256SUMS`.
