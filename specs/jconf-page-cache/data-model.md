# Snapshot and edit model

## Scope

Location.Path in a .jconf directory selects that directory; otherwise use XDG_CONFIG_HOME/jconf (default ~/.config/jconf), including arbitrary explicit configs. Use the selected target name as a single safe component, rejecting empty, dot, traversal, separators and control characters. Numeric ID stays a string. Normalize server scheme, host, default port and context path; reject unsafe URL components. Check absolute refs against this server before local reuse or any new edit, including preview, before parsing away the URL. Keep a target binding to that server; mismatch requires another target or explicit manual cache removal. Credentials are not identifiers. Switching accounts under one target is unsafe.

## Records and invariants

- cache/<target>/<id>.md: exact full UTF-8 Markdown, no metadata or output truncation.
- Adjacent <id>.meta.json: schema, target, server, ID, title, space, parent, labels, sanitized URL, positive version, UTC updated/fetched times, storage XHTML, ordered dropped-element name list for replaying conversion warnings, integrity digest covering Markdown and canonical metadata excluding the digest. Preserve an explicitly empty body; reject a missing body. No auth material. Integrity checks detect accidental damage, not hostile modification by the owner.
- Before storing private data enforce the cache/.gitignore and tracked-path checks in [the plan](plan.md). Private target binding and persistent lock. Create private dirs 0700 and regular files 0600. Validate ownership, modes and link types; forbid symlinks, hard-linked files and root escape. Fail closed on unsafe storage, never chmod arbitrary pre-existing files. Protect cache destinations against -o aliases.

## Transitions

1. Resolve config and reference. Bypass skips snapshot access, not safety checks on explicit -o destinations. Offline opens existing state only. Use a target lock across validation, probe, fetch and commit; never nest locks. Match by ID or exact space/title. Multiple valid title matches: refuse offline, resolve live online without ambiguous fallback.
2. Absent or damaged pair: offline not found, online full fetch. Valid pair: offline read or live metadata probe. Equal ID and version: return saved body and current metadata. Different ID or version: fetch live using original ref, verify identity and version at least the probed revision before replacement. Never fallback to a different known ID. On a lower version of the same ID keep the newer snapshot and return :stale :error:upstream with exit 0.
3. Write same-directory temporary files, sync, rename body then metadata, sync directory and clean temporary files. Validate under lock each time. Interrupted updates yield a complete pair or a miss. For incidental reads take the same target lock before HTTP and hold through save, so delete invalidation cannot race a late save. If locking fails, warn and read live without saving. Skip older incidental results. A path is valid at delivery, not a lease.
4. On successful mutation lock and reload current destination, or remove both files on delete. Reject a reload older than the confirmed result, even if it matches the previous snapshot. On refresh failure recheck under lock and invalidate only revisions below the acknowledged version when possible (never remove verified equal/newer copies) and warn separately. Exclude preview and failed mutations, including a partial copy with failed attachments. No fallback ever authorizes a write.

## Derived values

A selection has one revision, total lines, optional inclusive start/end and rendered text. An edit has one positive base version, source byte interval and replacement. They are transient; neither becomes an independent cache record. jget uses the same [selection model](contracts/selection.md) but only changes the outgoing envelope, not its archived body. New versions may include optional scan evidence bound to the full Markdown, report, guard policy, rendition provenance and implementation revision; legacy versions stay immutable. jmmail selects plain BodyText independently of stored MIME. Its view never replaces the message. Lazy mail persistence updates body_text, converted and mime atomically for a matching folder and server ID after successful output.
