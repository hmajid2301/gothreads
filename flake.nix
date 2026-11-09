{
  description = "Development environment for Gothreads";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";

    playwright.url = "github:pietdevries94/playwright-web-flake/1.61.1";

    gomod2nix = {
      url = "github:nix-community/gomod2nix";
      inputs.nixpkgs.follows = "nixpkgs";
      inputs.flake-utils.follows = "flake-utils";
    };
  };

  outputs =
    {
      self,
      nixpkgs,
      flake-utils,
      gomod2nix,
      playwright,
      ...
    }:
    (flake-utils.lib.eachDefaultSystem (
      system:
      let
        overlay = final: prev: {
          inherit (playwright.packages.${system})
            playwright-test
            playwright-driver
            ;
          playwright-cli = final.callPackage ./nix/playwright-cli.nix { };
        };
        pkgs = import nixpkgs {
          inherit system;
          overlays = [ overlay ];
        };

        myPackages = with pkgs; [
          go

          golangci-lint
          gotestsum
          gocover-cobertura

          goose
          air
          go-task
          go-mockery

          playwright-driver
          playwright-cli

          tailwindcss_4
          templ
          sqlc
          rustywind

          concurrently
        ];

        devShellPackages = myPackages ++ [
          gomod2nix.packages.${system}.default
        ];

        buildDate =
          if self ? rev then builtins.substring 0 10 (self.lastModifiedDate or "1970-01-01") else "unknown";
      in
      rec {
        packages.default = pkgs.callPackage ./. {
          inherit (gomod2nix.legacyPackages.${system}) buildGoApplication;
          inherit buildDate;
          version = self.shortRev or "dev";
          commit = self.rev or "unknown";
        };

        packages.dev = packages.default;

        packages.prod = pkgs.callPackage ./. {
          inherit (gomod2nix.legacyPackages.${system}) buildGoApplication;
          inherit buildDate;
          version = "prod";
          commit = self.rev or "unknown";
          pname = "gothreads";
        };

        packages.container = pkgs.callPackage ./nix/containers/service.nix {
          package = packages.prod;
        };

        packages.container-dev = pkgs.callPackage ./nix/containers/service.nix {
          package = packages.dev;
          imageTag = "dev";
        };

        packages.container-ci = pkgs.callPackage ./nix/containers/ci.nix {
          inherit (gomod2nix.legacyPackages.${system}) mkGoEnv gomod2nix;
          inherit devShellPackages myPackages;
        };

        devShells.default = pkgs.callPackage ./nix/shell.nix {
          inherit (gomod2nix.legacyPackages.${system}) mkGoEnv gomod2nix;
          inherit devShellPackages;
        };
      }
    ))
    // {
      overlays.default = final: prev: {
        gothreads = final.callPackage ./default.nix {
          inherit (gomod2nix.legacyPackages.${final.system}) buildGoApplication;
          version = self.shortRev or "dev";
          commit = self.rev or "unknown";
          buildDate =
            if self ? rev then builtins.substring 0 10 (self.lastModifiedDate or "1970-01-01") else "unknown";
        };
        gothreads-dev = final.callPackage ./. {
          inherit (gomod2nix.legacyPackages.${final.system}) buildGoApplication;
          inherit (final.self) outputs;
          buildDate =
            if self ? rev then builtins.substring 0 10 (self.lastModifiedDate or "1970-01-01") else "unknown";
          version = self.shortRev or "dev";
          commit = self.rev or "unknown";
          pname = "gothreads-dev";
        };
      };

      nixosModules.default = import ./nix/module.nix;
    };
}
