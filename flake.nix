{
  description = "DeltaRhoPay dev environment";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs = { nixpkgs, ... }:
    let
      # chromium in nixpkgs is Linux-only
      forAllSystems = nixpkgs.lib.genAttrs [ "x86_64-linux" "aarch64-linux" ];
    in {
      devShells = forAllSystems (system:
        let pkgs = nixpkgs.legacyPackages.${system};
        in {
          default = pkgs.mkShell {
            packages = with pkgs; [
              go
              gcc # cgo for mattn/go-sqlite3
              air
              sqlite
              bun
              chromium # used by whatsapp-web.js / puppeteer
            ];

            CGO_ENABLED = "1";
            PUPPETEER_EXECUTABLE_PATH = "${pkgs.chromium}/bin/chromium";
            PUPPETEER_SKIP_DOWNLOAD = "1";
          };
        });
    };
}
