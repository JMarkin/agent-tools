# Changelog

All notable changes to the Artifacts extension will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.0.0] - 2026-07-15

### Added

- Initial release of the Artifacts extension
- Post-implementation artifact generation command (`/speckit.artifacts.generate`)
- `review.md` generation from implementation context (code ranges, feature flag)
- `testing.md` generation with manual QA scenarios from spec user stories
- Feature flag detection from constitution Principle VIII registration
- Git diff-based change detection for code range listing
- `after_implement` hook for automatic artifact generation
- Alias support (`/speckit.artifacts` -> `/speckit.artifacts.generate`)
- Configuration template for customization
- Russian-language output by default (per constitution Principle VI)
