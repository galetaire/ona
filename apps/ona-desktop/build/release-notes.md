Ona for Windows VERSION: private mail between Handshake names, on your PC.

**Install:** download `Ona-VERSION-setup.exe` and run it. It installs for you alone, without administrator rights, and keeps your mail and keys in `%LOCALAPPDATA%\Ona`. Already have Ona? It updates itself from Settings → Notifications → Updates.

**"Windows protected your PC":** this beta isn't code-signed yet, so Windows warns about it. Check the download's SHA-256 against `SHA256SUMS` below, then choose **More info → Run anyway**. In PowerShell:

```
Get-FileHash .\Ona-VERSION-setup.exe
```

Needs Windows 10 or 11 (64-bit) with Microsoft's WebView2 Runtime, which Windows 11 has.
