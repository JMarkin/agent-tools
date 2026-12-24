{
  description = "Agent-facing CLI tools: jmdb, jget, jmmail";
  # Tag builds publish here, so consumers substitute instead of compiling.
  nixConfig = {
    extra-substituters = [ "https://jmarkin-agent-tools.cachix.org" ];
    extra-trusted-public-keys = [
      "jmarkin-agent-tools.cachix.org-1:8b3YSXkdglGAYBpp6WUj42WOEl3YjMxQ8TU/lMoCJAE="
    ];
  };
  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.05";
    flake-parts = {
      url = "github:hercules-ci/flake-parts";
      inputs.nixpkgs-lib.follows = "nixpkgs";
    };
  };

  outputs =
    inputs:
    inputs.flake-parts.lib.mkFlake { inherit inputs; } (
      { self, lib, ... }:
      {
        systems = [
          "x86_64-linux"
          "aarch64-linux"
          "aarch64-darwin"
        ];

        perSystem =
          { system, ... }:
          let
            stack = import ./stack.nix { inherit lib inputs; };
            shell = stack.shell or (_: { });
            mkShell = stack.mkShell or (p: p.mkShell);

            # jget needs yara-x on the link line, so the devShell overlay matters here.
            pkgs = import inputs.nixpkgs {
              inherit system;
              overlays = stack.overlays or [ ];
            };

            nixTools = with pkgs; [
              nixd
              nixpkgs-fmt
            ];
            version = self.shortRev or self.dirtyShortRev or "unstable";

            # One go.sum serves every tool, so every build shares this hash.
            # Refresh after a dependency change: nix build .#jmdb 2>&1 | grep 'got:'
            vendorHash = "sha256-T4q+NeBxpmlSdG+ZLle+uXzSzhSzlJi4WMPrTN0ytgU=";

            mk = args: pkgs.callPackage ./nix/package.nix ({ inherit version vendorHash; } // args);

            kitesurf = import ./jget/nix/kitesurf-image.nix;
            jgetLdflags = [
              "-s"
              "-w"
              "-X git.jmarkin.ru/jmarkin/agent-tools/jget/internal/cli.version=${version}"
              "-X git.jmarkin.ru/jmarkin/agent-tools/jget/internal/cli.kitesurfDigest=${kitesurf.imageDigest}"
              "-X git.jmarkin.ru/jmarkin/agent-tools/jget/internal/cli.kitesurfVersion=${kitesurf.version}"
              "-X git.jmarkin.ru/jmarkin/agent-tools/jget/internal/cli.kitesurfRef=${kitesurf.ref}"
            ];

            tools = {
              jmdb = mk {
                pname = "jmdb";
                ldflags = [
                  "-s"
                  "-w"
                  "-X git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/cli.Version=${version}"
                ];
                description = "Database CLI for AI agents: schema snapshot, queries, writes";
                homepage = "https://git.jmarkin.ru/jmarkin/jmdb";
                # The shipped recipe catalog is MIT, from dataegret/pg-utils.
                postInstallExtra = ''
                  install -Dm644 ${./jmdb/internal/cli/recipes/NOTICE} $out/share/jmdb/recipes/NOTICE
                '';
              };

              jmmail = mk {
                pname = "jmmail";
                ldflags = [
                  "-s"
                  "-w"
                  "-X git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/cli.Version=${version}"
                ];
                description = "Read-only mail CLI for AI agents: EWS + IMAP, offline cache";
                homepage = "https://git.jmarkin.ru/jmarkin/jmmail";
              };

              jconf = mk {
                pname = "jconf";
                extra.nativeCheckInputs = [ pkgs.gitMinimal ];
                description = "Agent-facing CLI for Confluence Server/Data Center: pages, comments, attachments, labels, CQL search";
                homepage = "https://git.jmarkin.ru/jmarkin/jconf";
                # The binary reports the flake revision, so `jconf version` names the build.
                ldflags = [
                  "-s"
                  "-w"
                  "-X git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/cli.version=${version}"
                ];
              };

              jget = mk {
                pname = "jget";
                description = "Turn any URL into agent-ready markdown";
                homepage = "https://git.jmarkin.ru/jmarkin/jget";
                ldflags = jgetLdflags;
                postInstallExtra = ''
                  # Engine identity is compiled in, so doctor can name it without booting.
                  $out/bin/jget version
                '';
                extra = {
                  # Why cgo: yara-x signature engine. pdf-oxide stays unwired: nixpkgs ships CLI only.
                  env.CGO_ENABLED = "1";
                  buildInputs = [ pkgs.yara-x ];
                  nativeBuildInputs = [
                    pkgs.pkg-config
                    pkgs.installShellFiles
                    pkgs.makeWrapper
                  ];
                  # The custom checkPhase already runs the full package tree.
                  preCheck = "";
                  # The suite is local-only (httptest); -vet=off and the -trimpath strip
                  # mirror what buildGoModule's own checkPhase does.
                  checkPhase = ''
                    runHook preCheck
                    export GOFLAGS=''${GOFLAGS//-trimpath/}
                    # Darwin builds intermittently miss the launcher stub's argv and pid files.
                    go test -vet=off ${lib.optionalString pkgs.stdenv.isDarwin "-skip='^TestLauncher(ArgvKeepsTheMachineIsolated|StopKillsASleepingStub)$'"} ./jget/... -count=1
                    runHook postCheck
                  '';
                  # The warm engine machine execs smolvm, so it belongs on the wrapped PATH.
                  postFixup = ''
                    wrapProgram $out/bin/jget --prefix PATH : ${lib.makeBinPath [ pkgs.smolvm ]}
                  '';
                };
              };
            };
          in
          {
            packages = tools // {
              # Builds the engine artifact on the host; it cannot run inside a Nix build.
              kitesurf-smolmachine = pkgs.callPackage ./jget/nix/kitesurf-smolmachine.nix { };
            };

            # The only cheap check: a drifted vendorHash fails here, not at install time.
            checks = tools;

            devShells.default = mkShell pkgs (
              {
                packages = nixTools ++ stack.packages pkgs;
              }
              // shell pkgs
            );
          };

        flake = {
          homeManagerModules = {
            jmdb = import ./nix/home-manager/jmdb.nix { inherit self; };
            jget = import ./nix/home-manager/jget.nix { inherit self; };
            jmmail = import ./nix/home-manager/jmmail.nix { inherit self; };
            jconf = import ./nix/home-manager/jconf.nix { inherit self; };
          };
          nixosModules = {
            jmdb = import ./nix/system/jmdb.nix { inherit self; };
            jmmail = import ./nix/system/jmmail.nix { inherit self; };
            jconf = import ./nix/system/jconf.nix { inherit self; };
          };
          darwinModules = {
            jmdb = import ./nix/system/jmdb.nix { inherit self; };
            jmmail = import ./nix/system/jmmail.nix { inherit self; };
            jconf = import ./nix/system/jconf.nix { inherit self; };
          };
        };
      }
    );
}
