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
  ...
}:
let
  goEnv = mkGoEnv { pwd = ../.; };
in
pkgs.mkShell {
  packages = devShellPackages ++ [
    goEnv
    gomod2nix
  ];

  shellHook = ''
    set -a
    source .env 2>/dev/null || true
    set +a

    export PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1
    export PLAYWRIGHT_BROWSERS_PATH="${pkgs.playwright-driver.browsers}"
    export PLAYWRIGHT_NODEJS_PATH="${pkgs.nodejs}/bin/node"
    export PLAYWRIGHT_DRIVER_PATH="${pkgs.playwright-driver}"

    export GOOSE_DRIVER=postgres
    export GOOSE_MIGRATION_DIR="internal/store/db/sqlc/migrations"

    export CGO_ENABLED=0
  '';
}
