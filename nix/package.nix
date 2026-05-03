{ pkgs, src, root, buildDate ? "unknown", version ? "dev", commit ? "unknown", pname ? "gothreads" }:

let
  common = {
    pname = pname;
    version = version;

    src = src;
    modules = src + "/gomod2nix.toml";

    ldflags = [
      "-s"
      "-w"
      "-X main.version=${version}"
      "-X main.commit=${commit}"
      "-X main.date=${buildDate}"
    ];
  };
in

pkgs.buildGoApplication (common // {
  tags = [ "dev" ];
  pname = "${pname}-dev";
})

// {

  prod = pkgs.buildGoApplication (common // {
    pname = pname;
  });

}
