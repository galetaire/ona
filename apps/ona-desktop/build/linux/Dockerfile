# Ona for Linux's build: Ubuntu 24.04 with GTK 4, WebKitGTK 6.0 and Go
# (docs/ona-linux.md). From the repository's root:
#   docker build -t ona-linux-build apps/ona-desktop/build/linux
#   docker run --rm -v "$PWD:/src" -w /src/apps/ona-desktop ona-linux-build \
#     sh -c 'go test ./... && sh build/linux/release.sh'
# (the AppImage into dist/; sh build/linux/keyring-test.sh tests the keyring)
FROM golang:1.27 AS go
FROM ubuntu:24.04
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      build-essential pkg-config libgtk-4-dev libwebkitgtk-6.0-dev ca-certificates git curl squashfs-tools gnome-keyring dbus dbus-x11 \
 && rm -rf /var/lib/apt/lists/*
COPY --from=go /usr/local/go /usr/local/go
ENV PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=local
