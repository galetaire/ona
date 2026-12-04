# Ona's inbox relay. Pure Go (Badger store, no cgo), so it cross-builds for
# the Raspberry Pi: docker buildx build --platform linux/arm64,linux/amd64 .
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
COPY third_party ./third_party
RUN go mod download
COPY *.go *.html ./
COPY ona ./ona
COPY relay ./relay
COPY web ./web
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /ona-relay .

FROM alpine:3.22
# su-exec drops root after fixing ownership of the data folder; tini passes
# on the relay's exit code, so a restart for a new address (code 3) works
RUN apk add --no-cache su-exec tini
COPY --from=build /ona-relay /usr/local/bin/ona-relay
COPY entrypoint.sh /usr/local/bin/entrypoint.sh
RUN chmod 755 /usr/local/bin/entrypoint.sh
ENV ONA_DATA=/data \
    ONA_LISTEN=:4848 \
    ONA_ADMIN_LISTEN=:3000
# 4848: the relay (published, for Castell); 3000: the setup page (app proxy)
EXPOSE 3000 4848
VOLUME /data
ENTRYPOINT ["/sbin/tini", "--", "/usr/local/bin/entrypoint.sh"]
CMD ["ona-relay"]
