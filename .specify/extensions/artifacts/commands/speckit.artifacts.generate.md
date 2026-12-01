---
description: Generates review.md (technical review with code ranges) and testing.md (manual QA instructions) after feature implementation.
handoffs:
  - label: Re-run implementation
    agent: speckit.implement
    prompt: Address incomplete tasks before generating artifacts
  - label: Run analysis
    agent: speckit.analyze
    prompt: Verify consistency after artifact generation
---

## User Input

```text
$ARGUMENTS
```

You **MUST** consider the user input before proceeding (if not empty).

## Goal

Generate the two mandatory feature completion artifacts in `specs/[feature-name]/`:

1. **review.md** — technical review for developers and reviewers. What was done, why, how. Includes code ranges in `file:line_start-line_end` format. Written in Russian.
2. **testing.md** — manual QA instructions for testers. Brief description of changes, step-by-step testing scenarios. Written in Russian.

Both files MUST include the feature flag name in the header.

## Operating Constraints

**Language**: Both artifacts MUST be written in Russian (per constitution Principle VI). Only identifiers, public API symbols, and log messages that feed English-only systems may remain in English.

**Feature Flag**: Both artifacts MUST reference the feature flag name in the header (per constitution Principle VIII). If no flag is found, WARN the user and proceed with `[NO FLAG]` placeholder.

**Templates**: Use the templates at `.specify/templates/review-template.md` and `.specify/templates/testing-template.md` as the structural starting point. Fill placeholders with concrete data derived from the implementation.

**Non-Destructive**: If `review.md` or `testing.md` already exists, read the existing content. Preserve manually added sections. Update generated sections in place. Never overwrite user-authored content without confirmation.

**Idempotency**: Safe to run multiple times. Already-generated sections are refreshed; manually added content is preserved.

## Execution Steps

### 1. Initialize Artifact Context

Read `.specify/feature.json` to resolve FEATURE_DIR. Derive absolute paths:

- FEATURE_DIR = value of `feature_directory` from feature.json
- SPEC = FEATURE_DIR/spec.md
- PLAN = FEATURE_DIR/plan.md
- TASKS = FEATURE_DIR/tasks.md
- REVIEW = FEATURE_DIR/review.md
- TESTING = FEATURE_DIR/testing.md
- REVIEW_TEMPLATE = .specify/templates/review-template.md
- TESTING_TEMPLATE = .specify/templates/testing-template.md

Abort with error if TASKS does not exist or has no completed tasks (implementation not run).

### 2. Load Feature Context

Load minimal necessary context from each artifact:

**From spec.md:**
- Feature name and description
- User stories (for testing scenarios)
- Functional requirements (for test coverage mapping)

**From plan.md:**
- Tech stack and language
- Project structure and directories
- Feature flag (if mentioned)

**From tasks.md:**
- All completed tasks (marked `[X]` or `[x]`)
- File paths mentioned in completed tasks
- Implementation phases that were executed

**From git:**
- Current branch name
- Implementation commit history on this branch

### 3. Detect Feature Flag

Search for the feature flag registered for this feature:

1. Check `golang/libs/7_common/feature_flags/` for flags matching the feature ticket/description
2. Check spec.md and plan.md for explicit flag mentions
3. Check `flags.go` or `vrs_*.go` files in the flags package
4. Extract the flag constant name (UPPER_SCREAMING_SNAKE_CASE)

If found, record:
- Flag name (constant)
- Default value (true/false)
- Accessor function name

If not found:
- WARN: "Feature flag not detected. Principle VIII requires a flag for new features."
- Use `[NEEDS FLAG]` as placeholder
- Proceed with generation

### 4. Gather Implementation Changes

Determine which files changed during implementation using this priority order:

1. **Task-based detection** (most reliable):
   - Parse tasks.md for all file paths in completed tasks
   - Build the list of touched files

2. **Git-based detection** (supplementary):
   - Run `git log --oneline --no-merges main..HEAD` to find feature commits
   - Run `git diff --stat main...HEAD` for the changed file list
   - Run `git diff main...HEAD -- <file>` for individual file diffs
   - Extract line ranges from diff hunks (`@@ -a,b +c,d @@`)

3. **Build the change inventory**:
   ```
   CHANGES = [
     {
       file: "path/to/file.go",
       ranges: [{start: 42, end: 58}, {start: 101, end: 120}],
       description: "[inferred from task or commit message]",
       type: "new|modified|deleted"
     },
     ...
   ]
   ```

4. **Exclude** generated files, vendor directories, lock files, and node_modules.

### 5. Generate review.md

Create or update `FEATURE_DIR/review.md` using the review template structure.

**Header section:**
- Feature name (from spec.md)
- Ticket reference (from branch name or spec.md)
- Branch name (from `git branch --show-current`)
- Date (current date in YYYY-MM-DD)
- Feature flag name and default value

**"What was done" section (in Russian):**
- Problem: 1-2 sentences from spec.md "Problem" or "Background"
- Solution: key approach from plan.md, main architectural decisions
- Changed files: list each file from CHANGES with:
  - Code range in `file:line_start-line_end` format
  - Brief description of what changed and why (from task descriptions)
  - Group by module/phase if >10 files

**"Why" section (in Russian):**
- Motivation for the change
- What was broken or missing before
- Business value delivered

**Quality guidelines:**
- Use Russian for all prose
- Keep code ranges accurate (from git diff hunks)
- One bullet per logical change, not per line
- Link to ticket if available

### 6. Generate testing.md

Create or update `FEATURE_DIR/testing.md` using the testing template structure.

**Header section:**
- Feature name (from spec.md)
- Ticket reference
- Date (current date)
- Feature flag name and default value

**"Что изменилось" section (in Russian, non-technical):**
- 1-2 sentences in plain language
- What works differently from the user's perspective
- No technical terms, no code references

**"Как тестировать" section (in Russian):**
- Preparation steps (environment setup, test data, flag activation)
- For each user story from spec.md:
  - Scenario name
  - Numbered steps to reproduce
  - Expected result
- Include edge cases if mentioned in spec.md requirements

**"Регрессия" section (in Russian):**
- What existing functionality might be affected
- Which areas to smoke-test
- Derived from the modules touched in CHANGES

**Quality guidelines:**
- Write for a QA tester who has NOT read the spec
- Every step must be actionable (click here, enter this, verify that)
- Expected results must be concrete and checkable
- Include flag activation instructions if flag defaults to false

### 7. Validate Artifacts

Check both generated files:

1. **Existence**: Both review.md and testing.md exist in FEATURE_DIR
2. **Feature flag**: Both headers include the flag name (or `[NEEDS FLAG]` with a warning)
3. **Language**: Both files are in Russian (spot-check prose sections)
4. **Code ranges**: review.md includes at least one `file:line_start-line_end` reference
5. **Testing scenarios**: testing.md includes at least one step-by-step scenario
6. **Completeness**: No template placeholders remain unfilled (except documented unknowns)

If validation fails:
- Report the specific failure
- Auto-fix mechanical issues (missing date, wrong branch name)
- Ask user for input on content gaps

### 8. Report Completion

Output final report:

```markdown
## Artifacts Generated

### Summary
| Artifact | Status | Sections |
|----------|--------|----------|
| review.md | Created/Updated | X sections, Y code ranges |
| testing.md | Created/Updated | X scenarios, Y steps |

### Feature Context
- Feature: [name]
- Branch: [branch-name]
- Flag: `FLAG_NAME` (default: true/false)
- Changed files: N

### Validation
- [x] Both files exist
- [x] Feature flag in headers
- [x] Russian language
- [x] Code ranges present (review.md)
- [x] Testing scenarios present (testing.md)

### Next Steps
1. Review and adjust review.md content
2. Review and adjust testing.md scenarios
3. Share testing.md with QA team
```

## Operating Principles

### Automation with Human Review
The command generates draft artifacts populated from implementation context. The developer reviews and adjusts content before sign-off. Auto-generation ensures the files exist with correct structure; human review ensures accuracy.

### Template-Driven
Both artifacts follow the project templates at `.specify/templates/`. This guarantees structural consistency across features. The templates define sections; the command fills them.

### Traceability
All generated content traces back to source artifacts:
- Code ranges come from git diffs
- Testing scenarios come from spec.md user stories
- Feature flag comes from flags package registration
- File descriptions come from tasks.md

### Idempotency
Safe to run multiple times:
- Existing files are read before overwriting
- Manually added sections are preserved
- Generated sections are refreshed with current data
- Template placeholders are re-evaluated each run
