#!/bin/sh
# The keyring test (keyring_linux_test.go) against a GNOME Keyring of its
# own, in a D-Bus session of its own: never your keyring. Inside the build
# image, from apps/ona-desktop:
#   docker run --rm -v "$PWD/../..:/src" -w /src/apps/ona-desktop ona-linux-build sh build/linux/keyring-test.sh
set -e
command -v gnome-keyring-daemon >/dev/null || {
  apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends gnome-keyring dbus dbus-x11 >/dev/null
}
# Go's caches stay where they were; the keyring gets a home of its own
export GOCACHE="$(go env GOCACHE)" GOMODCACHE="$(go env GOMODCACHE)"
export HOME="$(mktemp -d)"
exec dbus-run-session -- sh -c '
  printf test | gnome-keyring-daemon --unlock --components=secrets >/dev/null
  ONA_KEYRING_TEST=1 go test -count=1 -run "TestCacheKeyInKeyring|TestCacheKeyLinux" -v . > "$HOME/test.log" 2>&1
  status=$?
  grep -E "^(=== RUN|--- |ok|FAIL|PASS|\s+keyring)" "$HOME/test.log"
  exit $status
'
