# syntax=docker/dockerfile:1
# Build Caddy with the forked caddy-pangolin plugin (including private HTTP
# resource support) and the Cloudflare DNS-01 provider, then drop the binary
# into the same hotio/caddy base image used by abs3ntdev/caddy-image.
FROM golang:1.27 AS builder

WORKDIR /src
RUN go install github.com/caddyserver/xcaddy/cmd/xcaddy@latest

COPY . .
RUN CGO_ENABLED=0 GOOS=linux "$(go env GOPATH)/bin/xcaddy" build v2.11.9 \
    --with github.com/abs3ntdev/caddy-pangolin=/src \
    --with github.com/caddy-dns/cloudflare

FROM ghcr.io/hotio/caddy:latest
COPY --from=builder /src/caddy /app/caddy
