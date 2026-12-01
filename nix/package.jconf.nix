{ lib
, buildGoModule
, installShellFiles
, version ? "unstable"
}:
buildGoModule {
  pname = "jconf";
  inherit version;

  src = lib.cleanSource ../.;
  subPackages = [ "cmd/jconf" ];

  # `lib.fakeHash` until `make hash` pastes the real one; a changed go.sum needs it again.
  vendorHash = "sha256-1ZcaTvzj9xVbGsqROs60XBQQPm6zedT5Vh1ifdt+I7I=";

  env.CGO_ENABLED = "0";

  # The binary reports the flake revision, so `jconf --version` names the build.
  ldflags = [
    "-s"
    "-w"
    "-X jconf/internal/cli.version=${version}"
  ];

  nativeBuildInputs = [ installShellFiles ];

  # subPackages narrows checkPhase to cmd/jconf, so the real suite runs here.
  preCheck = ''
    go test ./... -count=1
  '';

  # The skill ships inside the package: point the agent's skills dir at $out/share/jconf/skills.
  postInstall = ''
    install -Dm644 ${../skills/jconf/SKILL.md} $out/share/jconf/skills/jconf/SKILL.md

    installShellCompletion --cmd jconf \
      --bash <($out/bin/jconf completion bash) \
      --zsh  <($out/bin/jconf completion zsh) \
      --fish <($out/bin/jconf completion fish)
  '';

  meta = {
    description = "Agent-facing CLI for Confluence Server/Data Center: pages, comments, attachments, labels, CQL search";
    license = lib.licenses.mit;
    mainProgram = "jconf";
    platforms = lib.platforms.unix;
  };
}
