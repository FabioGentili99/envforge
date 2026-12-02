#!/bin/sh
# Prints the CHANGELOG.md section of a version, e.g. `scripts/release-notes.sh 1.0.0`.
# Fails if there is none: a release must have its changes written down first.
#
# Usage: release-notes.sh <version> [changelog] [link-base]
# With link-base (e.g. https://github.com/owner/repo/blob/v1.0.0/), relative links such
# as (docs/guide/README.md) are made absolute, since release pages are outside the repository.
# Link reference definitions ("[1.0.0]: https://...") are left out.
set -eu
version="$1"
file="${2:-CHANGELOG.md}"
base="${3:-}"
notes=$(awk -v v="$version" -v base="$base" '
  index($0, "## [" v "]") == 1 { found = 1; next }
  found && /^## \[/ { exit }
  found && /^\[[^]]+\]: / { next }
  found {
    if (base != "") {
      out = ""; line = $0
      while (match(line, /\]\([^)#][^)]*\)/)) {
        target = substr(line, RSTART + 2, RLENGTH - 3)
        if (target !~ /^[a-z]+:/) target = base target
        out = out substr(line, 1, RSTART - 1) "](" target ")"
        line = substr(line, RSTART + RLENGTH)
      }
      print out line
    } else print
  }
' "$file")
if [ -z "$(printf '%s' "$notes" | tr -d '[:space:]')" ]; then
  echo "error: no \"## [$version]\" section in $file" >&2
  exit 1
fi
printf '%s\n' "$notes"
