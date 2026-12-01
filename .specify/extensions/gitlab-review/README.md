# Spec-Kit GitLab Review Extension

Fetches unresolved code review threads from the feature's GitLab merge request using `glab` CLI. Runs as an optional hook at the end of the implementation workflow.

## Installation

Internal extension — already installed in `.specify/extensions/gitlab-review/`.

## Usage

After completing implementation, the hook prompts:

```
Fetch unresolved review threads from this feature's GitLab MR?
```

Or run manually:

```bash
/speckit.gitlab-review
```

With an explicit MR URL:

```bash
/speckit.gitlab-review https://gitlab.example.com/group/proj/-/merge_requests/123
```

## What It Does

1. **Resolves the MR URL** — auto-detects from the current git branch via `glab mr list --source-branch`, or takes a URL from the user
2. **Delegates to `gitlab-review-fetch` skill** — fetches unresolved review threads with file paths, line numbers, authors, and reply chains
3. **Presents structured feedback** — grouped by severity (🔴 blocking, 🟡 warning, 💡 suggestion)

## Workflow Integration

```
/speckit.specify -> /speckit.plan -> /speckit.tasks -> /speckit.implement
                                                              |
                                                              v
                                                    /speckit.cleanup
                                                              |
                                                              v
                                                    /speckit.artifacts
                                                              |
                                                              v
                                                    /speckit.wiki.ingest
                                                              |
                                                              v
                                                    /speckit.gitlab-review  <-- optional, last
```

The `after_implement` hook runs after cleanup, artifacts, and wiki. It is **optional** — declining has no side effects.

## Configuration

Copy `config-template.yml` to `gitlab-review-config.yml`:

```yaml
auto_detect_mr: true
# host: "gitlab.example.com"
```

## Dependencies

- **glab** CLI — authenticated to the GitLab instance
- **gitlab-review-fetch skill** — installed in `.opencode/skills/gitlab-review-fetch/`
