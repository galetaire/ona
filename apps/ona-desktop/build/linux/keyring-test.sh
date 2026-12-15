#!/bin/sh
# The keyring test (keyring_linux_test.go) against a GNOME Keyring of its
# own, in a D-Bus session of its own: never your keyring. Inside the build
# image, from apps/ona-desktop:
#   docker run --rm -v "$PWD/../..:/src" -w /src/apps/ona-desktop ona-linux-build sh build/linux/keyring-test.sh
set -e
command -v gnome-keyring-daemon >/dev/null || {
  apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends gnome-keyring dbus dbus-x11 >/dev/null
}
export HOME="$(mktemp -d)"
exec dbus-run-session -- sh -c '
  printf test | gnome-keyring-daemon --unlock --components=secrets >/dev/null
  ONA_KEYRING_TEST=1 go test -count=1 -run "TestCacheKeyInKeyring|TestCacheKeyLinux" -v . 2>&1 | grep -E "^(=== RUN|--- |ok|FAIL|PASS|\s+keyring)"
'
