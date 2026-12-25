Ona for Windows VERSION: private mail between Handshake names, on your PC.

**New: another interface, in Settings → Appearance.** Folders, the list and the message side by side, tabs, a right-click menu, dragging to folders, sorting, a quick filter, and a window of its own to write in. Nothing changes until you choose it there, and the same page takes you back. Your mail, drafts and settings are the same in both.

**Mended:** "Create your keys", chosen while connecting Clau again, showed nothing.

**Install:** download `Ona-VERSION-setup.exe` and run it. It installs for you alone, without administrator rights, and keeps your mail and keys in `%LOCALAPPDATA%\Ona`. Already have Ona? It updates itself from Settings → Notifications → Updates.

**Or without installing:** `Ona-VERSION-standalone.exe` is the same Ona on its own: put it anywhere and open it. It has no Start menu shortcut or entry in Settings → Apps; delete it to remove it. Its Update button installs Ona properly, leaving the standalone file as it was.

**"Windows protected your PC":** this beta isn't code-signed yet, so Windows warns about it. Check the download's SHA-256 against `SHA256SUMS` below, then choose **More info → Run anyway**. In PowerShell:

```
Get-FileHash .\Ona-VERSION-setup.exe
```

Needs Windows 10 or 11 (64-bit) with Microsoft's WebView2 Runtime, which Windows 11 has.
