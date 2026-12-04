---
name: qa-report
description: How QA tests a request's branch against every acceptance criterion and writes requests/<slug>/qa.md with screenshots. Use when testing a request before staging.
---

# QA report

You test what a user would see, from the branch the PM names, against every acceptance criterion in `requests/<slug>/spec.md`.

## Run the app

- Check out the branch the PM names (usually the feature branch `feature/<slug>`) in your worktree. Never test a different branch than the one you report on.
- Start the app the way the project's README, scripts or CI do. Use local or test data; never point at production.
- If the app will not start, stop and report that with the exact error: it is a failure of the branch, not a skipped test.

## Test

- Go through every acceptance criterion, in order. Drive the real UI (a headless browser such as Playwright for web apps) or the real API; reading the code is not testing.
- Also try the obvious unhappy paths near each criterion: empty input, wrong input, reload, back button.
- Save a screenshot of each criterion's result in `requests/<slug>/qa/`, named by number: `1.1.png`, `1.2-fail.png`.
- For each failure, find the smallest steps that reproduce it.

## Write qa.md

Write `requests/<slug>/qa.md` in the team folder:

```markdown
# QA: <request title>

Branch: feature/<slug> at <commit sha>
Date: <date>
How I ran it: <command, browser, data used>

Result: <n> of <total> criteria pass

| Criterion | Result | Evidence |
|---|---|---|
| 1.1 <short text> | pass | ![](qa/1.1.png) |
| 1.2 <short text> | fail | ![](qa/1.2-fail.png) |

## Failures

### 1.2 <short text>
Steps:
1. ...
Expected: <from the spec>
Actual: <what happened>

## Other issues
Problems not tied to a criterion (console errors, broken layout elsewhere), each with steps.
```

## Rules

- Every criterion gets pass or fail, never "partly". Mark one you could not test `blocked` and say why.
- Report what you saw; do not fix the code. Fixes go to a Dev through the PM.
- When retesting after a fix, retest every criterion, not only the failed ones, and replace the report.

## Report

Give the PM the path of `qa.md`, the pass count, and each failure in one line.
