Ona for Mac VERSION (beta): private mail between Handshake names, on your Mac. One app for Apple Silicon and Intel Macs, on macOS 12 Monterey and later.

**Fixed in this version:** what Ona tells you to add to your record after you upload a picture. It said a space would do, but only `;` works: with a space, people may not find your address or your inbox relays. If you added a picture, check that your record has a `;` just before `pic=`.

**Ona opens with its new interface:** folders, the list and the message side by side, tabs, a right-click menu, dragging to folders, sorting, a quick filter, and a window of its own to write in. Your mail, drafts and settings are the same.

**Prefer it as it was?** Settings (the cog, bottom left) → Appearance → Use the classic interface. If you had already gone back to the classic one, it stays.

**Install it:** download `Ona-VERSION.dmg`, check its SHA-256 against `SHA256SUMS` below, open it and drag Ona into Applications:

```
shasum -a 256 ~/Downloads/Ona-VERSION.dmg
```

**The first time you open it,** macOS says it can't check Ona for malicious software: this beta isn't signed with an Apple Developer ID yet. Click Done, then open System Settings → Privacy & Security, scroll down to "Ona was blocked", click **Open Anyway** and confirm with your password or Touch ID. macOS remembers it; you do this once. (On macOS 14 and earlier, Control-click Ona in Applications and choose Open instead.)

Open it from Applications, not from the disk image or Downloads: from there macOS runs a temporary copy, which can't update itself or open at login.

It keeps your mail and keys in `~/Library/Application Support/Ona`, and the key they're sealed under in your Keychain. Showing your secret key asks for Touch ID or your Mac's password. Ona's icon sits in the menu bar; it can open when you log in (Settings → Notifications).

**Updates:** Ona updates itself from Settings → Notifications → Updates, checking each update against Ona's signing key, and replaces itself in Applications. After an update, macOS may ask once whether Ona may use its key in your Keychain: click **Always Allow** (it asks because this beta isn't signed with a Developer ID).

To remove it, quit Ona from its menu bar icon and move Ona from Applications to the Bin (and `~/Library/Application Support/Ona` to remove your mail too). If you turned on opening at login, turn it off first, or remove `~/Library/LaunchAgents/io.github.galetaire.ona.plist`.
