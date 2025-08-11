{
  inputs = {
    nixpkgs.url = "github:nixos/nixpkgs?ref=nixos-25.05";
    mk.url = "github:x0k/mk";
  };
  outputs =
    {
      self,
      nixpkgs,
      mk,
    }:
    let
      system = "x86_64-linux";
      pkgs = import nixpkgs { inherit system; };
      mockery = pkgs.buildGoModule rec {
        pname = "mockery";
        version = "3.5.2";

        src = pkgs.fetchFromGitHub {
          owner = "vektra";
          repo = "mockery";
          rev = "v${version}";
          sha256 = "sha256-/OMUL/C/uUKT5GvEd3ylpS72XfGTnD+J7EuOR1LovB0=";
        };

        ldflags = [
          "-s"
          "-w"
          "-X"
          "github.com/vektra/mockery/v${nixpkgs.lib.versions.major version}/internal/logging.SemVer=v${version}"
        ];

        env.CGO_ENABLED = false;

        proxyVendor = true;
        vendorHash = "sha256-PAJymNrl83knDXP9ukUbfEdtabE4+k16Ygzwvfu5ZR8=";

        subPackages = [ "." ];

        doCheck = false;
      };
    in
    {
      devShells.${system} = {
        default = pkgs.mkShell {
          env = {
            CGO_ENABLED = "0";
            GOEXPERIMENT = "synctest";
          };
          buildInputs = [
            mk.packages.${system}.default
            mockery
            pkgs.go
            pkgs.air
            pkgs.golangci-lint
          ];
        };
      };
    };
}
