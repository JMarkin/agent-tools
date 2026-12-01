---
name: "speckit-brainstorm"
description: "Use when the user has a vague or half-formed feature idea and needs to explore intent, requirements, and design through dialogue before the feature is written into a spec. Triggers: one-line feature wishes ('let's add X'), 'what if we...' ideas, vague goals or complaints, features with no stated constraints."
compatibility: "Requires spec-kit project structure with .specify/ directory"
metadata:
  author: "speckit-template"
  source: "adapted from superpowers:brainstorming"
---

# Brainstorming Ideas Into Specs

Turn a raw idea into an approved, well-scoped feature description through collaborative dialogue. The description feeds into `/speckit-specify`, which writes `specs/<name>/spec.md` and starts the spec-kit pipeline.

<HARD-GATE>
Do NOT invoke /speckit-specify, write any spec, write code, or take any implementation action until you have presented the design and the user has approved it. This applies to every idea, regardless of perceived simplicity.
</HARD-GATE>

## When to Use

Use when the user's request is underspecified: a one-liner feature wish, a "what if we...", a vague goal, a complaint without a concrete ask. When the user already provides a precise, scoped feature description, skip brainstorming and run `/speckit-specify` directly.

## Anti-Patterns: "Too Simple" and "Just Make It Happen"

Two rationalizations kill the design gate. Both are excuses, not exceptions:

| Excuse | Reality |
| -------- | --------- |
| "This is too simple to need a design" | Simple ideas hide the most unexamined assumptions. The design can be a few sentences, but it must be presented and approved. |
| "The user said don't ask questions, just build it" | Impatience does not authorize skipping the gate or batching questions. Ask the minimum (2-3 high-impact questions TOTAL, one per message), keep the design short, and still get approval before /speckit-specify. |
| "I know best, I'll decide myself" | You propose, the user disposes. Present 2-3 approaches with a recommendation; the user chooses. |

Red flags — STOP and go back to the design gate:

- You are about to run /speckit-specify, write a plan, or write code before presenting a design
- You have decided the tech stack or architecture without user approval
- You are making assumptions about scope, users, or success criteria without stating them
- You skipped asking ANY questions because "it's obvious"
- You listed 2+ questions in a single message

## Checklist

Create a task for each item and complete it in order:

1. **Explore project context** — read files, docs, recent commits, and `.specify/memory/constitution.md` for governance constraints and conventions
2. **Assess scope** — if the idea covers multiple independent subsystems, decompose: list the pieces, how they relate, build order. Then brainstorm the first piece through the normal flow
3. **Ask clarifying questions** — EXACTLY ONE per message, always. Total session budget: 2-3 questions unless the user is engaged. Prefer multiple choice. Never batch questions to save the user time — one focused question is faster to answer than a list
4. **Propose 2-3 approaches** — with trade-offs, lead with your recommendation and reasoning
5. **Present the design** — in sections scaled to their complexity, get approval after each
6. **Present the refined feature description** — WHAT and WHY only, get explicit approval
7. **Hand off to /speckit-specify** — pass the approved description as the command arguments

## The Process

**Explore context first.** Read the project structure, constitution (test-first, tech stack, branch conventions), recent commits, and relevant docs. Follow existing patterns.

**Ask exactly one question per message.** Never dump a question list, never number two questions in one reply — batching under time pressure is the classic failure. Focus on purpose, constraints, and success criteria — not tech stack. Tech stack, APIs, and code structure are the plan phase's job.

**YAGNI ruthlessly.** Cut unnecessary features from every approach and design. If it can be deferred, defer it.

**Decompose big ideas.** "Build a platform with chat, billing, analytics" is not one feature. Identify the independent pieces, their relationships, and the build order. Then brainstorm the first piece through the normal flow.

**Propose approaches.** 2-3 options with trade-offs. Lead with your recommendation and explain why. Be ready to go back and clarify if something does not make sense.

**Present the design** in sections: architecture, components, data flow, error handling, testing. A few sentences for straightforward ideas, up to 200-300 words for nuanced ones. Ask after each section whether it looks right.

**In existing codebases:** propose targeted improvements to code that affects the work (overgrown files, unclear boundaries), but no unrelated refactoring.

## Handoff (terminal state)

The terminal state is `/speckit-specify` — NOT writing-plans, NOT a separate design doc. The spec created by specify is the design artifact.

1. Present the refined feature description: WHAT users need and WHY. No implementation details.
2. Get explicit user approval.
3. Invoke the `/speckit-specify` skill with the approved description as arguments (same session, so the dialogue context carries over). If the command cannot be invoked from here, state it exactly: `/speckit-specify <description>`.

The description is embedded in the spec's Input section, so nothing decided in the brainstorm is lost. The spec then flows through `/speckit-clarify` → `/speckit-plan` → `/speckit-tasks` → `/speckit-implement`.

## Pre-Execution Checks (hooks)

Check `.specify/extensions.yml` for hooks under `hooks.before_brainstorm`:

- None registered → skip silently
- Mandatory hook (`optional: false`) → invoke it and wait for the result before continuing
- Optional hook (`optional: true`) → show the command and description, let the user decide

Repeat for `hooks.after_brainstorm` before the Completion Report.

## Completion Report

Report to the user:

- What was decided: scope, chosen approach, explicit out-of-scope
- The full refined feature description, ready to paste
- Suggested next command: `/speckit-specify <description>`

## Done When

- [ ] Design presented and approved by the user
- [ ] Refined feature description agreed and handed off to /speckit-specify
- [ ] Completion report delivered with the next command
