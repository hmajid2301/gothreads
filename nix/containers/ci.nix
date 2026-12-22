{
  pkgs,
  myPackages,
  mkGoEnv,
  gomod2nix,
  ...
}:
let
  goEnv = mkGoEnv { pwd = ../../.; };
in
pkgs.dockerTools.buildImage {
  name = "gothreads-dev";
  tag = "latest";
  copyToRoot = pkgs.buildEnv {
    name = "root";
    pathsToLink = [ "/bin" ];
    paths =
      with pkgs;
      [
        coreutils
        gnugrep
        bash
        curl
        git
        goEnv
        gomod2nix

        docker
        docker-compose
        procps
        jq
        which
      ]
      ++ myPackages;
  };
  config = {
    Env = [
      "NIX_PAGER=cat"
      "USER=nobody"
      "SSL_CERT_FILE=${pkgs.cacert}/etc/ssl/certs/ca-bundle.crt"
      "SSL_CERT_DIR=${pkgs.cacert}/etc/ssl/certs/"
      "PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1"
      "PLAYWRIGHT_BROWSERS_PATH=${pkgs.playwright-driver.browsers}"
      "PLAYWRIGHT_NODEJS_PATH=${pkgs.nodejs}/bin/node"
      "PLAYWRIGHT_DRIVER_PATH=${pkgs.playwright-driver}"
      "PLAYWRIGHT_CLI_PATH=${pkgs.playwright-driver}/cli.js"
      "CGO_ENABLED=0"
    ];
  };
}
