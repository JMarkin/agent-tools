# One recipe per tool: pname picks the cmd dir, the skill path and the binary name.
{
  lib,
  buildGoModule,
  installShellFiles,
  pname,
  description,
  homepage,
  version ? "unstable",
  vendorHash,
  ldflags ? [ ],
  # Tool-specific lines appended to postInstall, before completion generation.
  postInstallExtra ? "",
  # Tool-specific buildGoModule overrides: cgo, extra inputs, checkPhase, postFixup.
  extra ? { },
}:
buildGoModule (
  {
    inherit
      pname
      version
      vendorHash
      ;
    ldflags = ldflags ++ [ "-X git.jmarkin.ru/jmarkin/agent-tools/lib/upgrade.nixBuild=true" ];

    # The monorepo is the source: one go.sum serves every tool, so one hash does too.
    src = lib.cleanSource ../.;

    # The tool keeps its own cmd dir inside the monorepo subdirectory.
    subPackages = [ "${pname}/cmd/${pname}" ];

    env.CGO_ENABLED = "0";

    nativeBuildInputs = [ installShellFiles ];

    # subPackages narrows checkPhase to the tool's own cmd, so its suite runs here.
    preCheck = ''
      go test ./${pname}/... -count=1
    '';

    postInstall = ''
      $out/bin/${pname} --version > version.actual
      printf '%s\n' ${lib.escapeShellArg "${pname} version ${version}"} > version.expected
      diff -u version.expected version.actual
      $out/bin/${pname} --help > commands.actual
      if grep -Eq '^[[:space:]]+upgrade[[:space:]]' commands.actual; then
        echo "Nix packages must not offer self-upgrade" >&2
        exit 1
      fi

      # The agent skill ships with the binary so its instructions match this version.
      install -Dm644 ${../skills + "/${pname}/SKILL.md"} $out/share/${pname}/skills/${pname}/SKILL.md
      ${postInstallExtra}

      # Nix links share/{bash-completion/completions,zsh/site-functions,fish/vendor_completions.d}.
      installShellCompletion --cmd ${pname} \
        --bash <($out/bin/${pname} completion bash) \
        --zsh  <($out/bin/${pname} completion zsh) \
        --fish <($out/bin/${pname} completion fish)
    '';

    meta = {
      inherit description homepage;
      license = lib.licenses.mit;
      mainProgram = pname;
      platforms = lib.platforms.unix;
    };
  }
  // extra
)
