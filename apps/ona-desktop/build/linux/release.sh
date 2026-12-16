#!/bin/sh
# Builds Ona for Linux's release into dist/: Ona-X.Y.Z-x86_64.AppImage and
# SHA256SUMS. Runs on Linux with Go, GTK 4's and WebKitGTK 6.0's dev
# packages and squashfs-tools: the build image (build/linux/Dockerfile) or
# the release job.
#
#   cd apps/ona-desktop && sh build/linux/release.sh
#
# The AppImage is the AppImage project's runtime (it opens the image with
# FUSE and starts Ona), pinned by its SHA-256, followed by a squashfs image
# of Ona's folder: the program, its .desktop entry and icon. It carries Ona
# alone and uses the system's GTK and WebKitGTK.
set -eu
cd "$(dirname "$0")/../.."

RUNTIME_URL=https://github.com/AppImage/type2-runtime/releases/download/20251108/runtime-x86_64
RUNTIME_SHA256=2fca8b443c92510f1483a883f60061ad09b46b978b2631c807cd873a47ec260d

VERSION=$(sed -n 's/^var version = "\([0-9.]*\)"$/\1/p' version.go)
[ -n "$VERSION" ] || { echo "version.go: no version" >&2; exit 1; }
echo "Ona for Linux $VERSION"
APPIMAGE="Ona-$VERSION-x86_64.AppImage"

# The runtime, downloaded once and checked every time
cache="${XDG_CACHE_HOME:-$HOME/.cache}/ona-build"
runtime="$cache/runtime-x86_64-20251108"
mkdir -p "$cache"
if ! echo "$RUNTIME_SHA256  $runtime" | sha256sum -c --status 2>/dev/null; then
  curl -fsSL --proto '=https' -o "$runtime.part" "$RUNTIME_URL"
  mv "$runtime.part" "$runtime"
fi
echo "$RUNTIME_SHA256  $runtime" | sha256sum -c --quiet

rm -rf dist
app=dist/AppDir
mkdir -p "$app/usr/bin"
go build -trimpath -ldflags="-s -w" -o "$app/usr/bin/ona" .
ln -s usr/bin/ona "$app/AppRun"
cp icons/icon256.png "$app/io.github.galetaire.ona.png"
ln -s io.github.galetaire.ona.png "$app/.DirIcon"
cat > "$app/io.github.galetaire.ona.desktop" <<DESKTOP
[Desktop Entry]
Type=Application
Name=Ona
Comment=Private mail between Handshake names
Exec=ona
Icon=io.github.galetaire.ona
Categories=Network;Email;
Terminal=false
X-AppImage-Version=$VERSION
DESKTOP

# Owned by root, timestamps at zero: the same source gives the same image
mksquashfs "$app" dist/ona.squashfs -root-owned -noappend -comp zstd -mkfs-time 0 -all-time 0 -quiet -no-progress
cat "$runtime" dist/ona.squashfs > "dist/$APPIMAGE"
chmod 755 "dist/$APPIMAGE"
rm -rf "$app" dist/ona.squashfs

cd dist
sha256sum "$APPIMAGE" > SHA256SUMS
cat SHA256SUMS
