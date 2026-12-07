#!/usr/bin/env bash
# Renovate post-upgrade hook for @playwright/cli: the Nix derivation pins the
# version and npmDepsHash, which go stale when package-lock.json changes.
# Runs outside the dev shell, because the dev shell can't build until this is fixed.
set -euo pipefail
version=$1
nix_file=nix/playwright-cli.nix
hash=$(nix run nixpkgs#prefetch-npm-deps -- nix/playwright-cli/package-lock.json)
sed -i \
  -e "s|version = \"[^\"]*\";|version = \"${version}\";|" \
  -e "s|npmDepsHash = \"[^\"]*\";|npmDepsHash = \"${hash}\";|" \
  "$nix_file"
