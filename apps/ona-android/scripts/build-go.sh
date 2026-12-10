#!/bin/sh
# Runs inside golang:1.27-alpine (started by build-go.ps1), with this
# repository at /src. Tests the engine and builds it into the app.
set -e
cd /src/apps/ona-android/go
apk add --no-cache git nodejs >/dev/null

# IANA's TLD list, fresh: which names are ICANN's (looked up by the system)
mkdir -p ../app/src/main/assets
wget -qO /tmp/tlds.txt https://data.iana.org/TLD/tlds-alpha-by-domain.txt
count=$(grep -vc '^#' /tmp/tlds.txt)
[ "$count" -gt 1000 ] || { echo "only $count TLDs downloaded"; exit 1; }
mv /tmp/tlds.txt ../app/src/main/assets/icann-tlds.txt
echo "ICANN TLDs: $count"

go mod tidy
go vet ./...
gofmt -l . | sed "s/^/needs gofmt: /"
go test ./...
# The pages the engine serves: their scripts must parse (node reads them)
(cd /src/packages/ona-relay && CI=1 go test -count=1 ./web)

for pair in arm64:arm64-v8a amd64:x86_64; do
  out=../app/src/main/jniLibs/${pair#*:}
  mkdir -p "$out"
  CGO_ENABLED=0 GOOS=linux GOARCH=${pair%%:*} go build -trimpath -ldflags="-s -w" -o "$out/libonad.so" .
done
ls -l ../app/src/main/jniLibs/*/libonad.so
