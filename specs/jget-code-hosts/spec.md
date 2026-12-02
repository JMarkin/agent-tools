# Feature Specification: Code-host repository reading (GitHub, GitLab, Forgejo, Gitea)

**Feature Branch**: `feat/jget-github-repos`

**Created**: 2025-12-02

**Status**: Draft

**Input**: User description: "add not only GitHub but also GitLab, where a private GitLab must be a list because several instances are possible, and Forgejo the same. Config: one generic `[[code_hosts]]` list with a `kind`; under the hood forgejo and gitea stay separate kinds."

## Problem

`jget` now reads GitHub repositories through a token. The same need exists for
other code hosts: an owner runs a private GitLab, a public gitlab.com account, a
self-hosted Forgejo and a Gitea instance. Today only github.com is a repository
host, the credential section is a single `[github]` entry, and every new host
would need its own section and its own code path.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Read a repository on any declared code host (Priority: P1)

An agent is given a link to a file, a directory or a repository on github.com,
gitlab.com, a private GitLab, a Forgejo or a Gitea instance, and gets the same
three document shapes it already gets from GitHub.

**Why this priority**: the value of the GitHub path is the shape of the answer,
not the host. Repeating it per host is the whole feature.

**Independent Test**: declare one host of each kind, fetch a file, a directory
and a repository root from each, and compare the shapes with the GitHub ones.

**Acceptance Scenarios**:

1. **Given** a declared GitLab instance, **When** the agent fetches a file link, **Then** the answer is the file's bytes, fenced, without page furniture.
2. **Given** a Gitea instance and a Forgejo instance, **When** the agent fetches a directory link on each, **Then** both answer the entry table with kinds and sizes.
3. **Given** a repository whose path has subgroups (`group/sub/project`), **When** the agent fetches its root on GitLab, **Then** the repository is recognized and its description, default branch, listing and README are returned.
4. **Given** a repository link with no ref, **When** the agent fetches it, **Then** the host's default branch is used and reported, never a guessed `main`.
5. **Given** a link to an issue, a merge request, a pull request or a wiki page on any kind, **When** the agent fetches it, **Then** the previous page conversion applies unchanged.

---

### User Story 2 - Declare several hosts of the same kind (Priority: P1)

An owner runs a private GitLab for work and uses gitlab.com for personal
projects, plus a Forgejo at home.

**Why this priority**: a single credential per kind cannot serve two deployments;
this is the reason the section is a list.

**Independent Test**: declare two GitLab entries with different hosts and tokens,
fetch a private repository from each, and check that each request carried its own
token.

**Acceptance Scenarios**:

1. **Given** two GitLab entries, **When** the agent reads a repository on one, **Then** the other entry's token is not sent.
2. **Given** two entries for the same host, **When** the run starts, **Then** a warning names the duplicate origin and the first entry wins.
3. **Given** an entry without a token, **When** a link on that host is read, **Then** the request is anonymous and the answer says which host is undeclared.
4. **Given** a token for a declared host, **When** a link on another host is read, **Then** the token is not used for it and the answer does not claim a credential.

---

### User Story 3 - Understand a refusal from any host (Priority: P2)

An agent loops over links of several hosts and one of them is refused.

**Why this priority**: each host words and shapes its refusals differently; the
agent branches on the exit code, so the classes must agree across hosts.

**Independent Test**: drive a rejected credential, a spent quota and a missing
repository on each kind and read the exit codes.

**Acceptance Scenarios**:

1. **Given** a rejected credential on any kind, **When** the agent reads, **Then** the answer is exit 5 and names the credential source, never its value.
2. **Given** an exhausted quota on any kind, **When** the agent reads, **Then** the answer is exit 6 and carries the reset time the host's headers report.
3. **Given a** repository that does not exist or is invisible, **When** the agent reads on any kind, **Then** the answer is exit 4 with the "or not visible to this credential" wording.
4. **Given** a refusal in a batch of mixed hosts, **When** the batch finishes, **Then** only the refused link carries the refusal.

---

### Edge Cases

- A GitLab file link in the legacy shape (`/blob/<ref>/<path>`) next to the current one (`/-/blob/`).
- A Forgejo link in `src/branch/<ref>`, `src/tag/<ref>`, `src/commit/<sha>` and `raw/<ref>` shapes.
- A branch name containing a slash on every kind.
- A host serving both kinds at the same origin (misdeclaration) — the first entry's kind wins, the other link is a page.
- A host declared twice with different kinds.
- A repository whose README is not markdown, or absent.
- A file above the size limit, an empty file, a file that is not text.
- A token pasted into the URL or into an argument.
- A host reachable only through a proxy.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: jget MUST recognize repository links of four kinds — `github`, `gitlab`, `forgejo`, `gitea` — for the file, directory and root shapes each host uses, including a GitLab project path with subgroups. A GitLab link with the `/-/` marker splits at that marker, so the project path is unambiguous. A GitLab link without the marker is ambiguous between a project and a path, so the project MUST be resolved by longest-prefix probe at resolution time, and the segments left over are the path.
- **FR-002**: A file link MUST answer the host's stored bytes, fenced with the language implied by the path, without re-encoding and without a page.
- **FR-003**: A directory link MUST answer the entries with their kind and size where the host reports one, following the host's continuation until the directory is complete; a repository root MUST answer the description, the default branch, the top-level listing and the README.
- **FR-004**: A link carrying a revision — branch, tag or commit — MUST resolve to a commit id on that host, MUST handle a branch name containing a slash, MUST use the host's default branch when the link names none, and MUST address every later request by the resolved commit.
- **FR-005**: Hosts MUST be declared as a list of entries, each with a `kind`, a base URL of the form `https://host[:port]` with no path and no query, an optional name and an optional token, so several deployments of one kind coexist. Two entries on one origin MUST produce a warning naming the origin and the losing entry, and the first entry MUST win.
- **FR-006**: A credential MUST resolve per host: the named entry's environment variable, then the kind's environment variable, then the well-known vendor variable, then the trusted project entry, then the user entry. An entry without its own token MUST NOT inherit a token that belongs to another host, MUST answer anonymously, and the document MUST name that host as undeclared.
- **FR-007**: A token MUST be sent only to the hosts of its own entry, with the authentication scheme that host requires, and MUST NOT reach another kind's host, another deployment, a redirect hop, the archive, argv, standard output, standard error or a log line. A token pasted into a URL — userinfo or query — MUST be scrubbed from every message, every archive key and every document.
- **FR-008**: The credential source MUST be reported by name in the envelope, never by value, and `--print-config` MUST redact every token.
- **FR-009**: A refusal MUST be classified the same way on every kind — missing repository/ref/path, rejected credential, exhausted quota with the host's reset time, and network failure — each keeping its own exit status and the wording the tool already prints: `not found: <endpoint>, or not visible to credential <source>`.
- **FR-010**: A refusal MUST NOT be stored and MUST NOT be served later from the archive; a refused link in a batch MUST NOT abort the rest.
- **FR-011**: A repository link MUST take this path only for a plain `GET` without a body and without the raw-html flag; every other request keeps the page path with the previous credential precedence.
- **FR-012**: Issue, merge-request, pull-request, wiki and gist links MUST keep their current page behaviour on every kind.
- **FR-013**: A single `[github]` section from the previous release MUST keep working as one `github` entry of the new list, so an existing settings file does not stop reading repositories. `JGET_GITHUB_TOKEN`, `GITHUB_TOKEN` and `JGET_GITHUB_HOST` MUST keep their meaning for that entry: the host variable names the deployment the environment token answers for.
- **FR-014**: The new keys, environment variables, exit statuses and per-host authentication schemes MUST be documented in the tool's configuration document, its agent skill and its README, and the owner-run checklist MUST cover every kind.
- **FR-015**: A host declared in `code_hosts` MUST be reachable even when it answers on a private address, because declaring it is the owner's explicit statement; the private-range refusal keeps applying to every host that was not declared.

### Key Entities

- **Code host entry**: `kind`, base URL, optional name, optional token, and the derived host family the kind needs (page host, interface base, raw base).
- **Host family**: the host set and authentication scheme one entry introduces; a request is allowed only for a host of the family that owns the credential.
- **Repository link**: kind, project path (owner/repo, or a GitLab subgroup path), shape (root, tree, file, raw), and the unresolved ref-plus-path tail.
- **Resolved revision**: commit id, the ref name it came from, whether the default branch was used, and how many tail segments the ref consumed.
- **Refusal**: class, host and shape, credential source label, and the reset moment when the host reports one.

## Success Criteria *(mandatory)*

### Outcome measures

- **SC-001**: The same three shapes come back from all four kinds for a public repository, with no page furniture and no host-specific spelling differences a reader must learn.
- **SC-002**: Reading a private repository on two deployments of the same kind uses each deployment's own token in 100% of requests, with 0 cross-host requests.
- **SC-003**: 0 occurrences of any configured token in output, errors, archive entries or logs across the suite.
- **SC-004**: Each refusal class produces the same exit status on every kind for the same cause.
- **SC-005**: An agent adds a host by editing one list entry, with no code change and no restart of anything.
- **SC-006**: A link that the previous release answered as a page is still answered as a page after the change.

## Assumptions

- `forgejo` and `gitea` are declared as separate kinds although one implementation serves both, because their names are what an owner types and what the documentation must show.
- A GitLab subgroup path (`group/sub/project`) is one project path, not a nested repository.
- Hosts are declared `https`; a plain-`http` deployment is out of scope.
- Only read operations: no write, no branch creation, no merge-request action.
- Large-file storage pointers and submodules are reported as such; resolving them is out of scope.
- A duplicate origin for one host is a warning, not a failure, and the first entry wins.
- The GitHub path built in the previous feature is the reference shape; this feature moves it behind a shared seam without changing its answers.

## Decisions

- **D-1 (config)**: one generic `[[code_hosts]]` list with a `kind`. An owner describes any number of deployments in one place; the kind chooses the URL grammar, the interface base and the authentication scheme.
- **D-2 (kinds)**: four kinds, `forgejo` and `gitea` sharing one implementation but never one entry.
- **D-3 (order)**: the seam first, with the GitHub answers unchanged and its tests still green; then GitLab; then Forgejo and Gitea.
- **D-4 (tests)**: test-first per slice; no live service in the default suite, the owner-run checklist covers the live cases.
