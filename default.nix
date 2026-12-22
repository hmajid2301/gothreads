{
  pkgs ? (
    let
      inherit (builtins) fetchTree fromJSON readFile;
      inherit ((fromJSON (readFile ./flake.lock)).nodes) nixpkgs gomod2nix;
    in
    import (fetchTree nixpkgs.locked) {
      overlays = [
        (import "${fetchTree gomod2nix.locked}/overlay.nix")
      ];
    }
  ),
  buildGoApplication ? pkgs.buildGoApplication,
  tailwindcss_4 ? pkgs.tailwindcss_4,
  version ? "dev",
  commit ? "unknown",
  buildDate ? "unknown",
}:
buildGoApplication {
  pname = "gothreads";
  inherit version;
  pwd = ./.;
  src = ./.;
  modules = ./gomod2nix.toml;
  doCheck = false;

  nativeBuildInputs = [ tailwindcss_4 ];

  # output.css is git-ignored and embedded via //go:embed static.
  preBuild = ''
    tailwindcss -i ./static/css/input.css -o ./static/css/output.css --minify
  '';

  ldflags = [
    "-s"
    "-w"
    "-X main.version=${version}"
    "-X main.commit=${commit}"
    "-X main.date=${buildDate}"
  ];

  postInstall = ''
    mkdir -p $out/migrations
    cp -r ${./internal/store/db/sqlc/migrations}/* $out/migrations/
  '';

  meta = {
    mainProgram = "gothreads";
  };
}
