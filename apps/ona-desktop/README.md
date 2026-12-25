# Ona for Windows

Ona as a Windows app: a Wails v3 window (WebView2) showing Ona's inbox page,
its API answered in the same process by the apps' engine
(`packages/ona-app`, the same as the phone's), with no port opened. The plan
and its phases are in `docs/ona-desktop.md`.

| File | What it does |
|---|---|
| `main.go` | Start-up: the data folder, one copy at a time, Handshake, the engine, the window. It has both interfaces, today's and the new one (`docs/ona-desktop-ui.md`), whose pages are in `packages/ona-relay/web/`, shared with the Umbrel; Settings, Appearance chooses which opens |
| `dpapi_windows.go` | The engine's cache key, sealed with DPAPI for your Windows account |
| `hello_windows.go` | Windows Hello's prompt before Ona shows your secret key (WinRT's `UserConsentVerifier`) |
| `secret_windows.go` | The key kept out of screenshots while shown, and out of the clipboard history when copied |
| `shell.go` | What the page asks of the app, under `/app/`: your key (`window.OnaSecret`; only the app asks the engine for it, after Windows Hello), saving a file sent to you with Windows' Save dialog (`window.OnaFiles`), Settings' choices and updates, and links out of Ona, opened in your browser |
| `place.go`, `place_windows.go` | The window opens where you left it (`window.json`), or on screen if that monitor is gone |
| `desktop.go` | Ona's icon in the tray and its menu, closing to the tray, notifications' clicks |
| `notify.go` | New mail as Windows notifications, by the phone's rule |
| `write.go` | The new interface's write windows: one per message, brought forward if already open, closed once the page has kept the draft; quitting waits for them. Their size and place are in `write.json` |
| `prefs.go` | Settings' Notifications tab: the tray, new mail, start with Windows, updates; which interface you chose in Appearance; and how you left the new interface's window: layout, spacing, sizes, sorting (`desktop.json`) |
| `startup_windows.go` | Start with Windows: Ona's value in your account's Run key |
| `update.go` | Updates: asks GitHub's releases for a newer Ona, believes only a manifest signed with Ona's key, downloads and checks the installer, runs it |
| `version.go` | Ona for Windows' version, read by the build |
| `internal/release` | The release manifest, its Ed25519 signature and Ona's public key |
| `build/` | The release: the `.exe`'s resources (`syso`), the installer (`installer.nsi`), `release.sh`, the manifest's signing (`manifest`), the key maker (`updatekey`), the release notes |
| `icons/` | Ona's icon: the drawing (`icon.svg`), and the PNGs `build/icons.py` makes from it: `icon256.png` for the window, notifications, the `.exe` and the installer, `icon32.png` for the tray |
| `world.go` | `-offline`: a relay on 127.0.0.1 and two made-up names, `me` and `pal`, to try it without the real network |
| `resolvers_windows.go` | The DNS servers of the connections that are up, which the Handshake engine asks when its own nameservers don't answer (as on a network that lets devices reach only its resolver) |
| `icann-tlds.txt` | IANA's TLD list, built in (the same as the Android app's) |
| `shell_test.go`, `update_test.go` | The page's requests to the app, and updates against a stand-in for GitHub |
| `tour.go` | `-offline -tour`: shows each view in turn and says its name, for the screenshots GitHub's Mac takes |

Ona keeps its files in `%LOCALAPPDATA%\Ona` (or the folder `-data` names): the
inbox's state (`inbox.json`), where your mail is kept and how Ona signs
(`phone.json`, the engine's settings, named as on the phone; `signer.json` for
Clau), the sealed cache key (`cachekey.dpapi`), your secret key sealed under
it (`key.bin`), opened mail (`opened-<key>.bin`, encrypted), files sent and
received (`files\`), what Ona remembers about names, pictures and relays
(`names.json`, `names-checked.json`, `avatars.json`, `relays-kept.json`), the
Handshake headers (`hns\`), the window's place (`window.json`), the app's
choices (`desktop.json`), WebView2's own folder (`webview\`), and `ona.log`
(the last run's kept as `ona.old.log`). With `-offline`, the made-up names'
inboxes are in `me\` and `pal\`.

## Build and run

```
go test ./...
go build -trimpath -ldflags="-s -w -H=windowsgui" -o Ona.exe .
Ona.exe                       # your Ona
Ona.exe -offline              # the world of its own, in %LOCALAPPDATA%\Ona-offline
Ona.exe -offline -selftest    # sends between me and pal without a window
Ona.exe -offline -notify      # with Windows notifications (registers Ona with Windows); pal writes again after 45 s
Ona.exe -offline -newui       # the new interface, if Settings hasn't chosen one
Ona.exe -tray                 # in the tray, without the window (as Windows starts it)
Ona.exe -data <folder>        # another data folder
Ona.exe -quit                 # quits the Ona running for that data folder (the installer does, before replacing it)
```

`-newui` counts only for the copy that starts: if Ona is already running for
that data folder (look in the tray), opening it again brings its window
forward as it is. Quit it first, or use `-offline`, which runs beside it.

For the `.exe`'s icon and version, run `go run ./build/syso` first (it writes
`rsrc_windows_amd64.syso`, which `go build` links in).

`CGO_ENABLED=0` is enough: no C compiler. The app needs Windows 10 or 11 with
the WebView2 runtime, which Windows 11 has.

## Release

1. Raise `version` in `version.go` and commit.
2. Push a tag `windows-v` plus that version, e.g. `windows-v0.1.1`. The
   workflow tests on Windows, builds on Linux, signs the update manifest with
   the `ONA_WINDOWS_UPDATE_KEY` secret and leaves a draft release.
3. Check the draft (its files against `SHA256SUMS`, and the manifest's
   signature) and publish it. Installed Onas see it within a day, or at once
   with Settings → Notifications → Updates → Check now.

To build the release yourself (Linux or Docker, with Go and `nsis`):
`sh build/release.sh` writes `dist/` with the installer, the program alone
(`Ona-X.Y.Z-standalone.exe`) and `SHA256SUMS`.

## Linux (not released yet)

The same app builds for Linux as an AppImage (`docs/ona-linux.md`): what
Windows' own files do is in `system_linux.go`, `keyring_linux.go` and
`startup_linux.go`. It's built on Linux, with GTK 4's and WebKitGTK 6.0's dev
packages and `squashfs-tools`; on Windows, in Docker:

```
docker build -t ona-linux-build build/linux
docker run --rm -v "$PWD/../..:/src" -w /src/apps/ona-desktop ona-linux-build sh build/linux/release.sh
```

That writes `dist/Ona-X.Y.Z-x86_64.AppImage` and `SHA256SUMS`. A tag
`linux-v` plus `version.go`'s version runs `.github/workflows/linux-release.yml`,
which tests, builds, signs `ona-linux.json` with the same key and leaves a
draft release.
