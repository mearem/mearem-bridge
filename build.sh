#!/bin/sh
# Builds the hosts into ./bin. bridgev2 needs Go's json/v2 experiment and
# cgo (for SQLite, and for libsignal); the Go version is go.mod's, which the
# toolchain fetches.
set -eu
cd "$(dirname "$0")"
VERSION=${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}
mkdir -p bin
# Signal's connector links libsignal, a Rust library built from source the
# first time (libsignal.sh says what that needs): the others link nothing
# that is not Go or the system's.
LIBRARY_PATH="$(./libsignal.sh)${LIBRARY_PATH:+:$LIBRARY_PATH}"
export LIBRARY_PATH
for cmd in cmd/*/; do
  name=$(basename "$cmd")
  GOEXPERIMENT=jsonv2 CGO_ENABLED=1 go build -trimpath -ldflags "-s -w -X main.Version=$VERSION" -o "bin/$name" "./$cmd"
  echo "bin/$name"
done
