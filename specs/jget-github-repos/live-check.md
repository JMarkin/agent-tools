# Live check: GitHub repository read path

**Date**: 2025-12-02 | **Command**: `nix develop --command make -C jget github-live`

## Result

All checks pass with a classic token carrying the `repo` scope.

| check | state | detail |
|---|---|---|
| token | ok | fingerprint printed, value never printed |
| whoami | ok | `/user` answers 200; a classic token reports its scopes |
| private-meta | ok | `/repos/<owner>/<repo>` answers 200, `private=true` |
| root | ok | provider `github`, default branch and listing rendered |
| file | ok | provider `github`, bytes fenced, commit resolved |
| tree | ok | provider `github`, listing table rendered |
| json | ok | envelope carries `"provider":"github"` |
| leak | ok | the token appears in no envelope and no document |
| notfound | ok | exit 4 for a repository that does not exist |
| private-root | ok | private repository read |
| private-file | ok | file of a private repository read |
| bad-token | ok | exit 5 for a rejected token |

## First attempt, and what it taught

The first run used a fine-grained token: `/user` answered 200, every repository
endpoint answered 404, and the private block failed. The same 404 came back from
`curl` outside `jget`, so the read path was right and the token could not see
the repository.

A fine-grained token only sees the repositories it selects, so a private
repository it does not select answers 404 — never 403, so a token cannot probe
for private repositories. A classic token with the `repo` scope removed the
ambiguity.

That case is now diagnosed by the checklist itself: `whoami` prints the account
and the reported scopes, `private-meta` asks the interface about the repository
directly, and `jget/docs/config.md` documents the 404 story.

## Closed

T043 passes. The repository path answers the three document shapes, both
credentials states, and every refusal class the specification names.
