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
| `world.go` | `-offline`: a relay on 127.0.0.1 and two made-up names, `me` and `pal`, to try it without the real network |
| `icann-tlds.txt` | IANA's TLD list, built in (the same as the Android app's) |

Ona keeps its files in `%LOCALAPPDATA%\Ona`: the inbox's state, the sealed
cache key (`cachekey.dpapi`), your sealed secret key, the Handshake headers
(`hns\`), the window's place (`window.json`) and `ona.log`.

## Build and run

```
go test ./...
go build -trimpath -ldflags="-s -w -H=windowsgui" -o Ona.exe .
Ona.exe                       # your Ona
Ona.exe -offline              # the world of its own, in %LOCALAPPDATA%\Ona-offline
Ona.exe -offline -selftest    # sends between me and pal without a window
```

`CGO_ENABLED=0` is enough: no C compiler. The app needs Windows 10 or 11 with
the WebView2 runtime, which Windows 11 has.
