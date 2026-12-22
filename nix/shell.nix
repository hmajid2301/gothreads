{
  pkgs ? (
    let
      inherit (builtins) fetchTree fromJSON readFile;
      inherit ((fromJSON (readFile ./flake.lock)).nodes) nixpkgs gomod2nix;
    in
    import (fetchTree nixpkgs.locked) {
      overlays = [ (import "${fetchTree gomod2nix.locked}/overlay.nix") ];
    }
  ),
  mkGoEnv ? pkgs.mkGoEnv,
  gomod2nix ? pkgs.gomod2nix,
  devShellPackages,
  pre-commit-check,
  ...
}:
let
  goEnv = mkGoEnv { pwd = ../.; };
in
pkgs.mkShell {
  packages =
    devShellPackages
    ++ [
      goEnv
      gomod2nix
    ]
    ++ pre-commit-check.enabledPackages;

  shellHook = ''
    export PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1
    export PLAYWRIGHT_NODEJS_PATH="${pkgs.nodejs}/bin/node"
    export PLAYWRIGHT_DRIVER_PATH="${pkgs.playwright-driver}"
    export PLAYWRIGHT_CLI_PATH="${pkgs.playwright-driver}/cli.js"

    export PLAYWRIGHT_NIX_BROWSERS_PATH="${pkgs.playwright-driver.browsers}"
    export PLAYWRIGHT_BROWSERS_PATH="$PWD/.playwright-browsers"
    mkdir -p "$PLAYWRIGHT_BROWSERS_PATH"
    for browser_path in "$PLAYWRIGHT_NIX_BROWSERS_PATH"/*; do
      browser_name="$(basename "$browser_path")"
      ln -sfn "$browser_path" "$PLAYWRIGHT_BROWSERS_PATH/$browser_name"
      case "$browser_name" in
        chromium-*)
          ln -sfn "$browser_path" "$PLAYWRIGHT_BROWSERS_PATH/''${browser_name/chromium/chrome-for-testing}"
          ;;
      esac
    done

    chromium_executable="$(find "$PLAYWRIGHT_NIX_BROWSERS_PATH" -path '*/chrome-linux64/chrome' | head -n 1)"
    mkdir -p "$PWD/.playwright"
    if [ ! -f "$PWD/.playwright/cli.config.json" ] && [ -n "$chromium_executable" ]; then
      printf '{"browser":{"browserName":"chromium","launchOptions":{"executablePath":"%s"}}}\n' \
        "$chromium_executable" > "$PWD/.playwright/cli.config.json"
    fi

    export GOOSE_DRIVER=postgres
    export GOOSE_MIGRATION_DIR="internal/store/db/sqlc/migrations"

    export CGO_ENABLED=0

    ${pre-commit-check.shellHook}
  '';
}
