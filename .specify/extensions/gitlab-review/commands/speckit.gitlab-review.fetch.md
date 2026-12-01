---
description: Fetches unresolved code review threads from the feature's GitLab merge request using the gitlab-review-fetch skill.
handoffs:
  - label: Address review feedback
    agent: speckit.implement
    prompt: Fix the issues found in the GitLab review
---

## User Input

```text
$ARGUMENTS
```

You **MUST** consider the user input before proceeding (if not empty).

## Goal

Fetch unresolved code review threads from the GitLab merge request associated with this feature. Delegate the actual fetching to the **gitlab-review-fetch** skill.

## Prerequisites

1. **Verify glab is installed and authenticated:**

```bash
glab auth status
```

If not authenticated, stop and instruct the user to run `glab auth login`.

## Execution Steps

### 1. Resolve the MR URL

Try these sources in order. Use the first that yields a valid URL.

**Source A — User argument ($ARGUMENTS):**
If `$ARGUMENTS` contains a URL matching `https?://.+/merge_requests/\d+`, use it directly.

**Source B — Auto-detect from current branch:**

```bash
BRANCH=$(git branch --show-current)
MR_URL=$(glab mr list --source-branch="$BRANCH" -F json 2>/dev/null | jq -r '.[0].web_url // empty')
```

If `MR_URL` is non-empty, use it.

**Source C — Ask the user:**
If both A and B fail, ask the user to provide the MR URL. Do NOT proceed without a URL.

### 2. Delegate to the Skill

Load and follow the **gitlab-review-fetch** skill:

```
.opencode/skills/gitlab-review-fetch/SKILL.md
```

Pass the resolved MR URL as input. Follow the skill's workflow exactly:
1. Parse the MR URL
2. Fetch MR metadata
3. Fetch unresolved review threads
4. Present results following the skill's Output Contract

### 3. Summary

After presenting the review feedback, output:

```
## Review Summary

- MR: <web_url>
- Unresolved threads: <count>
- Blocking (🔴): <count>
- Warnings (🟡): <count>
- Suggestions (💡): <count>

Next steps: address blocking issues first, then re-run /speckit.gitlab-review.fetch to verify resolution.
```

## Edge Cases

- **No MR for current branch** — Report that no open MR was found. Ask the user for the URL.
- **No unresolved threads** — Report "0 unresolved threads". The review is clean.
- **glab not authenticated** — Stop. Instruct user: `glab auth login --hostname <host>`.
- **Multiple MRs for branch** — Use the first (most recent) MR. List all found MRs and let user choose if more than one.
