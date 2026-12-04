---
name: spec
description: How the PM writes requests/<slug>/spec.md - user stories with numbered acceptance criteria that the Designer, Tech Lead, Devs and QA all work from. Use when writing or updating a request's spec.
---

# Writing the spec

The spec is the contract for a request. The Designer draws it, the Tech Lead designs against it, Devs build it, QA tests every acceptance criterion in it, and the client approves it. Write it in the client's words and the client's language (the one they write to you in), not in code.

## Before writing

- Discovery is done: you know the goals, the users, the main flows, what is out of scope and where the request ships (staging then production, or staging only).
- Read `NOTES.md` in the team folder and the parts of the project the request touches (README, existing screens, routes), so the spec fits what already exists.

## Shape

Write `requests/<slug>/spec.md` in the team folder:

```markdown
# <Request title>

Slug: <slug>
Ships to: staging, then production   (or: staging only)
Status: draft | approved by the client on <date>

## Goal
One or two sentences: what changes for whom, and why.

## Users
Who uses this (roles, permissions).

## Stories

### 1. <Story title>
As a <user>, I want <action>, so that <outcome>.

Acceptance criteria:
- 1.1 Given <state>, when <action>, then <observable result>.
- 1.2 ...

### 2. <Story title>
...

## Out of scope
- What this request does not do.

## Open questions
- Anything still undecided (empty before approval).
```

## Rules for acceptance criteria

- Number them `<story>.<n>` (1.1, 1.2, 2.1). QA reports pass or fail per number, so never renumber an approved criterion; add new ones at the end of their story.
- Each one is observable by someone using the app: a screen, a message, a saved value, an email sent. "Fast" or "intuitive" is not testable; "the list shows within 2 seconds for 1000 rows" is.
- Cover the unhappy paths: empty states, invalid input, no permission, network or server errors.
- One behaviour per criterion.

## Approval

Show the client the spec (and the mockups, when there is UI) and ask for explicit approval. Record the date in `Status`. A change after approval goes back to the client, and the spec is updated before anyone builds it. Note decisions that outlive this request in `NOTES.md`.
