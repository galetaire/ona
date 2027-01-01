Ona for Windows VERSION: private mail between Handshake names, on your PC.

**New in this version:** Ona can write to names whose Nostr record gives the key as an npub, as well as in hex. An npub typed wrong is ignored, never taken for someone else's key.

**Ona opens with its new interface:** folders, the list and the message side by side, tabs, a right-click menu, dragging to folders, sorting, a quick filter, and a window of its own to write in. Your mail, drafts and settings are the same.

**Prefer it as it was?** Settings (the cog, bottom left) → Appearance → Use the classic interface. If you had already gone back to the classic one, it stays.

**Install:** download `Ona-VERSION-setup.exe` and run it. It installs for you alone, without administrator rights, and keeps your mail and keys in `%LOCALAPPDATA%\Ona`. Already have Ona? It updates itself from Settings → Notifications → Updates.

**Or without installing:** `Ona-VERSION-standalone.exe` is the same Ona on its own: put it anywhere and open it. It has no Start menu shortcut or entry in Settings → Apps; delete it to remove it. Its Update button installs Ona properly, leaving the standalone file as it was.

**"Windows protected your PC":** this beta isn't code-signed yet, so Windows warns about it. Check the download's SHA-256 against `SHA256SUMS` below, then choose **More info → Run anyway**. In PowerShell:

```
Get-FileHash .\Ona-VERSION-setup.exe
```

Needs Windows 10 or 11 (64-bit) with Microsoft's WebView2 Runtime, which Windows 11 has.
