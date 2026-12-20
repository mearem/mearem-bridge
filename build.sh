#!/bin/sh
# Builds the hosts into ./bin. bridgev2 needs Go's json/v2 experiment and
# cgo (for SQLite); the Go version is go.mod's, which the toolchain fetches.
set -eu
cd "$(dirname "$0")"
VERSION=${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}
mkdir -p bin
for cmd in cmd/*/; do
  name=$(basename "$cmd")
  GOEXPERIMENT=jsonv2 CGO_ENABLED=1 go build -trimpath -ldflags "-s -w -X main.Version=$VERSION" -o "bin/$name" "./$cmd"
  echo "bin/$name"
done
