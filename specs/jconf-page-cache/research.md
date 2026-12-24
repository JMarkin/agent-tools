# Decisions: jconf snapshots and shared navigation

## Shared selection (revised scope)

- Decision: three line consumers: jconf page get, jget fetch and jmmail read. Only the first two use Markdown navigation. Use lib/textselect for exact line intervals and lib/mdselect for Markdown outlines and subtrees over those same intervals. No shared flags, CLI errors, caching, credentials, truncation policy or editing.
- Rationale: both commands select the same rendered bytes, but jget retains append-only credential-scoped archives and jconf needs versioned working copies. jget/internal/fetch/cache.go can cap even Document.Markdown, whereas fetch.go retains a full live document. Pass zero token budget only for selection, use the guarded Envelope.Markdown on both paths, then apply the original budget at the CLI boundary. Selection never controls guards, archive contents or keys.
- Alternatives: a common cache policy conflates archive freshness with page versions. Slicing rendered stdout counts metadata. Moving flags into global config would affect context and submit. Defer grep until separately specified.
- Decision: share existing lib/lockfile locking logic via an already-open descriptor entry point used by both Acquire and the confined snapshot caller. Preserve the old path API for other tools.
- Rationale: Acquire(path) follows links and writes a PID; opening by name again after a check reintroduces a race. Reject an unsafe descriptor before any truncate or PID write.
- Alternatives: duplicating flock loses shared timeout, release and platform handling. Passing an unchecked path risks data loss.

## Mail and archive boundaries

- Decision: add --lines only to jmmail read, on the full BodyText after MIME parsing and before textcap.Cut. Keep the existing mailbox, cache schema, read-only adapters and full MIME save. With selection enforce the existing JMMMAIL_BUDGET on the final serialized response, not just body bytes.
- Rationale: jmmail/internal/cli/read.go currently limits the body at 4,000 bytes. mime/mime.go converts HTML to plain text. syncpolicy.go skips sync under never but fillBody can still connect; explicitly disallow that for selected reads. No selector means the existing behavior stays intact.
- Alternatives: interpreting arbitrary email as Markdown invents structure. Reconstructing headings from raw MIME changes text boundaries. Reusing the jconf cache would duplicate sensitive mail.
- Decision: jget selectors require a compatible positive guard record for the exact archived rendition. Add optional evidence to new archive metadata only; never rewrite legacy entries. Use a protected create-only destination for selected -o.
- Rationale: an empty GuardReport cannot distinguish bypass from a clean scan. Re-scanning only Markdown loses hidden source findings. Older entries can refresh online but cannot be assumed checked offline. Ordinary os.WriteFile can overwrite archive versions via aliases.
- Alternatives: changing all historical reads or reprocessing every archived body would broaden scope and still miss source markup not retained by some providers.

## Ownership and storage

- Decision: add snapshot files to jconf/internal/cache, separate from its SQLite results. Use the actual config location and target, not JCONF_STATE_DIR. Default global root follows XDG. Keep Markdown and a private sidecar including original storage for raw output.
- Rationale: agents need a stable readable file. config.Pick does not need secrets; cli/client.go currently resolves them early. A target represents one account by convention: there is no verified principal offline. Use separate names for accounts. Refuse mismatched server bindings.
- Alternatives: SQL schema migration adds duplicate state and risks schema-reset loss. Token hashes tie offline access to secrets. Storing only Markdown loses raw XHTML.
- Decision: owner-only target lock via x/sys/unix, os.Root confinement, reject symlinks, validate both files and publish metadata last. Serialize refresh and invalidation per target, including the network window. Release before handing a path to the agent.
- Rationale: two renames cannot jointly commit. A crash may lose availability but never authorize a mixed snapshot. A stable path is a live view, not an immutable version handle.
- Alternatives: unlocked writes race; per-page locks complicate title scans. Target serialization trades throughput for consistency.

## Fetch and reporting

- Decision: split target selection from client creation. Suppress upgrade.Notify for offline invocations before Cobra execution. Resolve numeric refs locally via pageref, title via exact sidecar scan; revalidate against original ref online.
- Rationale: lib/upgrade can spawn a networked release check even before command execution. Existing Get/GetByTitle expand body.storage; add metadata-only twins. Page versions do not track every label change; merge live metadata on hits.
- Alternatives: TTL and file dates can silently serve stale content. Global caching inside Get would mutate during previews. Cache only current read results and confirmed page mutations at the CLI boundary.
- Decision: retain typed HTTP status through error wrapping in confluence/client.go. Protect tags when output/output.go reduces payloads. Preserve the 1 MiB transport safety limit independent of stdout; oversize responses are failures, never snapshots.
- Rationale: Auth currently collapses 401/403. Even JSON fields can disappear under caps.
- Alternatives: parsing messages or warning only on stderr cannot reliably mark stale responses.

## Selection and publication

- Decision: use existing Goldmark headings with source positions for navigation. Use storage tokenizer byte spans plus verification against the normal renderer for writes. Require a live version pin and a unique lossless correspondence.
- Rationale: content/md/html.go drops unsupported elements. confluence/page.go already splices sections without rewriting siblings.
- Alternatives: text regex mistakes fenced headings for sections. Full Markdown round-trips lose macros. Arbitrary intra-block line changes cannot guarantee source preservation. Reject uncertain spans rather than guessing.

## Evidence

Repository inspection, two recon digests and read-only design review. No live requests. No new external dependency or migration. The shared selectors provide the same semantics wherever supported. The existing transport cap and account reuse limitation remain explicit.
