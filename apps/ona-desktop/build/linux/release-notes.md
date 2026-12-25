Ona for Linux VERSION: private mail between Handshake names, on your Linux desktop.

**New: another interface, in Settings → Appearance.** Folders, the list and the message side by side, tabs, a right-click menu, dragging to folders, sorting, a quick filter, and a window of its own to write in. Nothing changes until you choose it there, and the same page takes you back. Your mail, drafts and settings are the same in both.

**Mended:** "Create your keys", chosen while connecting Clau again, showed nothing.

**Run it:** download `Ona-VERSION-x86_64.AppImage` into a folder of your own (such as `~/Applications`), check its SHA-256 against `SHA256SUMS` below, make it executable and open it:

```
sha256sum Ona-VERSION-x86_64.AppImage
chmod +x Ona-VERSION-x86_64.AppImage
./Ona-VERSION-x86_64.AppImage
```

It keeps your mail and keys in `~/.local/share/ona`, and the key they're sealed under in your desktop's keyring. It updates itself from Settings → Notifications → Updates, replacing the AppImage file where it is. To remove it, delete the file (and `~/.local/share/ona` to remove your mail too).

**Needs** a 64-bit (x86_64) desktop with GTK 4 and WebKitGTK 6.0, as Ubuntu 24.04, Debian 13 and Fedora 40 and later have (`libwebkitgtk-6.0-4` on Ubuntu and Debian, `webkitgtk6.0` on Fedora), and FUSE 3 (`fuse3`) to open AppImages. Ona's icon in the tray needs a desktop that shows tray icons: KDE, Xfce, Cinnamon and Ubuntu's GNOME do; plain GNOME needs the AppIndicator extension. Without one, closing Ona's window quits it.
