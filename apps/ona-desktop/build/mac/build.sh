#!/bin/sh
# Builds Ona for Mac into dist/: Ona.app, one universal app (Apple Silicon
# and Intel) signed ad hoc, zipped as Ona-X.Y.Z-mac.zip, and SHA256SUMS.
# Runs on a Mac with Go and Xcode's command line tools (GitHub's Mac
# machines): Wails' Mac backend is Objective-C, through cgo.
#
#   cd apps/ona-desktop && sh build/mac/build.sh
set -eu
cd "$(dirname "$0")/../.."

VERSION=$(sed -n 's/^var version = "\([0-9.]*\)"$/\1/p' version.go)
[ -n "$VERSION" ] || { echo "version.go: no version" >&2; exit 1; }
echo "Ona for Mac $VERSION"

rm -rf dist
mkdir -p dist
# macOS 12 Monterey and later, as Go itself needs
export CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=12.0 CGO_LDFLAGS="-mmacosx-version-min=12.0"
for arch in arm64 amd64; do
  GOARCH=$arch go build -trimpath -ldflags="-s -w" -o "dist/ona-$arch" .
done

app=dist/Ona.app
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
lipo -create -output "$app/Contents/MacOS/Ona" dist/ona-arm64 dist/ona-amd64
rm dist/ona-arm64 dist/ona-amd64
cp icons/Ona.icns "$app/Contents/Resources/Ona.icns"
sed "s/VERSION/$VERSION/g" build/mac/Info.plist > "$app/Contents/Info.plist"
plutil -lint "$app/Contents/Info.plist"
printf 'APPL????' > "$app/Contents/PkgInfo"
# Signed ad hoc: Apple Silicon runs nothing unsigned. Not a Developer ID,
# so macOS still asks people to allow it once (docs/ona-mac.md)
codesign --force --sign - --identifier io.github.galetaire.ona "$app"
codesign --verify --strict --verbose=1 "$app"
echo "Architectures: $(lipo -archs "$app/Contents/MacOS/Ona")"

cd dist
ditto -c -k --keepParent Ona.app "Ona-$VERSION-mac.zip"
shasum -a 256 "Ona-$VERSION-mac.zip" > SHA256SUMS
cat SHA256SUMS
