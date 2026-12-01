{ lib
, buildGoModule
, installShellFiles
, version ? "unstable"
}:
buildGoModule {
  pname = "jmdb";
  inherit version;

  src = lib.cleanSource ../.;
  subPackages = [ "cmd/jmdb" ];
  vendorHash = "sha256-cB3S1ae06+8oTUpqZ8I7foWtITDYugbHpxWdwivmMZA=";

  env.CGO_ENABLED = "0";

  nativeBuildInputs = [ installShellFiles ];

  # subPackages narrows checkPhase to cmd/jmdb, so the real suite runs here.
  preCheck = ''
    go test ./... -count=1
  '';

  # The CLI ships with its agent skill at $out/share/jmdb/skills/jmdb; point the agent's skills dir there.
  # Nix links share/bash-completion/completions, share/zsh/site-functions and
  # share/fish/vendor_completions.d into the user environment.
  postInstall = ''
    install -Dm644 ${../skills/jmdb/SKILL.md} $out/share/jmdb/skills/jmdb/SKILL.md

    installShellCompletion --cmd jmdb \
      --bash <($out/bin/jmdb completion bash) \
      --zsh  <($out/bin/jmdb completion zsh) \
      --fish <($out/bin/jmdb completion fish)
  '';

  meta = {
    description = "Database CLI for AI agents: schema snapshot, queries, writes";
    homepage = "https://git.jmarkin.ru/jmarkin/dbcli";
    license = lib.licenses.mit;
    mainProgram = "jmdb";
    platforms = lib.platforms.unix;
  };
}
