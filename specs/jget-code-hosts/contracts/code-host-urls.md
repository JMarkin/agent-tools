# Contract: code-host URL grammar

**Feature**: [spec.md](../spec.md) | Each kind parses only its own grammar; anything
else returns `ok == false` and keeps the page path.

Common rules for all kinds:

- `https` only; the origin must equal an entry's origin.
- A trailing `/` is ignored; an empty tail is `root`.
- `#L10-L20`, `#L10`, `?plain=1`, `?ref_type=heads|tags` are stripped before parsing.
- A ref-consuming tail is split on `/` and handed over unresolved (`RefPath`); the
  resolver decides how many segments the ref takes.
- A shape whose tail ends on the ref (no path) is a `tree` link, not a `file` link.

## github

See [../jget-github-repos/contracts/github-urls.md](../../jget-github-repos/contracts/github-urls.md).
Unchanged by this feature.

| Page shape | Result |
|---|---|
| `/<o>/<r>` | root |
| `/<o>/<r>/tree/<ref>[/<path>]` | tree |
| `/<o>/<r>/blob/<ref>/<path>` | file |
| `raw.githubusercontent.com/<o>/<r>/<ref>/<path>` | raw |
| `/<o>/<r>/(issues\|pull\|wiki\|releases\|commit)/…` | page |

## gitlab

The project path runs from the first segment to the `/-/` marker, so a subgroup
project (`group/sub/project`) is one project. The legacy shape has no marker and
therefore only recognises a two-segment project.

| Page shape | Result |
|---|---|
| `/<project>` | root |
| `/<project>/-/tree/<ref>[/<path>]` | tree |
| `/<project>/-/blob/<ref>/<path>` | file |
| `/<project>/-/raw/<ref>/<path>` | raw |
| `/<o>/<r>/(tree\|blob\|raw)/<ref>/<path>` | same, legacy, two-segment project only |
| `/<project>/-/(issues\|merge_requests\|wikis\|commits\|tags)/…` | page |
| `/<project>.git` | page (clone URL) |

A link without the `/-/` marker cannot be split into project and path by grammar
alone (a subgroup path has the same shape). `Parse` puts the whole tail in
`Link.Tail`, and `Resolve` probes `/api/v4/projects/<prefix>` from the longest
prefix down; the first 200 wins and the leftover segments become the path. One
probe per split candidate. Every candidate answering 404 means the link is refused
as `missing` (exit 4), naming the longest candidate it tried.

| Need | Request | Reads |
|---|---|---|
| project | `GET /api/v4/projects/<urlenc project>` | `default_branch`, `description`, `star_count`, `visibility` |
| commit for ref | `GET /api/v4/projects/<urlenc project>/repository/commits/<urlenc ref>` | `id` |
| file bytes | `GET /api/v4/projects/<urlenc project>/repository/files/<urlenc file>/raw?ref=<sha>` | body, `Content-Length` |
| listing | `GET /api/v4/projects/<urlenc project>/repository/tree?path=<urlenc path>&ref=<sha>&per_page=100` | `type` (`blob`\|`tree`\|`commit`), `size` |
| listing, next page | the same call with `page=<n>`, `n` from the `x-next-page` header, until it is empty | one page each |
| README | `GET …/files/README.md/raw?ref=<sha>` | body, then `readme.md`, `README`, `README.rst` |

Header: `PRIVATE-TOKEN: <token>`. Anonymous requests send no header.

## forgejo, gitea

Both kinds share a grammar; `kind` changes only the entry and the source label.

| Page shape | Result |
|---|---|
| `/<o>/<r>` | root |
| `/<o>/<r>/src/branch/<ref>[/<path>]` | tree |
| `/<o>/<r>/src/tag/<ref>[/<path>]` | tree |
| `/<o>/<r>/src/commit/<sha>[/<path>]` | tree |
| `/<o>/<r>/raw/branch/<ref>/<path>` | raw |
| `/<o>/<r>/raw/tag/<ref>/<path>` | raw |
| `/<o>/<r>/raw/commit/<sha>/<path>` | raw |
| `/<o>/<r>/raw/<ref>/<path>` | raw, legacy |
| `/<o>/<r>/(issues\|pulls\|wiki\|commits\|releases\|activity)/…` | page |

| Need | Request | Reads |
|---|---|---|
| repository | `GET /api/v1/repos/{o}/{r}` | `default_branch`, `description`, `stars_count`, `private` |
| branch | `GET /api/v1/repos/{o}/{r}/branches/{urlenc ref}` | `commit.id` |
| tag | `GET /api/v1/repos/{o}/{r}/tags/{urlenc ref}` | `commit.sha`; annotated tag: `commit.commit.sha` |
| commit | `GET /api/v1/repos/{o}/{r}/git/commits/{sha}` | `sha` |
| file bytes | `GET /api/v1/repos/{o}/{r}/raw/{path}?ref={sha}` | body, `Content-Length` |
| listing | `GET /api/v1/repos/{o}/{r}/contents/{path}?ref={sha}` | `type` (`file`\|`dir`\|`symlink`\|`submodule`), `size` |
| listing, next page | the same call with `page=<n>`, `n` from the `x-total-count`/`page` pair, until a page comes back short | one page each |
| README | `GET /api/v1/repos/{o}/{r}/raw/README.md?ref={sha}` | body, then `readme.md`, `README`, `README.rst` |

Header: `Authorization: token <token>`. Anonymous requests send no header.

## Refusal mapping

| Status / signal | Class | Exit |
|---|---|---|
| 404 | `missing` (or invisible to this credential) | 4 |
| 401 with a credential, 403 with a credential | `credential`, message says rejected | 5 |
| 401/403 without a credential | `credential`, message says required | 5 |
| 429, or `RateLimit-Remaining: 0`, or `X-RateLimit-Remaining: 0`, or `Retry-After` | `quota` | 6 |
| dial, TLS, timeout | `network` | 8 |

## Entry-type normalisation

Each host maps its own entry spelling to the shared set before rendering, because
the renderer knows only `file`, `dir`, `symlink`, `submodule`.

| Host spelling | Shared |
|---|---|
| GitHub `file`, GitLab `blob`, Forgejo `file` | `file` |
| GitHub `dir`, GitLab `tree`, Forgejo `dir` | `dir` |
| GitLab `commit` (submodule) | `submodule` |
| GitHub/Forgejo `symlink` | `symlink` |

Reset moment, first header present: `Retry-After` (seconds or HTTP date),
`RateLimit-Reset` (GitLab, unix seconds), `X-RateLimit-Reset` (unix seconds).
