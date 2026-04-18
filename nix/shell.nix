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
  packages = devShellPackages ++ [ goEnv gomod2nix ];

  shellHook = ''
    # Playwright configuration
    export PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1
    export PLAYWRIGHT_BROWSERS_PATH="${pkgs.playwright-driver.browsers}"
    export PLAYWRIGHT_NODEJS_PATH="${pkgs.nodejs}/bin/node"
    export PLAYWRIGHT_DRIVER_PATH="${pkgs.playwright-driver}"

    # Goose migration configuration
    export GOOSE_DRIVER=postgres
    export GOOSE_MIGRATION_DIR="internal/store/db/sqlc/migrations"

    # Go build configuration
    export CGO_ENABLED=0

    # Application configuration
    export GOTHREADS_LOG_LEVEL=debug
    export GOTHREADS_ENVIRONMENT=development
    export GOTHREADS_SERVER_HOST=0.0.0.0
    export GOTHREADS_SERVER_PORT=8567
    export GOTHREADS_DB_DATABASE_URL="postgres://postgres:postgres@localhost:5432/gothreads?sslmode=disable"

    # OAuth configuration
    export GOTHREADS_OAUTH_ISSUER_URL=http://localhost:8090/default
    export GOTHREADS_OAUTH_CLIENT_ID=default
    export GOTHREADS_OAUTH_CLIENT_SECRET=secret

    # S3/Storage configuration
    export GOTHREADS_S3_ENDPOINT=http://localhost:8333
    export GOTHREADS_S3_ACCESS_KEY=admin
    export GOTHREADS_S3_SECRET_KEY=admin123
    export GOTHREADS_S3_BUCKET=gothreads
    export GOTHREADS_S3_PUBLIC_URL=http://localhost:8333
    export GOTHREADS_S3_REGION=us-east-1

    # Other services
    export OLLAMA_URL=http://localhost:11434
    export REMBG_URL=http://localhost:5000
  '';
}
