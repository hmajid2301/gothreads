#!/usr/bin/env bash
# Re-downloads every /static/vendor/<pkg>@<ver>/... file referenced in base.templ from unpkg.
# Renovate bumps the version in the templ file, then this script fetches the matching build.
set -euo pipefail
templ_file=internal/transport/http/views/layouts/base.templ

fetch() {
  if command -v curl >/dev/null 2>&1; then
    curl -sSfL -o "$1" "$2"
  else
    nix run nixpkgs#curl -- -sSfL -o "$1" "$2"
  fi
}

rm -rf static/vendor
grep -oE '/static/vendor/[^"]+' "$templ_file" | while read -r path; do
  rel="${path#/static/vendor/}"
  mkdir -p "static/vendor/$(dirname "$rel")"
  fetch "static/vendor/$rel" "https://unpkg.com/$rel"
done
