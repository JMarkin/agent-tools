# Data model: Code-host repository reading

**Feature**: [spec.md](./spec.md) | **Plan**: [plan.md](./plan.md)

## Kind

The four names an owner types. `forgejo` and `gitea` share an implementation and
never share an entry.

| Kind | Origin default | Interface base | Page routes |
|---|---|---|---|
| `github` | `github.com` (raw: `raw.githubusercontent.com`) | `/api/v3` on GHES, `api.github.com` on github.com | `/<o>/<r>/(blob\|tree)/<ref>/<path>` |
| `gitlab` | `gitlab.com` | `/api/v4` | `/<project>/-/(blob\|tree\|raw)/<ref>/<path>`, legacy without `/-/` |
| `forgejo` | none — `url` is required | `/api/v1` | `/<o>/<r>/(src/branch\|src/tag\|src/commit)/<ref>/<path>`, `/<o>/<r>/raw/<path>` |
| `gitea` | none — `url` is required | `/api/v1` | same as `forgejo` |

## Entry

One `[[code_hosts]]` table.

| Field | Required | Meaning | Validation |
|---|---|---|---|
| `kind` | yes | one of the four names | unknown kind → usage error names the four |
| `url` | yes | deployment root, `https://host[:port]` | scheme must be `https`; no path, no query |
| `name` | no | label; drives `JGET_<NAME>_TOKEN` and the envelope's source label | `[a-z0-9_]+` after `EnvName` normalisation |
| `token` | no | secret; empty means anonymous | leading/trailing space trimmed; never logged |

Derived, never written by an owner:

- **origin** — `scheme://host[:port]` of `url`.
- **family** — the bases a credential of this entry may speak to: the origin
  itself, the interface base with its path prefix (`https://host/api/v3`,
  `/api/v4`, `/api/v1`), the raw bases with their path prefixes
  (`https://raw.githubusercontent.com`, `https://host/raw/...`), and the archive
  base (`https://codeload.github.com`, `https://host`). Declaring the entry also
  makes it reachable on a private address (FR-015).
- **source label** — `JGET_<NAME>_TOKEN`, `JGET_<KIND>_TOKEN`, the vendor variable
  name, `[github]` (the compatible read of a previous-release section), `project`,
  `user`, or the page name when anonymous.

## Credential resolution

Per entry, top to bottom; the first non-empty token wins and its source label
travels with it.

1. `JGET_<NAME>_TOKEN` when `name` is set.
2. `JGET_<KIND>_TOKEN`.
3. The vendor variable when the entry's origin is the vendor's own
   (`GITHUB_TOKEN` for github.com, `GITLAB_TOKEN` for gitlab.com). Self-hosted
   deployments never reach this step. `JGET_GITHUB_HOST` still picks the
   deployment a `JGET_GITHUB_TOKEN`/`GITHUB_TOKEN` answers for (FR-013).
4. The trusted project file's entry with the same `kind` and origin.
5. The user file's entry with the same `kind` and origin.

A `[github] token/host` from the previous release is read as one `github` entry
whose origin is `https://host` (default `github.com`) and whose source label is
`[github]`, before step 4.

Two entries with the same origin: the first wins, the run prints one warning that
names the origin and the losing entry, and the warning never contains a token.

## Link

What a parser returns for one URL.

| Field | Meaning |
|---|---|
| `Kind` | the entry's kind |
| `Base` | the entry's origin |
| `Project` | `owner/repo`, or a GitLab subgroup path `a/b/c` |
| `Shape` | `root`, `tree`, `file`, `raw` |
| `RefPath` | the unresolved tail after the shape marker, split on `/` |
| `Tail` | segments a markerless GitLab link could not assign to the project; `Resolve` probes for the split |

A parser returns `ok == false` when the grammar does not match; the URL then keeps
its page path (FR-011, FR-012). The seam spells the file shape `file` where the
current code spells it `blob`; the rename lands in T002.

## Revision

| Field | Meaning |
|---|---|
| `Commit` | the commit id every later request addresses |
| `Ref` | the ref name the link carried, or the default branch |
| `Default` | true when the link named no ref |
| `Segments` | how many tail segments the ref consumed; the rest is the path |

Resolution order per kind:

- **github** — `/git/matching-refs/heads/<first>`, then `tags/<first>`, longest
  prefix first.
- **gitlab** — `/repository/commits/<candidate>`, longest prefix first; branch and
  tag both answer.
- **forgejo, gitea** — `/branches/<candidate>`, then `/tags/<candidate>`, then
  `/git/commits/<candidate>`, longest prefix first.
- A link that names no ref takes the repository's `default_branch`.

## Document shapes

Unchanged from the GitHub feature; one renderer serves all kinds.

| Shape | Content |
|---|---|
| `file` | front matter (project, path, ref, commit, size, mode), fenced bytes with the language from the path, line count |
| `tree` | front matter (project, path, ref, commit), entry table: name, kind (`file`/`dir`/`submodule`/`symlink`), size |
| `root` | front matter (project, description, default branch, stars, licence where reported), same table, then the README |

## Refusal

| Field | Meaning |
|---|---|
| `Class` | `missing`, `credential`, `quota`, `network` |
| `Exit` | 4, 5, 6, 8 respectively — identical on every kind |
| `Host` | the origin that refused |
| `Source` | the credential source label, or `anonymous` |
| `Reset` | the moment the quota returns, when the host reports it |

A credential refusal keeps one class and one exit whether or not a token was sent;
only the message differs, because a run without a token must say the host wants
one rather than that it rejected one.

A refusal returns before the archive write, so it is never stored (FR-010).

## State

`state.toml` grows nothing: host declarations live in the settings files, and the
archive key already carries the credential fingerprint, which now folds in the
resolved source label instead of the single GitHub source.
