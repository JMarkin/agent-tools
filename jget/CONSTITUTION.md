# jget Constitution: domain principles

Shared process rules (test-first, quality gates, commits, security) live in the root
`.specify/memory/constitution.md`. The invariants below are jget's product contract.

### II. The Archive Is Append-Only

- A successful fetch appends a version. Nothing overwrites an existing version.
- The tool never deletes, evicts, rotates, compacts or vacuums archive content
  on its own. Only an explicit user command removes entries.
- The archive layout stays plain files and directories: readable without an
  index, and unchanged by `rclone sync`.
- A version is visible only once its metadata file is written. A crash leaves a
  half-written version that readers ignore, never a corrupted one.

### III. Cached Content Is Credential-Scoped

- A cache entry identifies its credentials by fingerprint, never by value.
- An entry fetched with credentials is never served to a request with a
  different or absent credential set.
- `Cache-Control: no-store` is honoured for storage and for serving.
  `private` is honoured for serving.
- A weaker result never replaces a stronger one in the cache.
- Secrets live in environment variables, owner-only config files or the OS
  keychain. They never travel through argv, never appear on stdout and never
  reach a log line.

### IV. Read the Web, Do Not Act On It

- The tool reads. It never writes to a remote system, except an explicit form
  login and an explicit `submit`.
- Every fetched body passes both guards before it reaches the caller. The guards
  need no flag.
- Hidden, machine-targeted markup is reported, not silently dropped and never
  silently obeyed.
- Requests to loopback, link-local, cloud metadata and private ranges are
  blocked at connection time and re-checked after every redirect.

