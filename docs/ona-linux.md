# Ona for Linux: plan

A plan, 15 December 2026. The goal: **Ona for Windows, built for Linux**: the same window, engine and pages (`apps/ona-desktop`, [ona-desktop.md](ona-desktop.md)), with the Windows-only pieces given Linux equivalents. Mac follows, from the same shell.

## Decided (15 December 2026)

- **An AppImage**, one file for any distro, on GitHub Releases, updating itself as the Windows app does: a manifest signed with Ona's key, the file's SHA-256 checked before it replaces the old one.
- **Showing your secret key asks for a plain confirmation**, not a password: Linux has no Windows Hello, and polkit's password dialog needs a policy file installed as root, which an AppImage can't do. The page says plainly that on Linux any program running as you could read the key too.
- **Built and tried in Ubuntu 24.04 under WSL** on the Windows PC (WSLg shows Linux windows on Windows 11), then on a real Linux desktop before the first release, for the tray, notifications and the keyring as people will see them.

## What carries over

Almost everything. The engine (`packages/ona-app`), the pages, and most of the shell are plain Go and Wails, which builds for Linux:

- `shell.go` (the page's requests to the app), `update.go` (minus running an installer), `notify.go` (the phone's rule), `prefs.go`, `place.go`, `desktop.go` (tray and notifications through Wails), `world.go` (`-offline`).
- One copy at a time, the Save dialog, notifications and the tray come from Wails (D-Bus and GTK on Linux).

## The Windows-only pieces, and Linux's

| Windows (`*_windows.go`) | Linux |
|---|---|
| DPAPI seals the cache key (`cachekey.dpapi`) | The **Secret Service** (GNOME Keyring, KWallet) keeps it, over D-Bus. Where no keyring answers, a file only you can read (mode 0600), and Settings says so |
| Windows Hello before showing your key | A confirmation (decided above) |
| The window kept out of screenshots while the key shows | No equivalent on Linux (X11 or Wayland); the page says so |
| A copied key kept out of clipboard history | The clipboard, marked as a password for KDE's history (`x-kde-passwordManagerHint`), cleared a minute later |
| Start with Windows (the Run key) | `~/.config/autostart/ona.desktop`, through Wails' autostart |
| The network's DNS servers, for the Handshake engine | `/etc/resolv.conf`, or systemd-resolved's real servers (`/run/systemd/resolve/resolv.conf`) behind its 127.0.0.53 stub |
| Links opened in the browser | `xdg-open` |
| "Ona couldn't start" message box | The log and standard error, and a GTK message where the window can open |
| `%LOCALAPPDATA%\Ona` | `~/.local/share/ona` (`$XDG_DATA_HOME`) |
| The installer replaces Ona on update | The new AppImage replaces the running one's file (`$APPIMAGE`), then Ona restarts |

**The tray.** Wails shows it as a StatusNotifierItem. KDE, Xfce, Cinnamon and Ubuntu's GNOME show those; plain GNOME (Fedora's, Debian's) needs the AppIndicator extension. Where no tray is there, closing the window quits Ona, as with the tray switch off.

**The pages.** The desktop flavour says "Windows" in a few places (your key's protection, starting with Windows, Windows Hello, the version line). They'll name the system the app runs on.

## Building

- Wails' usual Linux backend: GTK 4 and WebKitGTK 6.0, through cgo, so it's built on Linux (Docker on this PC, `ubuntu-24.04` in CI), not cross-built like Windows. Wails' C-free backend (`purego`) is experimental; not for now.
- The AppImage carries Ona alone and uses the system's WebKitGTK, which current desktop distros have (Ubuntu 24.04 and later, among others): bundling WebKit would make it large and tie it to graphics drivers.
- amd64 first; arm64 (Raspberry Pi, ARM laptops) later.
- CI: a tag `linux-vX.Y.Z` tests, builds, signs the manifest and leaves a draft release, as for Windows.

## Phases

1. **It runs:** the desktop app builds for Linux with stand-ins for the Windows pieces, and `-offline` works in WSLg (the window, sending between `me` and `pal`, `-selftest`).
2. **The Linux pieces:** the keyring, the confirmation, autostart, DNS servers, links, the tray's fallback, and the pages' wording. Go tests for each, run in CI on Linux.
3. **Release:** the AppImage, updates, the release job, and its notes (checking the SHA-256, making it executable).
4. **A real Linux desktop** before the first release: the tray, notifications and their clicks, the keyring, an update.
