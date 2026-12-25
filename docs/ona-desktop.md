# Ona for Windows: architecture

A plan, December 2026. The goal: **Ona as a Windows desktop app**, looking and working like the Umbrel's Ona (the inbox at desktop width, Settings with its tabs), but standing on its own as the Android app does: it resolves Handshake names itself, talks to relays itself, and needs the Umbrel only if your relay or Clau lives there. Windows first; the same shell should later build for macOS and Linux.

## Spike results (9 December 2026)

The spike is in `apps/ona-desktop`: a Wails v3.1.0 window (WebView2) showing Ona's inbox page, with its API answered by `ona.Inbox` in the same process. To stay off the real network it runs a world of its own: a relay on 127.0.0.1, two throwaway keys and two made-up names, `me` and `pal`.

| Question | Result |
|---|---|
| Does the engine build for Windows? | Yes, unchanged: `package ona`, ShakePortal's `hns` and Wails, with `CGO_ENABLED=0` (no C compiler) |
| The `.exe`'s size | 19.2 MB (stripped), the engine, Handshake and the window together |
| Start-up | The window opens 36 ms after launch; the page asks for the inbox at 0.94 s (WebView2 starting) |
| Memory | The engine: 42 MB. WebView2 runs in its own processes, as for every app using it |
| The page in process, no port | Works: Wails' asset server takes Ona's `http.Handler`; the inbox, marks, drafts and sending went through it |
| Sending and reading (self-test, no window) | Save a draft 4 ms, send 7 ms, the other side reads it 21 ms, the answer comes back 20 ms |
| Sending from the window | A reply typed in the window: draft 2 ms, send 9 ms, "Sent to pal.", in Sent at once |
| Handshake headers, first sync | 24.6 s from the built-in checkpoint (18 days old), one peer |
| Handshake headers, later starts | 43 ms (the saved headers) |
| The page's look | The Umbrel's desktop layout as it is: folders, Requests with Accept, Delete and Block, the conversation, the writer |

**The key finding:** the Windows app needs no new engine and no port: the phone's engine, the shared page and a Go window are enough, in one 19 MB file. Wails v3 has been final since 1 November 2026 (v3.1.0), with a tray, notifications and one running copy built in.

What the spike also showed:
- **Settings was a 404:** the page linked to a settings page the desktop didn't have yet. Fixed in phase 3.
- **No way back:** the window has no Back, so a page that fails leaves you stuck. The desktop page must handle every link itself and open outside links in the browser (phase 5).

## The short version

- **The phone app already is a desktop app in disguise.** Its engine (`packages/ona-app` since phase 2) is plain Go: Ona's inbox (`package ona`), ShakePortal's Handshake engine (`hns`), your relay or public relays as the home, Clau or your nsec as the signer, and the inbox page served to a web view. Only a few pieces are Android's: the Keystore, Amber (NIP-55), the screen lock, notifications. The spike in `ona-android.md` already ran this engine on the PC.
- **So the Windows app is that engine plus a thin Windows shell**, both in Go, in one `.exe`: a WebView2 window showing the same inbox page, with the Windows equivalents of the Android pieces (DPAPI for the Keystore, Windows Hello for the screen lock, toasts for notifications, a tray icon for staying connected).
- **The work was mostly moving code, not writing it.** The engine moved out of `apps/ona-android/go` into a shared package both apps import (phase 2); the Windows-only code is small.

## What carries over

| Piece | Umbrel | Android | Windows |
|---|---|---|---|
| Inbox: NIP-17, folders, drafts, files, sync | `package ona` | same | same |
| Inbox page | `web/inbox.html`, with `web/shared.js` in it | same, `data-app="android"` | same, `data-app="desktop"`, Umbrel's desktop layout |
| Settings page | `web/settings.html` (tabs) | the same file, one page | the same file: the Umbrel's tabs with the phone's sections (below) |
| Handshake names | Dit (trusted resolver) | ShakePortal's `hns`, proven from the chain | same as Android |
| Relays' and files' certificates | DANE through Dit | DANE through `hns` | same as Android |
| Home (where your mail is kept) | this relay, or public relays | your relay over the network (`RelayHome`), or public relays (`PublicHome`) | same as Android |
| Signer | Clau, or your nsec (`key.json`) | Clau, Amber, or your nsec | Clau, or your nsec. Amber has no Windows version; Amber's own bunker links work through the Clau path |
| Keeping secrets | file readable only by Ona | Android Keystore | **DPAPI** (Windows' per-user data protection) |
| "Show your secret key" | — | screen lock (BiometricPrompt) | **Windows Hello** (the Windows password as a fallback is for later) |
| New mail | — | a check every 15 minutes (JobScheduler) | the app keeps running in the **tray**, connected; **toast** notifications |
| Packaging | Docker image, Umbrel store | APK, GitHub and Zapstore | installer `.exe` on GitHub, unsigned with its SHA-256 and a signed update manifest (MSIX, a signature and winget later) |

## The shell: how the window is made

The page needs a browser engine. Windows 10 and 11 ship **WebView2** (Edge's engine, kept up to date by Windows), so nothing has to be bundled.

| Option | What it is | Verdict |
|---|---|---|
| **Go + WebView2, through Wails (recommended, and used by the spike)** | Wails is a Go framework for desktop apps on the system web view. It gives the window, the tray icon, menus, one running copy, dialogs, notifications and an installer, on Windows, macOS and Linux | One language, one `.exe`; the engine runs in the same process. Wails v3 (final since November 2026) has the tray and notifications built in |
| Go + WebView2 directly (`go-webview2`, `systray`) | The same pieces, assembled by hand | The fallback if Wails gets in the way. More Windows code to own |
| Tauri (Rust) + the Go engine beside it | As Android does with Kotlin: a shell in another language running the engine | Mature, but a second language and toolchain for little gain |
| .NET (WinUI or WPF) + the Go engine beside it | The most direct access to Windows APIs | Best Windows integration, Windows-only, a second language |
| Electron | Chromium and Node in the app | ~150 MB and a second runtime. No |

### How the page reaches the engine

On Android the engine listens on loopback with a token in a cookie, and the web view loads `http://127.0.0.1:<port>`. On Windows there are two ways:

- **In process (preferred):** Wails' asset server takes any Go `http.Handler`, so the engine's handler answers the page's requests directly. No port is opened, so no other program on the PC can call the API, and no token is needed.
- **Loopback with a token (fallback):** exactly the phone's way, already proven, if the asset server mishandles something (downloads, uploads, long requests).

The spike used the first, and it worked; the second stays as the fallback.

## The engine, shared

Until phase 2 the phone's engine was `package main` in `apps/ona-android/go`: `engine.go` (the `/api/phone/*` API, switching home and signer), `handshake.go`, `nsec.go`, `nip55.go`, `main.go` (the stdin start-up line, the `@listening` line).

**Done in phase 2 (9 December 2026):** the engine is `packages/ona-app` (`package onaapp`, its own Go module), and the phone and the spike both run it.
- `onaapp.New(Config{DataDir, Lookup, CacheKey, Token, NativeToken, App, Bridge, Head})` opens it; `App` marks the page (`android`, `desktop`); `Bridge` is the phone's pipes for a signer app, nil on Windows; `Head` is what the app adds to the page's head.
- **No `Platform` interface was needed.** The engine already seals your secret key under the cache key the app passes in, so each app only supplies that key from its own store (the Keystore, DPAPI). Showing your key already goes through `NativeToken`, which the app sends after the device's unlock (BiometricPrompt, Windows Hello). Notifications stay in each app's shell.
- `apps/ona-android/go/main.go` is only the stdin start-up, the pipes and DNS from `dns.txt`. Its tests moved with the engine and pass from the new package; the rebuilt APK starts, syncs Handshake, and shows the inbox, the menu and Settings as before.
- The desktop spike signs in to the engine with its token as the phone's web view does (`/?t=<token>`, then a cookie), and that works in Wails' asset server too.

What the plan was (kept for the record; the interface in step 2 wasn't needed, see above):

1. **Move everything but the Android glue into a package**, say `packages/ona-app` (`package onaapp`): the engine, its API, the home and signer switching, Handshake, and keeping the nsec. The phone's tests move with it.
2. **Put the platform behind a small interface**, which each app fills in:
   ```go
   type Platform interface {
       // Seal and Open protect a secret (the cache key, the nsec) for this
       // user on this device: the Keystore on Android, DPAPI on Windows
       Seal(plain []byte) ([]byte, error)
       Open(sealed []byte) ([]byte, error)
       // Confirm asks the person at the device to prove it's them
       // (screen lock, Windows Hello) before showing the secret key
       Confirm(ctx context.Context, reason string) error
       // Notify shows new mail outside the app
       Notify(title, body, conversation string)
   }
   ```
   The phone fills these in with its existing Kotlin calls; Windows with Go.
3. **Keep the API's name for both apps:** `/api/phone/*` stays (and gains an alias `/api/app/*`), so the shared pages don't change.
4. `apps/ona-android/go/main.go` shrinks to the stdin protocol and NIP-55; `apps/ona-desktop` is the new app.

```
 Windows: Ona.exe (one process)
 ┌──────────────────────────────────────────────────────────────────┐
 │ Shell (Go, Wails): window (WebView2), tray, toasts, Windows Hello │
 │      │ http.Handler, in process (no port)                         │
 │ packages/ona-app: the engine (as on the phone)                    │
 │      Ona inbox (package ona) ── Handshake engine (hns)            │
 │      opened-mail cache and nsec, under a key DPAPI seals          │
 └───────┬───────────────────────┬─────────────────────┬────────────┘
         │ signs, decrypts       │ reads, sends        │ proofs, headers
         ▼                       ▼                     ▼
   Clau (NIP-46),          your relay, public     Handshake peers,
   or your nsec here       relays, recipients'    the names' own
                           relays                 nameservers
```

## The look: following the Umbrel

- **The inbox** is `web/inbox.html` with `data-app="desktop"`. At desktop width the page already is the Umbrel's layout: folders on the left, rows across the page, a conversation opened across it. The phone-only parts (the menu button, Write at the bottom right) stay off, as they are on the Umbrel. The desktop flavour only changes what the page offers about signing (Clau or your nsec, no Amber) and links to its own Settings.
- **Settings** follows the Umbrel's: the flat menu with *Back to inbox*, then tabs. Since phase 3 the Umbrel, the phone and the desktop share one page, `packages/ona-relay/web/settings.html`: every section is tagged with the flavours that show it (`data-only="umbrel"`, `"android desktop"`…), the Umbrel and the desktop show tabs, and the phone shows every section, one under the other.

  | Tab | From the Umbrel | From the phone |
  |---|---|---|
  | Settings | Your name, Signing in (with Sign out) | Your public key, Your secret key (Show, behind Windows Hello) |
  | Signature, Picture | same (the inbox page in a frame) | |
  | Relay | the tab's look | *Where your mail is kept*: your relay (found from your record, DANE), or public relays |
  | Health check | same | the phone's check (`CheckPhone`) |
  | Handshake | | whether the chain's headers are synced, and the verified block height (ShakePortal's `hns` doesn't report its peers) |

  What the desktop has now: Settings (your name, your public key, signing with Clau or your secret key, Show your secret key behind Windows Hello), Signature and Picture, Relay (where your mail is kept, your relay, public relays), Health check (the address check with what each relay keeps, and Handshake with its sync state, which the phone shows too) and, the desktop's own, Notifications (the tray, new mail, start with Windows, updates).
- **Windows touches:** the window remembers its size and place; the page's own shortcuts work as they do in the browser (`c` write, `/` search, `j`/`k` next and previous, `e` archive, `r` reply, `Esc` back; `Ctrl+B`, `Ctrl+I`, `Ctrl+K` while writing).

## Keys and secrets on Windows

- **DPAPI** (`CryptProtectData`, per user) seals the opened-mail cache key and your nsec, as the Keystore does on the phone. A copy of Ona's files on another PC, or another Windows user, can't open them. It doesn't stop a program running as you; nothing on a desktop does, which the page says as the phone's does.
- **Show your secret key** asks Windows Hello (face, fingerprint or PIN) first, through Windows' `UserConsentVerifier` (its interface for desktop apps, so the prompt sits over Ona's window). Where Hello isn't set up, Ona says how to set it up (a PIN is enough), as the phone asks for a screen lock; the Windows password prompt as a fallback is left for later. Like the phone, the page alone can't ask for the key: only the shell can, after the check. While the key is on the screen the window is kept out of screenshots, recordings and screen sharing; a copied key stays out of the clipboard history (Win+V) and the cloud clipboard, and is cleared a minute later.
- **Clau** works as it does on the phone: a bunker link, and Ona is one more app in Clau. They talk through the public relays the link names, so it works away from home too, as on the phone.
- **Create your keys** works as on the phone.

## Living on the desktop

- **Tray icon:** closing the window keeps Ona running in the tray, so mail arrives within seconds (the engine refreshes every 10 s while it runs). The tray menu: Open Ona, Write, Check for mail, Quit Ona. A choice in Settings to quit on close instead (done in phase 5).
- **Start with Windows:** off by default, a switch in Settings (the per-user Run key; MSIX's startup task if the Store comes).
- **Notifications:** a Windows toast per sender, with the sender's name and the subject only when the settings allow it (the phone's rule). Clicking it opens the conversation (done in phase 5).
- **One copy:** opening Ona again brings the running window forward (done in phase 4).
- **Links:** links in mail open in the default browser, never inside Ona (done in phase 4); `nostr:` and later `ona:` links could open Ona.
- **Files:** attachments are saved with Windows' Save dialog (done in phase 5); dropping files onto Write attaches them (the page takes drops).

## Data

Everything in `%LOCALAPPDATA%\Ona` (per user, not roaming): the inbox's state, the sealed cache and key, files, the Handshake headers (`hns\`), the settings; `apps/ona-desktop/README.md` lists every file. Uninstalling asks whether to keep it. The headers make later starts quick; a release refreshes ShakePortal's checkpoint, as on Android.

## Packaging, signing, updates

- **Build:** `GOOS=windows`, `amd64` (`arm64` parked), built with the Windows GUI flag (no console window). Ona needs no C compiler, so the release is cross-built on Linux (`build/release.sh`), by GitHub Actions after the tests pass on a Windows runner (`.github/workflows/windows-release.yml`).
- **Installer:** a per-user installer `.exe` made with NSIS (`build/installer.nsi`), installing to `%LOCALAPPDATA%\Programs\Ona` without asking for administrator rights; in the rare case the WebView2 runtime is missing, it says so and offers Microsoft's page. An **MSIX** for the Microsoft Store, which would also give Windows a proper app identity for toasts and start-up, is parked.
- **Signing:** unsigned apps get SmartScreen's "Windows protected your PC" warning, and Go programs are a common antivirus false positive; a signature reduces both. Ways, for an individual in Spain:
  - **The Microsoft Store:** it signs what it distributes; free for individual developers. Store review and the MSIX packaging are the cost.
  - **A code-signing certificate** from a certificate authority, kept on a token or in the CA's cloud signing service; Certum offers one for open-source developers at a low price. Its reputation with SmartScreen builds over downloads.
  - Microsoft's **Artifact Signing** (formerly Trusted Signing) is the cheap cloud option, but it appears closed to new individuals outside the US and Canada as of 2026.
  - For a first beta: unsigned, with the SHA-256 published beside each release. **Chosen (9 December 2026)** for the first beta: the release notes say what SmartScreen's warning looks like and how to check the SHA-256 before running it. A certificate or the Store can come later.
- **Updates:** Ona checks GitHub Releases for a newer version and shows it in Settings; downloading and installing is one click. The release's manifest is signed with a key built into the app, so a compromised download host can't push an update. The key's private half is the `ONA_WINDOWS_UPDATE_KEY` secret, with a copy kept off GitHub; losing it means a new key and a reinstall for everyone. **winget** (`winget install Ona`) once releases are signed.

## Testing

- The engine's Go tests keep running on Linux in CI, as today, now from the shared package.
- A Windows CI job runs the desktop's tests on Windows (DPAPI, the Run key, the shell's routes, updates) before each release build.
- The DPAPI and Hello code gets small tests that run only on Windows.
- The page is tested in the browser pane as now, with `data-app="desktop"`.
- Before each release: install on a clean Windows 11 VM, sign in with a test key, send to and receive from a second test identity on a test relay (not your real address), check a toast, the tray and an update.

## Phases

1. **Spike: done (9 December 2026),** see the results at the top.
2. **The shared engine: done (9 December 2026),** see *The engine, shared*. It ships with the next Android release, unchanged for its users.
3. **One settings page: done (9 December 2026).** `admin.html` and the phone's `setup.html` are one file, `web/settings.html`, with three flavours. Checked element by element against the old pages: the Umbrel's five tabs (light, dark, narrow) and the phone's page (light, dark) are the same, apart from "phone" now being a word the desktop changes to "computer". Its buttons were tried on a stand-in server, the phone's page on the emulator, and the desktop's in the spike's window with the real engine (the address check included).
4. **The Windows MVP: built (9 December 2026), a week of use next.** The window, the inbox, Settings (Relay, Signing in with Clau or nsec, Health check, Handshake), DPAPI, Show your secret key behind Windows Hello. Done when you use it for a week instead of the Umbrel's page.
   - `apps/ona-desktop` is now the app, not a spike: it keeps its files in `%LOCALAPPDATA%\Ona`, syncs Handshake headers and proves names itself, and runs one copy per data folder (opening it again brings the window forward). `-offline` keeps the spike's world of its own for trying it.
   - The cache key (and so the opened-mail cache and your secret key) is sealed with DPAPI in `cachekey.dpapi`; a folder sealed by another account or PC is refused rather than started over.
   - Windows Hello is called through WinRT's COM interfaces directly (Go has no WinRT bindings), polling the prompt's result.
   - The page's welcome screen offers Clau, your secret key and Create your keys, saying "this computer"; the engine says "computer" too.
   - Tested: Go tests for the shell's routes (Hello verified, cancelled and not set up; the page can't reach the key itself), DPAPI (sealed, reopened, a damaged seal refused) and the WinRT interface ID; the offline self-test with the DPAPI key; the window on the offline world, up to Windows Hello's prompt over it.
   - Settings shows Handshake's sync state and the verified block height, asked again every few seconds until synced.
   - The window opens where you left it (`window.json`): its size and place, or maximised, coming back to its place when restored; a place no longer on a screen is forgotten.
   - Links out of Ona (in mail, Clau's approval page) open in your browser or mail app, never inside the window: the page hands them to the app, which opens only `http`, `https` and `mailto` links, rebuilt by Go's parser first. Taken forward from phase 5, since the window has no Back.
   - Also tested: links refused for other schemes (`file:`, `javascript:`, a Windows path), the saved place (moved, maximised, restored, reopened), a second copy giving way to the first, and in the browser, a mail link handed to the app rather than opened.
   - What's left is a week of use.
5. **The desktop around it: done (9 December 2026).** Tray, notifications, start with Windows, one copy, links and files. Done when mail arrives as a toast with the window closed.
   - Ona's icon is in the tray, with Open Ona, Write, Check for mail and Quit Ona; a click brings the window back. Closing the window hides it while Settings' "Keep Ona in the tray when you close its window" is on (the default); off, closing quits.
   - Settings has "On this computer" (Windows only): keep in the tray, notify you of new mail, show who wrote and the subject, start Ona when you sign in to Windows. The app's choices are kept in `desktop.json`; starting with Windows is the per-user Run key's value alone (`"Ona.exe" -tray`, with `-data` when it isn't the usual folder), so Settings shows what Windows will do.
   - New mail as Windows notifications, by the phone's rule: one per sender for mail that isn't yours, from a blocked key, read or filed; "Request from" when nobody you know wrote; the first check only sets the mark. With "show who wrote" off it's one "New mail" saying how many. A click opens the newest message's conversation (from Settings too). While Ona runs, in the tray too, it ticks the inbox every 10 s.
   - Notifications register Ona with Windows (under `HKCU\Software\Classes`, by Wails' notifications service and go-toast), so `-offline` has them only with `-notify`. A click on an old notification when Ona isn't running starts it (Windows' `-Embedding` argument is ignored).
   - Files are saved with Windows' Save dialog: the app opens the file through the engine and writes it where you choose, with the sender's name made into one Windows takes (no folders, no reserved names or characters).
   - The window, the tray and Windows' notifications show Ona's wave, drawn from `ona.svg` (`icons/`). Since 0.1.10 its own drawing, `icons/icon.svg`, made into the PNGs by `build/icons.py`; since 0.1.12 the pages' logo is that drawing too. Windows keeps a shortcut's icon cached, and the taskbar button shows that copy, so after 0.1.12 the taskbar still showed the old wave; since 0.1.13 the installer asks Windows to refresh that cache (`SHChangeNotify`, `SHCNE_ASSOCCHANGED`).
   - Tested: Go tests for the notification rule, the Settings route (and that the page alone can change it), Save (a made-up id refused, the engine's error passed on, a file written, a cancelled dialog), safe file names, the Run key (on a test key of its own, deleted after) and Windows' launch arguments. In the window (offline): closing to the tray, the tray icon bringing it back, the switches, and closing with the tray off quitting Ona.
   - A notification with the window closed (offline, `-notify`, where pal writes again 45 s after start): Windows delivered each to Ona, and the notification centre lists them under Ona ("Request from pal", the subject). At first it didn't: Wails tells Windows an icon file it fills from the `.exe`'s icon, which Ona's `.exe` has none of yet, so Ona writes its wave there itself; the centre listed Ona once the file was there. With Do Not Disturb on, Windows shows no banner, only the centre. A click brings the running Ona's window back on that message's conversation (tried with Ona in the tray: "Lunch on Friday?" opened pal's conversation). Still to see: a click when Ona isn't running, which starts it.
   - Before a real install, the test registration should be deleted (`HKCU\Software\Classes\AppUserModelId\Ona` and go-toast's activator `CLSID`, which point at a test build): go-toast never overwrites them. (Phase 6: Ona's own activator is rewritten on each start, so an installed Ona takes over; go-toast's isn't the one Ona's app ID names.)
   - Not yet seen either: the tray's menu (a right-click), the Run key for real, and the Save dialog with a real file (the offline relay serves no files). The `.exe` has no icon of its own yet; that comes with the installer in phase 6 (done).
6. **Release: under way (9 December 2026).** Installer, signing, update check, CI, the first release on GitHub, then winget. Done when a clean Windows 11 installs it from the release without warnings you can't explain.
   - `Ona.exe` carries its icon, version (from `version.go`), publisher and a manifest (Windows 10 and later, per-monitor DPI, long paths), written by `build/syso` with `tc-hib/winres`, the library Wails' own tool uses. With the icon in the `.exe`, notifications have theirs without the phase 5 workaround (kept for older builds' registrations).
   - `Ona.exe -quit` asks the running Ona to quit (through Wails' one-copy channel), so the installer can replace it; with no Ona running it does nothing. A second copy no longer truncates the first's log.
   - The installer (`build/installer.nsi`, NSIS 3): per user, no administrator rights, a Start menu shortcut, an entry in Settings → Apps; it asks a running Ona to quit and waits for its file. The uninstaller removes Ona, the shortcut, the start-with-Windows value and the notification registration (go-toast's activator only when it's Ona's, since other apps share its ID), and asks before deleting `%LOCALAPPDATA%\Ona`, No by default, saying your secret key would go with it.
   - Updates (`update.go`, `internal/release`): each release carries `ona-windows.json` (version, installer name, SHA-256, size) and its Ed25519 signature. Ona asks GitHub a minute after start and daily (Settings: "Check for updates every day", on by default; never with `-offline`), believes only a manifest Ona's key signed for the release's own tag, and on "Update" downloads the installer, checks its size and SHA-256, runs it and quits. Settings → Notifications → Updates shows the version, Check now, and Update with a link to what's new. (Settings' desktop-only parts, "On this computer" and Updates, moved to their own Notifications tab under Health check, 9 December 2026.)
   - The key was made once with `build/updatekey`, its private half written to `%USERPROFILE%\.ona-release\windows-update.key` (outside the repo, never printed); `build/manifest` signs in the release job and checks the signature against Ona's key before keeping it.
   - CI: a tag `windows-vX.Y.Z` (it must match `version.go`) tests on Windows, builds on Linux with NSIS, signs the manifest and leaves a draft release with the installer, the program alone (`Ona-X.Y.Z-standalone.exe`, from 0.1.3; plain `Ona.exe` before), `SHA256SUMS`, the manifest and its signature, and notes on SmartScreen's warning and checking the SHA-256 (`build/release-notes.md`). Publishing the draft is a person's step.
   - Tested: Go tests for signing (a changed byte, another key, a manifest naming another path refused; version order), the update check against a stand-in for GitHub (the newest Windows tag, drafts and the Umbrel's tags left alone, another key's release disbelieved, a changed installer never run) and the Settings route; the release built in Docker on Linux and signed with the real key; installed on this PC from the installer (shortcut, Apps entry, notifications' activator now the installed copy, the data carried over); Settings' Updates part in the window.
   - Released: 0.1.0 and 0.1.1 on GitHub, built by the release job (tests on Windows, build, signed manifest, draft), checked (SHA-256 sums, the manifest's signature with Ona's own code) and published; every release since the same way, up to 0.1.14 (the relay check in Health check, December 2026). Only the latest stays on the Releases page; the tags are kept.
   - An update end to end (9 December 2026): this PC's Ona 0.1.0, from the release, found 0.1.1 with Check now ("Ona 0.1.1 is out", What's new linked); Update downloaded and checked the installer, ran it and quit; the installer finished and reopened Ona as 0.1.1 (the release's file byte for byte, Settings → Apps 0.1.1, the data and choices kept). The downloaded installer was left in the temporary folder, so Ona now clears its old `ona-update-*` folders a minute after start.
   - Connecting Clau stayed on "Waiting for Clau…" for 3 minutes on a fresh install (9 December 2026). Ona sent "connect" only to the relays up when the first one was, usually `relay.primal.net`, and Clau hears nothing through primal (a ping through it went unanswered; through `nos.lol` and `relay.snort.social`, answered at once). A request still waiting now goes to each relay as it connects, once, and only every relay refusing ends it early; tested with a signer heard only on the slower of two relays, and on this PC (connected at once). Connecting Clau is logged now: its relays, their errors, an approval asked for, and the result. Shared code, so the Umbrel and Android have it with their next release.
   - Still to see: uninstalling; a clean Windows 11, with the browser download's SmartScreen warning.
7. **Linux, then macOS** from the same shell (Wails builds both; Keychain and the Secret Service in place of DPAPI). Linux: released since 0.1.15 (16 December 2026), [ona-linux.md](ona-linux.md). Mac: released as a beta since 0.1.16 (18 December 2026), awaiting a real Mac's check, [ona-mac.md](ona-mac.md). The Store (MSIX) and several names in one inbox: *parked*.

## The difficulties

| Difficulty | Why it's hard | Plan |
|---|---|---|
| The engine is `package main` | The phone's engine can't be imported | Done in phase 2 |
| SmartScreen and antivirus | Unsigned, new Go programs get warned about or quarantined | Signing (above), a stable publisher name, releases built only by CI |
| Windows APIs from Go | Hello and toasts are WinRT APIs, awkward from Go | Done: Wails' notifications; Hello through WinRT's COM interfaces directly (phase 4) |
| Being always on | A desktop app that keeps reading relays uses a little power and network | Only while the tray icon runs; Quit stops it; a setting to quit on close |
| The key on a PC | A PC is shared and runs more software than a phone | Clau recommended, as everywhere; DPAPI for the nsec; the page says plainly what it protects against |
| Three settings pages | The Umbrel, the phone and the desktop would drift | Phase 3: one page, three flavours |
| Wails' maturity | v3 was in beta for most of 2026 | Final since November (v3.1.0), and the spike ran on it; `go-webview2` by hand stays the fallback |

## Open questions for you

- **Windows on ARM** (Surface and other Snapdragon laptops): in the first release, or later? *Parked* for later (December 2026), with the Store.

Decided:

- **Signing:** unsigned for the first beta, with each file's SHA-256 published beside it (9 December 2026).
- **Closing the window:** it keeps Ona in the tray, with a Settings switch to quit instead (phase 5).
