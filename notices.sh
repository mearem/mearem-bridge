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
  if [ "$found" = 0 ]; then
    echo "no licence file found for $module" >&2
    missing=1
  fi
done
echo "$OUT: $(grep -c '^=\{80\}$' "$OUT" | awk '{print $1 / 2}') licence files"
exit $missing
