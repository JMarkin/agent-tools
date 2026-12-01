{
  lib
, buildGoModule
, installShellFiles
, version ? "unstable"
}:
buildGoModule {
  pname = "jmmail";
  inherit version;

  src = lib.cleanSource ../.;
  subPackages = [ "cmd/jmmail" ];
  nativeBuildInputs = [ installShellFiles ];
  # Pinned to go.sum; a dependency change needs a new hash from `nix build`.
  vendorHash = "sha256-IyG0Djpq3CzYVJtenZciJ3sYMglFOetJ9KkmuXaAIpU=";

  env.CGO_ENABLED = "0";

  # subPackages narrows checkPhase to cmd/jmmail, so the real suite runs here.
  preCheck = ''
    go test ./... -count=1
  '';

  # The CLI ships with its agent skill at $out/share/jmmail/skills/jmmail; point the agent's skills dir there.
  # nix links share/{bash-completion/completions,zsh/site-functions,fish/vendor_completions.d} into the env.
  postInstall = ''
    install -Dm644 ${../skills/jmmail/SKILL.md} $out/share/jmmail/skills/jmmail/SKILL.md
    installShellCompletion --cmd jmmail \
      --bash <($out/bin/jmmail completion bash) \
      --zsh  <($out/bin/jmmail completion zsh) \
      --fish <($out/bin/jmmail completion fish)
  '';

  meta = {
    description = "Read-only mail CLI for AI agents: EWS + IMAP, offline cache";
    homepage = "https://git.jmarkin.ru/jmarkin/jmmail";
    license = lib.licenses.mit;
    mainProgram = "jmmail";
    platforms = lib.platforms.unix;
  };
}
