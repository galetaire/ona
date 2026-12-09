#!/bin/sh
# Builds Ona for Windows' release into dist/: its installer, the program
# alone (Ona-X.Y.Z-standalone.exe) and SHA256SUMS. Runs on Linux (the
# release job, or Docker here) with Go and NSIS (makensis); Ona needs no C
# compiler, so Go cross-builds it.
#
#   cd apps/ona-desktop && sh build/release.sh
set -eu
cd "$(dirname "$0")/.."

VERSION=$(sed -n 's/^var version = "\([0-9.]*\)"$/\1/p' version.go)
[ -n "$VERSION" ] || { echo "version.go: no version" >&2; exit 1; }
echo "Ona for Windows $VERSION"

rm -rf dist
mkdir -p dist
# Its icon, manifest and version, linked into Ona.exe; the icon for the installer
go run ./build/syso -arch amd64 -ico dist/ona.ico
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w -H=windowsgui" -o dist/Ona.exe .
rm -f rsrc_windows_amd64.syso

# NSIS reads paths from the script's folder: the full path
makensis -V2 -DVERSION="$VERSION" -DDIST="$(pwd)/dist" build/installer.nsi
rm dist/ona.ico
# The program alone, beside the installer, for those who'd rather not install
mv dist/Ona.exe "dist/Ona-$VERSION-standalone.exe"

cd dist
sha256sum "Ona-$VERSION-setup.exe" "Ona-$VERSION-standalone.exe" > SHA256SUMS
cat SHA256SUMS
