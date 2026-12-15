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
| A copied key kept out of clipboard history | The clipboard, cleared a minute later if it still holds the key. No mark keeps it out of clipboard managers' history (Wails can't set KDE's `x-kde-passwordManagerHint`), and the confirmation says so |
| Start with Windows (the Run key) | Ona's entry in `~/.config/autostart` (`io.github.galetaire.ona.desktop`, `$XDG_CONFIG_HOME`), starting the AppImage's file (`$APPIMAGE`) in the tray |
| The network's DNS servers, for the Handshake engine | `/etc/resolv.conf`, or systemd-resolved's real servers (`/run/systemd/resolve/resolv.conf`) behind its 127.0.0.53 stub |
| Links opened in the browser | `xdg-open` |
| "Ona couldn't start" message box | The log and standard error |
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

1. **It runs: done (15 December 2026).** The desktop app builds for Linux (`build/linux/Dockerfile`: Ubuntu 24.04, GTK 4.14, WebKitGTK 2.52, a 19 MB program), with what each system does in its own files (`*_windows.go`, `system_linux.go`) and stand-ins for phase 2's pieces. Windows' behaviour is unchanged and its tests pass; the same tests pass on Linux.
   - In WSLg, offline: `-selftest` passed (a draft 7 ms, sending 7 ms, pal reading it 21 ms); the window showed the inbox, pal's message in Requests, opened it, sent a reply typed in the window ("Sent to pal."), and opened Settings.
   - Found on the way:
     - Wails' one-copy lock is a D-Bus name on Linux, whose parts can't start with a digit: Linux's ID gets a letter in front (Windows keeps its own, which older installers ask to quit).
     - Wails serves the page through a custom scheme, and WebKitGTK neither follows the engine's redirect on the first request nor keeps its cookie. On Linux the shell serves the page on that first request itself, and vouches for the window's requests with the engine's token: only the window reaches the shell (no port, and no other page opens inside it). Android's engine is unchanged.
     - Under WSL, WebKit's GPU path drew a blank window: Ona draws in software there.
     - WSLg has no tray (no StatusNotifierWatcher), as expected: phase 2's fallback.
2. **The Linux pieces: done (15 December 2026).** DNS servers and links came in phase 1; now:
   - **The keyring** (`keyring_linux.go`): the cache key is a Secret Service item ("Ona: the key to your mail on this computer", one per data folder), and `cachekey.keyring` in the folder notes that it's there. If the note is there but the item is gone, Ona refuses and leaves the folder as it is, as on Windows for another account's DPAPI; an item whose note was lost is kept, never replaced. Where no Secret Service answers (WSL, a bare window manager), the key is a 0600 file and Settings says so. `build/linux/keyring-test.sh` runs the test against a GNOME Keyring of its own in Docker: passed.
   - **Showing your key:** a GTK question over the window, Cancel by default, saying that on Linux any program running as you could read the key and nothing keeps it out of screenshots. **Copying it:** the clipboard, cleared a minute later.
   - **Starting at sign-in:** the autostart entry above, its `Exec` quoted as the desktop-entry spec says.
   - **No tray** (no StatusNotifierWatcher): closing the window quits Ona, `-tray` starts it minimised instead of hidden, and Settings greys out the tray switch and says why.
   - **The pages:** the shell gives them `window.OnaSystem` (the system's name and words, whether there's a tray, whether Ona updates itself), and Settings and the inbox use it; without it they keep Windows' words, so the Umbrel and Android pages are unchanged. Linux hides Updates until phase 3.
   - In WSLg, offline: the question appeared, Cancel showed nothing, Show showed the test key, Copy copied it; Notifications said "when you sign in", the tray switch explained itself, the autostart entry was written, the key fell back to a file (no keyring in WSL), and closing the window quit Ona.
3. **Release:** the AppImage, updates, the release job, and its notes (checking the SHA-256, making it executable).
4. **A real Linux desktop** before the first release: the tray, notifications and their clicks, the keyring, an update.
