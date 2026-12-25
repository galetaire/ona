# Ona for Mac: plan

A plan, 16 December 2026. The goal: **Ona for Windows and Linux, built for Mac**: the same window, engine and pages (`apps/ona-desktop`, [ona-desktop.md](ona-desktop.md)), with the system's own pieces given Mac equivalents, as Linux did ([ona-linux.md](ona-linux.md)).

## Decided (16 December 2026)

- **A .dmg** to drag Ona into Applications, on GitHub Releases, updating itself as the other two do: a manifest signed with Ona's key, the download's SHA-256 checked before it replaces Ona.app.
- **One universal app**, for Apple Silicon and Intel Macs.
- **Unsigned for now**, as the Windows beta is: no Apple Developer Program yet. Ona.app is signed ad hoc (Apple Silicon runs nothing unsigned), so macOS says it can't check Ona for malware: people allow it once in System Settings → Privacy & Security → **Open Anyway**, and the release notes say how. Signing and notarizing come later without changing the app (phase 5).
- **No Mac here.** GitHub's Mac machines build Ona and run its tests, and they're real Macs with a logged-in session: they can also open Ona's window in the offline test world, take screenshots and keep them with the run. That's how we see it until someone tries it on a real Mac (phase 4).
- **(18 December 2026) The first release is a beta before phase 4:** no Mac was found in time, and a whole update can only be tried once a release exists. Its notes say it has been tested on GitHub's Mac only and ask for issues.

## Where it stands

Almost everything compiles for Mac already: with Wails' C-free Mac backend (`GOOS=darwin CGO_ENABLED=0 go build -tags purego`, from Windows), the only names missing are the 20 each system gives in its own file (`main_windows.go` and friends, `system_linux.go`), from `defaultDataDir` to `thisSystem`. Ona for Mac is mostly one file, `system_darwin.go`, and its tests.

## The system's pieces, and the Mac's

| Windows / Linux | Mac |
|---|---|
| DPAPI / the Secret Service keep the cache key | The **Keychain** (a generic password, one per data folder). Unsigned, the Keychain ties the item to this build's signature, so after an update it asks once whether the new Ona may use it ("Always Allow"); signing removes that |
| Windows Hello / a confirmation before showing your key | **Touch ID, or your Mac's password** (LocalAuthentication's device-owner check): the real equivalent of Windows Hello |
| The window kept out of screenshots while the key shows | The same on Mac: the window's sharing type set to none. macOS 15.8's `screencapture` leaves it out (CI's screenshot) |
| A copied key kept out of clipboard history | On this Mac's clipboard only (not Universal Clipboard to your other devices), marked concealed and transient (`org.nspasteboard.ConcealedType`, `TransientType`, which clipboard managers respect), cleared a minute later unless something else was copied |
| Start with Windows / the autostart entry | **Open at login**: a launch agent of yours (`~/Library/LaunchAgents/io.github.galetaire.ona.plist`), starting Ona in the menu bar; macOS lists it in Login Items. Apple's `SMAppService` wants a signed app, so it waits for phase 5. Refused while macOS runs Ona from a temporary copy (opened from Downloads), which a restart removes |
| The tray | **The menu bar** icon (a template image, drawn in the menu bar's own colour); every Mac has one, so there's no fallback to need |
| — | **The app menu**: Ona, Edit (so ⌘C, ⌘V, ⌘X, ⌘A and ⌘Z work in the page) and Window; ⌘Q quits, ⌘W closes the window; clicking Ona in the Dock brings the window back |
| Notifications (Windows' toasts / D-Bus) | Apple's notification centre, which needs Ona as an app bundle with its ID (`io.github.galetaire.ona`); macOS asks once to allow them. To confirm on an unsigned app |
| The network's DNS servers | The system's resolvers (`scutil --dns`), `/etc/resolv.conf` as a fallback |
| Links opened in the browser | `open` |
| `%LOCALAPPDATA%\Ona` / `~/.local/share/ona` | `~/Library/Application Support/Ona` |
| The installer / the AppImage replaces Ona on update | Ona.app replaced in place: the update's zip unpacked in a hidden folder beside it, checked (Ona's ID, `codesign --verify --strict`), swapped in by renaming, then Ona reopens. Downloaded by Ona itself, it carries no quarantine mark, so no Open Anyway again. Refused while macOS runs Ona from a temporary copy (App Translocation): the message says to move it to Applications |
| "Ona couldn't start" | A Mac alert, and the log |

**The page's first request.** Linux's WebKit neither followed the engine's redirect nor kept its cookie under Wails' scheme, so the shell vouches for the window itself there (`followsRedirects`). Mac's WebKit is the same engine behind a different scheme handler; vouching works there too (phase 1).

**The pages.** They take the system's words from the shell (`window.OnaSystem`): "Touch ID or your Mac's password", "a key your Mac's Keychain keeps", "when you log in".

## Building

- Releases build on GitHub's Mac machines with Wails' usual Mac backend (cgo, Objective-C), where Apple's tools are: `lipo` joins the Apple Silicon and Intel builds, `codesign` signs ad hoc, `hdiutil` makes the .dmg.
- Day to day, from Windows: `GOOS=darwin CGO_ENABLED=0 go vet -tags purego .` checks Ona compiles for Mac in seconds.
- Ona.app: `Contents/MacOS/Ona`, `Contents/Info.plist` (its ID, version, minimum macOS, `LSUIElement` off), `Contents/Resources/Ona.icns` made from `icons/icon.svg` by `build/icons.py`.
- The lowest macOS: 12 Monterey, as Go needs (`MACOSX_DEPLOYMENT_TARGET`, the linker's minimum and `LSMinimumSystemVersion`).
- The release carries `Ona-X.Y.Z.dmg` for people and `Ona-X.Y.Z-mac.zip` (Ona.app alone) for updates, which unpack without mounting a disk image; the manifest (`ona-mac.json`, `internal/release`'s `release.Mac`) names the zip.
- CI (`.github/workflows/mac-release.yml`): a tag `mac-vX.Y.Z` (the desktop app's one version, `version.go`) tests, builds, checks the disk image, runs the self-test and the tour, signs the manifest and leaves a draft pre-release ("beta") with the .dmg, the zip, `SHA256SUMS`, `ona-mac.json` and its `.sig`, and the notes in `build/mac/release-notes.md` (checking the SHA-256, Open Anyway, the Keychain's question after an update). The updater takes pre-releases, so Ona for Mac finds its own updates.

## Phases

1. **It builds and opens: done (16 December 2026),** on branch `mac/phase-1`.
   - `system_darwin.go`: the data folder, links (`open`), DNS servers (`scutil --dns`, parsed by a test that runs on every system), the failure alert (`osascript`, the message passed as an argument), and stand-ins for phase 2's pieces. `desktop_darwin.go`: the menus (Ona with About, Hide and Quit; Edit; Window with Close) and the Dock's click bringing the window back. Closing the window quits Ona unless Settings keeps it in the menu bar, as on the other systems.
   - Ona.app (`build/mac/build.sh`): Apple Silicon and Intel builds joined with `lipo`, `Info.plist` (macOS 12 and later), `Ona.icns` (the artwork within Apple's 824-of-1024 margin), signed ad hoc, zipped.
   - `.github/workflows/mac-release.yml` on GitHub's Mac (macOS 15.8 Sequoia, Apple Silicon): the Go tests, the pages, the build, `-offline -selftest` (passed: 106 ms), then `-offline -tour` with `build/mac/tour.sh` taking a screenshot of each view. The screenshots showed the inbox (Requests 1), pal's message opened ("Ona on Mac: this came from pal"), a new message, Settings and its Notifications tab in the Mac's words; Ona's menus and its icon in the menu bar; the Dock icon.
   - Found on the way:
     - Wails runs the shell's scripts in the page (`ExecJS`) only once the page says "wails:runtime:ready", which Wails' own runtime does and Ona's pages, not loading it, never did. On the Mac the tour's steps never ran; on Windows and Linux a notification's click could only bring the window forward. The page head now says it, on every system.
     - The page's first request needed nothing new: the shell vouches for the window as on Linux (`followsRedirects` off).
     - The linker is told the same minimum macOS (12.0) as the compiler.
   - For phase 2's wording: Settings still says "the tray" where the Mac has the menu bar.
2. **The Mac pieces: done (16 December 2026),** on branch `mac/phase-2`.
   - `mac_darwin.go` asks macOS itself (cgo, Objective-C): the Keychain, Touch ID or the password (LocalAuthentication), the window's sharing type, the clipboard. `mac_nocgo_darwin.go` stands in for vetting from another system.
   - The cache key: Linux's code, now shared (`cachekey_unix.go`), over the Secret Service on Linux and the Keychain on the Mac (`keychain_darwin.go`); a file where neither answers.
   - Open at login: `startup_darwin.go`. The menu bar's icon: `icons/menubar.png`, a template made by `build/mac/menubar-icon.sh`. macOS is asked once whether Ona may notify, when it opens with notifications on, or before the first one.
   - Settings says "the menu bar" on the Mac (`window.OnaSystem.trayName`).
   - On GitHub's Mac: the Keychain (an item made, read, kept without its note, removed), the clipboard (concealed and transient, cleared only while unchanged), the launch agent's plist (`plutil`) and Touch ID's answers all tested; the tour's last screenshot, taken with the window hidden, shows the desktop where the window was.
   - Left for a real Mac (phase 4): Touch ID's own dialog, notifications and their clicks, the Keychain's question after an update, opening at login.
3. **Release: done (17 December 2026),** on branch `mac/phase-3`; no release made yet.
   - `build/mac/build.sh` makes the .dmg (16.9 MB for 0.1.15) and the zip (14.5 MB); the workflow mounts the .dmg and checks Ona.app in it and the link to Applications.
   - `update_darwin.go` replaces Ona.app; `update_unix.go` restarts Ona after an update on Linux and the Mac alike, waiting for the old one by asking the system (`kill 0`), since the Mac has no `/proc`.
   - On GitHub's Mac: the swap tested with stand-in apps (the newer one taken; another app, one changed after signing and a file that isn't a zip refused, Ona left as it was), and the wait for the old Ona.
   - Left for a real Mac (phase 4): a whole update, from Settings to the new Ona open; Open Anyway on the .dmg's Ona.
**Released: Ona for Mac 0.1.16 (beta), 18 December 2026,** a GitHub pre-release (`mac-v0.1.16`): `Ona-0.1.16.dmg` and `Ona-0.1.16-mac.zip`, their SHA-256 checked and the manifest's signature verified with OpenSSL against Ona's key before publishing. Since 0.1.17 (25 December 2026) Windows, Linux and Mac are released together.

4. **A real Mac,** after the beta (decided 18 December): the first person with a Mac (a friend, or a Mac rented by the hour) goes through the same list as Linux's phase 4: Open Anyway, the menu bar, notifications and their clicks, the Keychain, Touch ID, open at login, real mail. An update needs a second Mac release to update to.
5. **Later: signed and notarized,** with the Apple Developer Program: no Open Anyway, no Keychain question after updates. The app doesn't change; the release job signs with a Developer ID and sends Ona to Apple's notary.
