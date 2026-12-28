#!/bin/sh
# Writes bin/THIRD-PARTY-NOTICES.txt: the licence of every Go module that is
# built into the hosts in ./bin (as `go version -m` lists them), for whoever
# distributes the programs to hand on with them. Run after ./build.sh.
set -eu
cd "$(dirname "$0")"
OUT=bin/THIRD-PARTY-NOTICES.txt
: > "$OUT"
missing=0
for module in $(go version -m bin/mearem-bridge-* | awk '$1 == "dep" || $1 == "=>" {print $2 "@" $3}' | sort -u); do
  dir=$(GOFLAGS=-mod=mod go mod download -json "$module" 2>/dev/null | sed -n 's/^[[:space:]]*"Dir": "\(.*\)",\{0,1\}$/\1/p')
  found=0
  if [ -n "$dir" ]; then
    for file in "$dir"/LICEN[SC]E* "$dir"/COPYING* "$dir"/NOTICE* "$dir"/UNLICENSE*; do
      [ -f "$file" ] || continue
      found=1
      printf '%s\n%s (%s)\n%s\n' "================================================================================" \
        "$module" "$(basename "$file")" "================================================================================" >> "$OUT"
      cat "$file" >> "$OUT"
      printf '\n' >> "$OUT"
    done
  fi
  # One module is known to carry no licence file, and is built in all the
  # same (decided 2026-12-27): Instagram's connector needs it. It is Beeper's
  # copy of part of golang.org/x/crypto. Most of its files say "Copyright The
  # Go Authors", "a BSD-style license that can be found in the LICENSE file",
  # which is x/crypto's and is given here for them; two that Beeper added say
  # nothing, and that is said too. Named one by one: any other module
  # without a licence still stops this.
  case "$module" in
    github.com/beeper/poly1305@*)
      go_licence=$(go list -m -f '{{.Dir}}' golang.org/x/crypto)/LICENSE
      if [ "$found" = 0 ] && [ -n "$dir" ] && [ -f "$go_licence" ]; then
        found=1
        printf '%s\n%s\n%s\n' "================================================================================" \
          "$module (no licence file of its own)" "================================================================================" >> "$OUT"
        printf '%s\n\n' "This module is published without a licence file. Its files that carry a notice say \"Copyright The Go Authors\" and name the BSD-style licence of golang.org/x/crypto, which follows. These files of it carry no notice:" >> "$OUT"
        (cd "$dir" && grep -rL --include='*.go' --include='*.s' 'The Go Authors' . | sed 's|^\./|  |' | sort) >> "$OUT"
        printf '\n' >> "$OUT"
        cat "$go_licence" >> "$OUT"
        printf '\n' >> "$OUT"
      fi ;;
  esac
  if [ "$found" = 0 ]; then
    echo "no licence file found for $module" >&2
    missing=1
  fi
done
echo "$OUT: $(grep -c '^=\{80\}$' "$OUT" | awk '{print $1 / 2}') licence files"
exit $missing
