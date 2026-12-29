#!/bin/sh
# Builds libsignal (github.com/signalapp/libsignal), which Signal's connector
# links, and prints the directory its static library is in: build.sh puts
# that on the linker's path, and so must whoever runs the tests
# (LIBRARY_PATH=$(./libsignal.sh)).
#
# The version is the one the connector was written against, which it names
# in pkg/libsignalgo/version.go and checks as it is linked. The source is
# Signal's own at that tag, and must be the commit written here: a new
# version of the connector stops this until its commit is written too.
#
# Needs Rust (rustup fetches the compiler libsignal names in its
# rust-toolchain), CMake, protoc and a C++ compiler. Built once and kept in
# LIBSIGNAL_CACHE (~/Library/Caches/mearem-bridge unless it is set); the
# first build takes some minutes.
set -eu
cd "$(dirname "$0")"

# libsignal's tag, and the commit it is.
PINNED="v0.109.3 ed4fb2a9f2d5b531db2bc16ecf047533aad185f1"

GOFLAGS=-mod=mod go mod download go.mau.fi/mautrix-signal
connector=$(go list -m -f '{{.Dir}}' go.mau.fi/mautrix-signal)
version=$(sed -n 's/.*signal_ffi_version_\([0-9]*\)_\([0-9]*\)_\([0-9]*\).*/v\1.\2.\3/p' "$connector/pkg/libsignalgo/version.go")
if [ "$version" != "${PINNED% *}" ]; then
  echo "The connector wants libsignal ${version:-of a version it does not name}, and the commit written in libsignal.sh is ${PINNED% *}'s." >&2
  exit 1
fi

cache=${LIBSIGNAL_CACHE:-$HOME/Library/Caches/mearem-bridge}
src="$cache/libsignal-$version"
out="$src/target/release"
if [ ! -f "$out/libsignal_ffi.a" ]; then
  if [ ! -d "$src/.git" ]; then
    mkdir -p "$cache"
    git -c advice.detachedHead=false clone --quiet --depth 1 --branch "$version" https://github.com/signalapp/libsignal.git "$src" >&2
  fi
  commit=$(git -C "$src" rev-parse HEAD)
  if [ "$commit" != "${PINNED#* }" ]; then
    echo "libsignal $version is $commit at Signal's, not ${PINNED#* }." >&2
    exit 1
  fi
  # As the connector's own build-rust.sh builds it. The oldest macOS it is
  # to run on is said to the C and C++ in it as well as to the Rust.
  (
    cd "$src"
    MACOSX_DEPLOYMENT_TARGET=${MACOSX_DEPLOYMENT_TARGET:-14.0} RUSTFLAGS="-Ctarget-feature=-crt-static" RUSTC_WRAPPER="" \
      cargo build --locked -p libsignal-ffi --profile=release >&2
  )
fi
echo "$out"
