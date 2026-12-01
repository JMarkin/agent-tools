# jget as a Nix package. Refresh vendorHash when go.mod changes:
#   nix build .#jget 2>&1 | grep 'got:'   -> paste the hash below
{
  lib,
  buildGoModule,
  pkg-config,
  yara-x,
  makeWrapper,
  installShellFiles,
  # The sandbox runtime the warm engine machine execs. Optional so a caller without
  # the smolvm overlay (nix/home-manager.nix) still builds the package.
  smolvm ? null,
  version ? "0.1.0",
  # Only settable from outside the sandbox: packing the artifact needs /dev/kvm.
  engineArtifact ? null,
}:
let
  kitesurf = import ./kitesurf-image.nix;
in
buildGoModule {
  pname = "jget";
  inherit version;

  src = lib.cleanSource ../.;

  # Why cgo: yara-x signature engine. pdf-oxide not wired: nixpkgs ships CLI only, no lib.
  env.CGO_ENABLED = "1";

  nativeBuildInputs = [ pkg-config installShellFiles ] ++ lib.optional (smolvm != null) makeWrapper;

  buildInputs = [ yara-x ];

  subPackages = [ "cmd/jget" ];

  # buildGoModule's checkPhase walks only `subPackages`; the suite is local-only (httptest),
  # so test every package. -vet=off and the -trimpath strip mirror that checkPhase.
  checkPhase = ''
    runHook preCheck
    export GOFLAGS=''${GOFLAGS//-trimpath/}
    go test -vet=off ./...

    runHook postCheck
  '';

  postInstall = ''
    # The agent skill ships with the binary so its instructions match this version.
    install -Dm644 ${../skills/jget/SKILL.md} $out/share/jget/skills/jget/SKILL.md
    ${lib.optionalString (engineArtifact != null) ''
      install -Dm755 ${engineArtifact} $out/share/jget/kitesurf.smolmachine
    ''}
    $out/bin/jget version

    # Nix links share/bash-completion/completions, share/zsh/site-functions and
    # share/fish/vendor_completions.d into the environment. Generation stays offline.
    installShellCompletion --cmd jget \
      --bash <($out/bin/jget completion bash) \
      --zsh  <($out/bin/jget completion zsh) \
      --fish <($out/bin/jget completion fish)
  '';

  # The warm engine machine execs smolvm, so it belongs on the wrapped PATH: without
  # it every render silently fell back to the artifact.
  postFixup = lib.optionalString (smolvm != null) ''
    wrapProgram $out/bin/jget --prefix PATH : ${lib.makeBinPath [ smolvm ]}
  '';

  vendorHash = "sha256-pNY3xPT3eVHz8iQy+sUtz4Jmb2n/ZWA6sChanY05JP8=";

  # Engine identity is compiled in so `jget doctor` can name it without booting.
  ldflags = [
    "-s"
    "-w"
    "-X jget/internal/cli.version=${version}"
    "-X jget/internal/cli.kitesurfDigest=${kitesurf.imageDigest}"
    "-X jget/internal/cli.kitesurfVersion=${kitesurf.version}"
    "-X jget/internal/cli.kitesurfRef=${kitesurf.ref}"
  ];

  meta = {
    description = "Turn any URL into agent-ready markdown";
    homepage = "https://github.com/jmarkin/jget";
    license = lib.licenses.mit;
    mainProgram = "jget";
    platforms = lib.platforms.unix;
  };
}
