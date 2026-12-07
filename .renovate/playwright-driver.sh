#!/usr/bin/env bash
# Renovate post-upgrade hook for github.com/mxschmitt/playwright-go: each
# release requires one exact Playwright driver version, which the dev shell
# gets from the playwright-web-flake input. Point that input at the matching tag.
set -euo pipefail
version=v${1#v}
module=github.com/mxschmitt/playwright-go
dir=$(nix develop -c go mod download -json "${module}@${version}" | sed -n 's/^\s*"Dir": "\(.*\)",$/\1/p')
driver=$(sed -n 's/^\s*playwrightCliVersion\s*=\s*"\([^"]*\)".*/\1/p' "${dir}/run.go")
if [ -z "$driver" ]; then
  echo "failed to find playwrightCliVersion in ${dir}/run.go" >&2
  exit 1
fi
sed -i "s|github:pietdevries94/playwright-web-flake/[^\"]*\"|github:pietdevries94/playwright-web-flake/${driver}\"|" flake.nix
nix --extra-experimental-features 'nix-command flakes' flake update playwright
