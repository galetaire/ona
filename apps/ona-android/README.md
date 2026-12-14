# Ona for Android

Ona on your phone: private mail between Handshake names, over Nostr
(NIP-17). It's a Nostr app of its own. It reads your inbox relays and your
Ona relay directly, proves Handshake names from the chain itself, and signs
through Clau, a signer app such as Amber, or your own key. It doesn't go
through your Umbrel.

The plan and its reasons are in [docs/ona-android.md](../../docs/ona-android.md).

## How it works

- **The engine, `onad`** (`go/`), is the apps' shared engine
  (`packages/ona-app`, also run by the Windows app): Ona's inbox
  (`packages/ona-relay/ona`) plus ShakePortal's Handshake engine
  (`github.com/galetaire/ShakePortal/go/hns`), built as one static Linux
  program. The APK carries it as `libonad.so`, so Android installs it with
  the native libraries, the one place an app may run its own programs from.
- **The app** (`app/`, Kotlin, no libraries) starts `onad` and shows its
  page in a WebView. It's the same inbox page as on the Umbrel
  (`packages/ona-relay/web`), plus the Settings page
  (`packages/ona-relay/web/settings.html`, the Umbrel's too, shown as the
  phone's).
  - `onad` serves on `127.0.0.1`, on a port it picks, and only to whoever has
    the token the app made for it.
  - The app sends its startup settings on `onad`'s standard input, and
    closing that input stops it.
  - `Engine.kt` writes the phone's DNS servers to `dns.txt`, which `onad`
    reads at each lookup.
- **Your relay is the inbox's home.** Drafts, folders, the state synced with
  your other devices, the mail you send and your files are kept there. Ona
  finds it among the inbox relays your address lists (the first whose NIP-11
  says it's Ona), or you give it in Settings.
- **Or public relays, without a relay of your own** (`ona/publichome.go` in
  `packages/ona-relay`).
  Until Ona finds your relay, or when you choose them in Settings, it keeps
  all of that on public relays, encrypted to you: written to every one, read
  from all of them, with the newest of each draft and piece of state winning.
  Files go to the first public Blossom server that takes them. The usual ones
  are relay.primal.net, nos.lol and relay.snort.social, and
  blossom.primal.net and nostr.download. Public relays may drop old events,
  so your own relay is safer; Health check shows how much each one keeps.
- **Opened mail is cached,** AES-GCM encrypted with a random key that the
  Android Keystore wraps (`Keys.kt`). Clau opens each message once, and
  copying the app's files elsewhere doesn't open the cache.
- **New mail** is checked every 15 minutes, even with Ona closed
  (`CheckJob.kt`, JobScheduler). There's one notification per sender, and the
  lock screen only says "New mail".
- **Files.** Attaching opens Android's file picker. A file sent to you that
  isn't a picture is saved where you choose, with Android's Save dialog
  (`OnaFiles` in `MainActivity.kt`), as the Windows app does: a web view
  ignores the page's own download links. Pictures show in the message.
- **Health check,** in Settings: your key, your address and every inbox
  relay it lists, signing in to each, with how much of your mail each one
  keeps and whether any it had is gone.
- **Clau:** a `bunker://` link opens Ona and connects it, whether it was
  scanned with the camera or tapped. It can also be pasted in the page.
- **Or Amber** (any NIP-55 signer app), with the key on the phone.
  `onad` asks the app on its own pipes (a line `@nip55 {…}` on stdout, the
  answer on stdin), and `SignerApp.kt` asks the signer: in the background
  for what you told it to remember, or by opening it for you to approve
  while Ona is on the screen. The mail check only gets what's remembered.
- **Or your secret key** (nsec), kept by Ona itself: the simplest way, and
  the riskiest. `onad` seals it into `key.bin` with AES-GCM, under a key
  derived from the cache key, so it's never on disk in the clear. Settings
  can show it, so you can keep a copy, once you unlock with the phone's
  screen lock (fingerprint, face, PIN, pattern or password), and forget it.
- **Or new keys**, for someone without any: "Create your keys" on the
  welcome screen. `onad` makes the pair with go-nostr's `GeneratePrivateKey`
  (`crypto/rand`, the kernel's getrandom) and keeps nothing until you tick
  that you've kept your secret key and start; then it's kept like a pasted
  nsec. While a secret key is on the screen, the window is `FLAG_SECURE`
  (no screenshots, recordings or recent-apps preview), and Copy puts it on
  the clipboard marked sensitive (`OnaSecret` in `MainActivity.kt`), cleared
  a minute later if Ona is in front.

Whichever way you chose last (Clau, a signer app, or your secret key, pasted
or new) is used, and choosing one forgets the others. Settings starts with
your public key, as an npub and in hex, each with a Copy button: the npub to
give people, the hex for the `pk=` of your name's record.

## Building

You need:

- Docker, for the Go engine;
- the Android SDK, and a JDK 17 or newer (Android Studio's `jbr` works).

Then, from this folder:

```powershell
.\scripts\build-go.ps1
```

```powershell
$env:JAVA_HOME = "C:\Program Files\Android\Android Studio\jbr"; .\gradlew assembleDebug
```

`build-go.ps1` runs `scripts/build-go.sh` in Docker. It fetches ICANN's list
of top-level domains (names on it are never looked up on Handshake), vets and
tests the engine, and builds it for arm64 phones and x86_64 emulators into
`app/src/main/jniLibs/`.

A release build is arm64 only and is signed with the key named in
`keystore.properties`. That file and the keystore are never committed.

## Publish on Zapstore

[Zapstore](https://zapstore.dev/) lists the app from its `android-v` GitHub
releases; `zapstore.yaml` holds the listing (text and `zapstore/icon.png`;
the release notes come from the GitHub release). The icon is a 512-pixel
picture of `icons/launcher.svg`: make it again whenever that drawing
changes. `scripts/zapstore.ps1` runs zsp, Zapstore's tool, in Docker; run it yourself in a terminal, from
this folder, since it asks for your Nostr signer:

- once, `.\scripts\zapstore.ps1`: the wizard, which proves the APK's signing
  key belongs to your Nostr key (it asks for `/keys/ona-android-release.p12`
  and its `storePassword`, from `ona-android-keystore.properties`);
- `.\scripts\zapstore.ps1 check`: what Zapstore would publish;
- after each Android release, `.\scripts\zapstore.ps1 publish`, then
  Approve on http://localhost:17008/.

## Testing without Clau

Debug builds only: a key in the app's files signs instead of Clau, the same
way `ONA_NSEC` does on the Umbrel. Use a throwaway key, never your own.

```powershell
Get-Content test-key.txt | adb shell "run-as io.github.galetaire.ona sh -c 'cat > files/test-key.txt'"
```

`test-key.txt` holds the throwaway key (its nsec, or hex). Then restart the
app.

In the emulator, a relay on your computer is at `ws://10.0.2.2:<port>` (or,
after `adb reverse tcp:<port> tcp:<port>`, at `ws://127.0.0.1:<port>`). Give
it in Settings, and run it with that key as its owner. Files on your computer
open only when they're yours or from someone you've accepted: Ona fetches
strangers' files only from public addresses. To try public-relay
mode without touching real public relays, list relays on your computer under
"Without a relay of your own" instead, and one of them as the file server
(`http://10.0.2.2:<port>`). To run the mail check at once:

```powershell
adb shell cmd jobscheduler run -f io.github.galetaire.ona 1
```

## Files

- `go/main.go`: startup, the loopback listener, and DNS from `dns.txt`.
- `packages/ona-app`, the engine shared with the Windows app:
  - `app.go`: what an app gives it (`onaapp.Config`).
  - `handshake.go`: `hns`, and `ona.Net` set to resolve Handshake names
    and check their certificates against TLSA records from the chain.
  - `engine.go`: the inbox with your relay or public relays as its home, the
    token, and the phone's own API (`/api/phone`). `engine_test.go` tests
    it, public relays included, against relays it starts itself;
    `nip55_test.go` and `nsec_test.go` test those two parts, and
    `setup_test.go` keeps every test off real relays.
  - `nip55.go`: a signer app such as Amber, asked through the app.
  - `nsec.go`: your secret key, sealed under the cache key, and which way
    of signing is used.
- `packages/ona-relay/ona/publichome.go`: public relays as the inbox's home, shared with the Umbrel.
- `app/src/main/java/io/github/galetaire/ona/`: `MainActivity.kt` (the
  screen), `Engine.kt` (running `onad`), `Keys.kt` (the cache key),
  `CheckJob.kt` (the 15-minute check), `SignerApp.kt` (Amber) and `Npub.kt`
  (public keys written as npubs).
- `icons/`: the drawings of the launcher icon (`launcher.svg`) and the
  notification icon (`notification.svg`). `scripts/svg2vector.py` makes the
  app's icons from them: the launcher icon's drawing, the whole logo for the
  screen while Ona starts, and the notification icon (its comments give the
  commands).
