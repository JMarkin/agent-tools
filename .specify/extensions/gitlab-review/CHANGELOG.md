# Changelog

All notable changes to the GitLab Review extension will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.0.0] - 2026-07-16

### Added

- Initial release of the GitLab Review extension
- Post-implementation review fetch command (`/speckit.gitlab-review.fetch`)
- Auto-detection of MR URL from current git branch
- Delegation to `gitlab-review-fetch` skill for structured review output
- `after_implement` hook (optional, priority 30 — runs last)
- Alias support (`/speckit.gitlab-review` -> `/speckit.gitlab-review.fetch`)
- Configuration template for customization
