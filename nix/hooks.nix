{ pkgs }:
{
  golangci-lint = {
    enable = true;
    entry = "golangci-lint run --fix ./...";
    files = "\\.go$";
    language = "system";
    pass_filenames = false;
  };

  gofumpt = {
    enable = true;
    entry = "gofumpt -w";
    files = "\\.go$";
    language = "system";
  };

  templ-fmt = {
    enable = true;
    entry = "templ fmt";
    files = "\\.templ$";
    language = "system";
  };

  rustywind = {
    enable = true;
    entry = "rustywind --write";
    files = "\\.templ$";
    language = "system";
  };

  nixfmt = {
    enable = true;
    package = pkgs.nixfmt-rfc-style;
  };

  statix = {
    enable = true;
    package = pkgs.statix;
  };
}
