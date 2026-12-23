{ pkgs }:
{
  templ-fmt = {
    enable = true;
    entry = "templ fmt";
    files = "\\.templ$";
    language = "system";
    priority = 0;
  };

  rustywind = {
    enable = true;
    entry = "rustywind --write";
    files = "^internal/transport/http/views/.*\\.(templ|go)$";
    excludes = [ "_templ\\.go$" ];
    language = "system";
    priority = 1;
  };

  templ-generate = {
    enable = true;
    name = "templ generate";
    entry = "${pkgs.writeShellScript "templ-generate" ''
      for f in "$@"; do templ generate -f "$f"; done
    ''}";
    files = "\\.templ$";
    language = "system";
    priority = 2;
  };

  mockery = {
    enable = true;
    entry = "mockery";
    files = "(\\.go$|^\\.mockery\\.yaml$)";
    excludes = [
      "_templ\\.go$"
      "/mocks/"
    ];
    language = "system";
    pass_filenames = false;
    priority = 2;
  };

  sqlc = {
    enable = true;
    entry = "sqlc generate";
    files = "(^internal/store/db/sqlc/(queries|migrations)/|^sqlc\\.yaml$)";
    language = "system";
    pass_filenames = false;
    priority = 2;
  };

  gomod2nix = {
    enable = true;
    entry = "gomod2nix generate";
    files = "^go\\.(mod|sum)$";
    language = "system";
    pass_filenames = false;
    priority = 2;
  };

  golangci-lint = {
    enable = true;
    entry = "env CGO_ENABLED=0 golangci-lint run --fix ./...";
    files = "\\.go$";
    language = "system";
    pass_filenames = false;
    priority = 3;
  };

  nixfmt = {
    enable = true;
    package = pkgs.nixfmt;
  };

  statix = {
    enable = true;
    package = pkgs.statix;
  };
}
