#!/bin/sh
# Prints the CHANGELOG.md section of a version, e.g. `scripts/release-notes.sh 1.0.0`.
# Fails if there is none: a release must have its changes written down first.
set -eu
version="$1"
file="${2:-CHANGELOG.md}"
notes=$(awk -v v="$version" '
  index($0, "## [" v "]") == 1 { found = 1; next }
  found && /^## \[/ { exit }
  found { print }
' "$file")
if [ -z "$(printf '%s' "$notes" | tr -d '[:space:]')" ]; then
  echo "error: no \"## [$version]\" section in $file" >&2
  exit 1
fi
printf '%s\n' "$notes"
