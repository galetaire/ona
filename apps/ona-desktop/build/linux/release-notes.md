Ona for Linux VERSION: private mail between Handshake names, on your Linux desktop.

**Fixed in this version:** what Ona tells you to add to your record after you upload a picture. It said a space would do, but only `;` works: with a space, people may not find your address or your inbox relays. If you added a picture, check that your record has a `;` just before `pic=`.

**Ona opens with its new interface:** folders, the list and the message side by side, tabs, a right-click menu, dragging to folders, sorting, a quick filter, and a window of its own to write in. Your mail, drafts and settings are the same.

**Prefer it as it was?** Settings (the cog, bottom left) → Appearance → Use the classic interface. If you had already gone back to the classic one, it stays.

**Run it:** download `Ona-VERSION-x86_64.AppImage` into a folder of your own (such as `~/Applications`), check its SHA-256 against `SHA256SUMS` below, make it executable and open it:

```
sha256sum Ona-VERSION-x86_64.AppImage
chmod +x Ona-VERSION-x86_64.AppImage
./Ona-VERSION-x86_64.AppImage
```

It keeps your mail and keys in `~/.local/share/ona`, and the key they're sealed under in your desktop's keyring. It updates itself from Settings → Notifications → Updates, replacing the AppImage file where it is. To remove it, delete the file (and `~/.local/share/ona` to remove your mail too).

**Needs** a 64-bit (x86_64) desktop with GTK 4 and WebKitGTK 6.0, as Ubuntu 24.04, Debian 13 and Fedora 40 and later have (`libwebkitgtk-6.0-4` on Ubuntu and Debian, `webkitgtk6.0` on Fedora), and FUSE 3 (`fuse3`) to open AppImages. Ona's icon in the tray needs a desktop that shows tray icons: KDE, Xfce, Cinnamon and Ubuntu's GNOME do; plain GNOME needs the AppIndicator extension. Without one, closing Ona's window quits it.
