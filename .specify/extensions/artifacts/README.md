# Spec-Kit Artifacts Extension

Generates `review.md` (technical review with code ranges) and `testing.md` (manual QA instructions) after feature implementation. Internal extension — replaces constitution-level enforcement with hook-level control.

## Installation

Internal extension — already installed in `.specify/extensions/artifacts/`.

## Usage

After completing implementation with `/speckit.implement`, run the artifacts command:

```bash
/speckit.artifacts
```

Or use the full command name:

```bash
/speckit.artifacts.generate
```

## What It Does

The artifacts command generates two mandatory feature completion artifacts:

1. **review.md** - Technical review for developers and reviewers
   - What was done, why, how
   - Changed files with code ranges (`file:line_start-line_end`)
   - Feature flag name in header
   - Written in Russian

2. **testing.md** - Manual QA instructions for testers
   - Brief description of changes (non-technical)
   - Step-by-step testing scenarios
   - Regression checklist
   - Feature flag name in header
   - Written in Russian

## Workflow Integration

```
/speckit.specify -> /speckit.plan -> /speckit.tasks -> /speckit.implement
                                                              |
                                                              v
                                                    /speckit.cleanup
                                                              |
                                                              v
                                                    /speckit.artifacts  <-- this extension
```

The `after_implement` hook runs after cleanup. Artifacts are the final gate before feature sign-off.

## Configuration

Copy `config-template.yml` to `artifacts-config.yml` and customize:

```yaml
templates:
  review: ".specify/templates/review-template.md"
  testing: ".specify/templates/testing-template.md"
language: "ru"
require_feature_flag: true
code_range_format: "file:line_start-line_end"
diff_scope: "feature_commits"
max_files_in_review: 30
```

## Outputs

| Artifact | Description |
|----------|-------------|
| review.md | Technical review with code ranges, feature flag, solution summary |
| testing.md | Manual QA scenarios derived from spec user stories |

## Requirements

- Spec Kit >= 0.8.5
- Completed implementation (tasks.md with completed tasks)
- Feature flag registered per constitution Principle VIII

