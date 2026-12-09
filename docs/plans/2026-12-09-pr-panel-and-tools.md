# PR panel and Tools button, from the window-shell prototype

The prototype the user signed off is `.ui-review/prototypes/window-shell.html` on `feat/window-shell-v2`. This plan brings four parts of it into the desktop app.

## Decisions

- Reply stays in a thread's actions, though the prototype doesn't draw it.
- The Conversation runs oldest first, as GitHub's does, with the comment box last.
- Events GitHub's `gh pr view` doesn't date (review requested, a check failing) aren't drawn as timeline rows. The failed checks and the conflict go last, where they hold the merge back now.
- The `Sent` tracking stays as it is (a fix is in hand until the agent pushes, stops, or GitHub shows it done). Only how it's drawn changes.

## 1. Tools button

The pane whose top-right corner is the main area's (the zoomed pane while one is) gets a button after Expand. It opens a popover of Terminal, Browser, Files, Changes and Pull request, each with its shortcut; a single panel already open has a dot.

Picking one:
- A single panel already open is shown where it is.
- With one pane drawn and room to split, the tool opens in a new pane on the right.
- Otherwise it opens as a tab in the corner pane. Terminal and Browser always open a new one.

Code: `panels/tools.rs` holds `corner(layout, bounds) -> Option<PaneId>` and `tool_target(drawn, corner, room) -> Target` as free functions over plain data, and the button and popover. `Desktop` handles a new `PanelsEvent::Tool(Panel, PaneId)` through `pick_panel` and `drop_panel`.

## 2. PR Overview

- Order: title, byline, the action row, the properties, the description.
- The action row: the merge split button, then `Send N fixes to agent`. N counts failed checks, open threads and the conflict not yet sent. Once all of it is sent and in hand, the button is `Open session`, which shows the agent's session.
- Under the row, a checkbox: Delete the worktree after merging.
- The fix, conflict and fixing callout cards go. What a send covers moves into the Send button's tooltip; why the merge is held moves into the merge button's tooltip.
- Draft and merged PRs keep their current controls.

Code: a plain `FixAction` computed by `fix_action(pr, fixing, observe_only)` in `pull_request.rs`; `merge_bar.rs` draws the row.

## 3. PR Conversation

- Oldest first; the Unresolved/All filter goes. Resolved threads stay folded to a line, as they do now.
- New rows, each a muted line with an icon: the PR opened, commits pushed (consecutive commits between other rows grouped), merged or closed at the end.
- A failed check and the conflict are entries at the end with their actions: Send to agent, plus Re-run for a check GitHub Actions ran.
- A thread's actions: Reply, Resolve, Apply suggestion (only when a comment carries a suggestion and the thread isn't outdated), Send to agent. Once sent: "Sent to agent" and Open session.
- `Send to {agent}` becomes `Send to agent` with a robot icon (Keyline's `bot`, added as `agent.svg`).
- The tab's badge counts what is left to fix instead of every comment.

Code: `timeline.rs` gains `Entry::Opened`, `Entry::Commits(Vec<usize>)`, `Entry::Check(usize)`, `Entry::Conflict`, `Entry::Ended`.

## 4. Apply suggestion and Re-run

- `git::github`: the threads query also reads `startLine`; `run_id(url)` reads an Actions run id from a check's link; `rerun_argv(id)` is `gh run rerun <id> --failed`.
- `git::suggestion`: `suggestion(body)` reads a comment's first ```` ```suggestion ```` block; `suggested(thread)` picks the newest one and the lines it covers; `apply_suggestion` writes and stages them.
- Apply suggestion: off the UI thread, refuses when the file has uncommitted changes, writes the file, commits only that path ("Apply suggestion from @who"), pushes, then resolves the thread.
- Re-run: runs `rerun_argv` through `run_gh`, then refreshes the PR.

## Done when

1. The Tools button shows only on the corner pane and opens each tool by the rules above; `corner` and `tool_target` have tests.
2. The Overview shows the action row under the byline and no callout cards; `fix_action` has tests for counting, the conflict, and the sent state.
3. The Conversation runs oldest first with no filter and draws the opened, commits, check, conflict and end rows; `timeline` has tests for them.
4. Apply suggestion commits and pushes one file on a temp repo in a test; `suggestion`, `apply_suggestion` and `run_id` have tests, awkward input included.
5. `cargo fmt --all`, `cargo build --workspace`, `cargo clippy --workspace --all-targets -- -D warnings` and `cargo test --workspace` pass, and capture screens before and after show the Overview, the Conversation and the Tools popover.
