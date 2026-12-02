# Live check: GitHub repository read path

**Date**: 2025-12-02 | **Command**: `nix develop --command make -C jget github-live`

## Result

| check | state | detail |
|---|---|---|
| token | ok | fingerprint `71e79ccc`, value never printed |
| whoami | ok | `/user` answers 200: the token authenticates |
| private-meta | FAIL | `/repos/<owner>/<repo>` answers 404 with the same token |
| root | ok | provider `github`, 2075 bytes, commit resolved |
| file | ok | provider `github`, 1469 bytes, fenced |
| tree | ok | provider `github`, listing table rendered |
| json | ok | envelope carries `"provider":"github"` |
| leak | ok | the token appears in no envelope and no document |
| notfound | ok | exit 4 for a repository that does not exist |
| private-root | FAIL | exit 4: the interface says the repository is not visible to the token |
| private-file | FAIL | same refusal |
| bad-token | ok | exit 5 for a rejected token |

## What the failures mean

The private cases are not a defect of this path. The owner reproduced the same
answer outside `jget`:

```bash
curl -s -o /dev/null -w '%{http_code}\n' -H "Authorization: Bearer $JGET_GITHUB_TOKEN" https://api.github.com/user
# 200
curl -s -o /dev/null -w '%{http_code}\n' -H "Authorization: Bearer $JGET_GITHUB_TOKEN" https://api.github.com/repos/<owner>/<repo>
# 404
```

A 404 on an existing private repository means "not visible to this credential".
GitHub answers 404 rather than 403 on purpose, so a token cannot probe for
private repositories.

The behaviour of the read path is the specified one: F8 classifies that answer
as `not-found` with the wording "or not visible to this credential", exit 4, and
never stores it as content.

## How to close it

1. Fine-grained token: its **Repository access** must include the repository
   (`Only select repositories`), and its **Repository permissions** must grant
   `Contents: Read-only`; `Metadata: Read-only` comes with it.
2. Repository in an organization: the organization must **approve** the token
   (`Settings → Personal access tokens → Pending requests`).
3. Classic token: needs the `repo` scope, and an SSO authorization for an
   organization that enforces SAML.
4. Re-run the second `curl` until it answers 200, then `make -C jget github-live`.

## Still open

T043 stays open until `private-root`, `private-file` and `bad-token` pass on a
real private repository. Everything else passed on 2025-12-02.
