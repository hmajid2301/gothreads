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
  goEnv = mkGoEnv { pwd = ./.; };
in
pkgs.mkShell {
  packages = devShellPackages ++ [
    goEnv
    gomod2nix
  ];

  shellHook = ''
    # Goose migration configuration
    export GOOSE_DRIVER=postgres
    export GOOSE_MIGRATION_DIR="internal/store/db/sqlc/migrations"

    # Go build configuration
    export CGO_ENABLED=0

    # Application configuration
    export GOTHREADS_LOG_LEVEL=debug
    export GOTHREADS_ENVIRONMENT=development
    export GOTHREADS_WEBSERVER_HOST=0.0.0.0
    export GOTHREADS_WEBSERVER_PORT=8567
    export GOTHREADS_DB_HOST=localhost
    export GOTHREADS_DB_PORT=5432
    export GOTHREADS_DB_USER=postgres
    export GOTHREADS_DB_PASSWORD=postgres
    export GOTHREADS_DB_NAME=gothreads
    export GOTHREADS_DB_SSL_MODE=disable

    # OAuth configuration
    export GOTHREADS_OAUTH_ISSUER_URL=http://localhost:8090/default/.well-known/openid-configuration
    export GOTHREADS_OAUTH_CLIENT_ID=debugger
    export GOTHREADS_OAUTH_CLIENT_SECRET=secret
  '';
}
