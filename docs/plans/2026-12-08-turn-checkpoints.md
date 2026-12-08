# Turn checkpoints and "Edit from here"

## Why

An agent in Auto or Full access can change dozens of files in one turn, and Zoes has no way to see what a single turn did or to take it back:

- The Changes panel shows the whole worktree against `HEAD`. In a repo with 1000+ changed files you can't tell which 12 files the last prompt touched.
- Undoing by hand (`git restore`, `git checkout`) also wipes the user's own edits and other sessions' work on the same checkout (Locals), can't return to a point between two turns that never became a commit, and leaves the agent believing its code is still there.
- Claude's own `/rewind` and `/checkpoint` show as "Unsupported" (`crates/chat/src/adapter/claude.rs:62,79`, iOS `ChatModel/Adapter.swift:145-146`).
- On the iPhone there is no git at all, so reviewing and undoing an agent's work isn't possible.

T3 Code ships this: a hidden git checkpoint per turn (`refs/t3/checkpoints/<thread>/turn/<n>`, captured with a scratch index), a "Turn N" scope in its diff panel, and an "Edit from here" action under each user message that rewinds the chat (Codex `thread/revert`, Claude `resumeSessionAt`) and optionally the files.

## What the user gets

1. Under each user message in a chat, next to Copy and the time: **Edit from here**. It opens a sheet:
   - **Rewind chat** (default): the conversation goes back to before this message, and the message's text and attachments return to the composer. Files stay as they are.
   - **Rewind chat and files**: as above, and every file this session's turns changed from this message on goes back to how it was before it.
   - **Cancel**.
2. Under each answer, a chip with what the turn changed: `7 files +120 −34`. Clicking it opens the turn's diff.
3. In the Changes panel's scope menu, **Turns**: Latest turn, Turn 1…N. Each shows exactly what that turn changed, even when the worktree has 1200 other changed files.
4. The same on the iPhone: "Edit from here" in a prompt's context menu, and the chip opens the turn's diff.

## Proven before planning (2026-12-08)

Every mechanism this plan relies on was run on this Linux machine. The scripts are in `docs/plans/2026-12-08-turn-checkpoints/`. Each test gives the agent the codeword ALPHA in turn 1 and BETA in turn 2, rewinds to before the BETA message, then asks for every codeword. The control is the same run without the rewind.

| Agent (version) | Mechanism | After rewind | Control |
|---|---|---|---|
| Claude Code 2.1.339 (`claude_rewind.sh`) | `--resume <id> --resume-session-at <uuid of the last assistant message to keep>` | `ALPHA` | `ALPHA, BETA` |
| Codex 0.174.0 (`codex_revert.py`) | app-server `thread/revert {threadId, beforeTurnId}` | `ALPHA` | `ALPHA, BETA` |
| Pi (`pi_fork.py`, against `fake_llm.py`) | RPC `fork {entryId}` of the BETA prompt; returns its text | `ALPHA` (history sent to the model held only ALPHA) | `ALPHA, BETA` |
| Antigravity `agy` 1.5.25 (`acp_portable.py`) | Portable: `session/new` + transcript of the kept turns as context | `ALPHA` | `ALPHA, BETA` |

Findings that shape the design:

- **Claude** rewrites the same session: after `--resume-session-at`, a plain `--resume` of that session id also answers `ALPHA`. The session id doesn't change.
- **Codex** `thread/revert` "only changes persisted conversation history. It does not revert local file changes" (its schema). The thread id doesn't change. `thread/fork` with `lastTurnId` exists as a non-destructive alternative.
- **Pi** `fork` opens a new session file from that message and hands back the prompt text, which is exactly "Edit from here". omp speaks the same RPC.
- **ACP has no "rewind to message X".** `initialize` (`acp_caps.py`) reports `sessionCapabilities.fork` for agy and OpenCode 2.4.6 (whole-session copy, no point in time) and only `list` for Cursor CLI. So every ACP agent (Antigravity, OpenCode, Cursor CLI, Grok Build, Hermes, fx) takes the portable path. OpenCode has a native revert in its own HTTP API, but Zoes talks ACP to it; using it is a later option.
- **Git checkpoint** (`git_checkpoint.sh`, 20,000 tracked files, 1,200 changed by the user, one file staged, an ignored `.env` and `node_modules`):
  - Capture takes 140–157 ms. Restoring only the turn's 3 paths takes 19 ms.
  - `HEAD`, the index (`git write-tree`), the stash and the branch are byte-for-byte unchanged after capture and after restore.
  - The user's own edits on other files survive the restore, and ignored files are never touched.
  - The checkpoint commits are not in the branch's log but **are** visible to `git log --all` and `rev-list --all`.

## Decisions

### Where checkpoints live

1. **pocketd owns checkpoints**, on the machine that runs the session, as `CLAUDE.md` requires for shared state. A new package `internal/checkpoint` does the git work; the desktop and iPhone only render and request.
2. **Refs:** `refs/anywhere/checkpoints/<session>/<turn>/start` and `…/end`, next to the existing `refs/anywhere/handoff/<id>` (internal ids stay `anywhere`, as the rebrand plan decided). They are never pushed (not under `refs/heads` or `refs/tags`) and keep their objects alive through `git gc`.
3. **Capture** is the handoff's proven recipe (`crates/handoff/src/pack.rs:33-46`) ported to Go: `read-tree HEAD` into a scratch `GIT_INDEX_FILE` under the git dir, `add -A -- :/`, `write-tree`, `commit-tree -p HEAD`, `update-ref`. It runs through `gitcmd.Command` (so repo config can't run programs) with the scratch index set in `cmd.Env`, and under `gitview.Service.lock` for the repo. An unborn branch (no `HEAD`) starts from the empty tree and the commit has no parent.
4. **Untracked files larger than 20 MB** are left out of the checkpoint, and the checkpoint records their paths. They are never restored or deleted by a rewind, and the sheet names them.
5. **A projection table** `checkpoints` in `orchestrator.db` (`009_checkpoints.sql`): session id, turn id, the seq of the user item that started the turn, start and end shas, `HEAD` and branch at start, file/added/removed counts, skipped paths, status (`captured`, `partial`, `unavailable`), created-at. It is **not** in `Prune`'s 24h delete list (`store.go:102-117`); rows and refs go when the session is deleted, and only the newest 200 turns per session are kept.
6. **Everything that walks all refs leaves `refs/anywhere/*` out.** Today that is `git::commit_count` (`crates/git/src/git.rs:304`, `rev-list --count --all`), which Scratch uses to decide whether a folder holds work (`project/src/scratch.rs:65`). Checkpoints would make every scratch folder look like it has commits. Fix it with `--exclude=refs/anywhere/* --all`, pinned by a test, in its own PR before the feature (refactors change no behaviour; this is a bug the feature would expose). The git graph is safe: it lists only `refs/heads` and `refs/remotes` (`graph.rs:146`).

### When to capture

7. **Start checkpoint: before the agent sees the prompt.** `OnTurn` fires after the agent has started (`orch/sink.go:177-181`), which is too late. The only point that runs before delivery is the `EffTurnStart` effect → `orchhost.prompt()` (`orchhost/orchhost.go:120,217`), which every chat prompt goes through. Capture there, then deliver. It costs ~150 ms on a big dirty repo, which is within the time an agent takes to make its first edit. Capture has a 3 s cap: past it, the prompt goes out anyway and that turn's status is `unavailable`.
8. **End checkpoint: on turn end**, from the `OnTurn` hook (`cmd/pocketd/orchestrator.go:124`) in a background task. It never delays the next prompt; the next start checkpoint waits for it on the same lock.
9. **Chat sessions only.** Terminal sessions skip `EffTurnStart` when text is typed into the TUI, so they get nothing in this plan. Claude and Codex terminals report turn ends, so per-turn diffs there could come later.
10. **Host sessions are captured by the host's own pocketd.** The local mirror of a host's session (`hosts.Tagged(id)`, `cmd/pocketd/hosts.go:33`) never captures. Requests for a host session are forwarded to it like other orchestrator verbs (`orchhost.go:266-290` gets the new effects).
11. **Messages sent mid-turn** (Claude's `SendWhileWorking`, Codex steer) belong to the running turn and get no "Edit from here" of their own. Only a user item that started a turn has one.

### Rewinding the chat

12. **"Edit from here" rewinds to just before the chosen user item**, which started turn N:

| Agent | How the conversation goes back | Session id after |
|---|---|---|
| Claude (chat) | Restart the chat runner with `--resume <id> --resume-session-at <uuid of the last assistant message of turn N−1>`, through `daemon/switch.go:177 restart` | Same |
| Codex | `thread/revert {threadId, beforeTurnId: <Codex turn id of N>}` on the live app-server | Same |
| Pi, omp | RPC `fork {entryId of the item}`, then follow the new session file | New (Pi's) |
| Every ACP agent | Portable: `session/new` in the same cwd; the next prompt carries the transcript of turns 1…N−1 as context, built by the same code as `thread_transfer`'s `SourcePoint` path (`mcp/tools_b.go:210`) | New (ACP's) |

The Zoes session (agent id, sidebar row, worktree) never changes. Only the provider's own session id may.

13. **Native ids must be recorded as items arrive**: the Claude message `uuid` of each assistant line, the Codex `turn.id`, the Pi `entryId` of each user prompt. They go into the `checkpoints` row (or the item store) so a rewind never guesses by matching text.
14. **Zoes's own transcript is cut at the item**: items from that seq on are removed from the store and the timeline. The epoch is bumped so every client reloads (`timeline.go:123`). A `session.rewound` event records it.
15. **The prompt returns to the composer** on the client that asked: desktop `chat_take_back` (`composer/queue.rs:302`), iOS `ChatStore.restore` (`ChatStore.swift:661`). Attachments come back with it. Text already in the composer is kept above it, as today.
16. **A turn in progress is stopped first**, through the existing interrupt. A session whose agent is starting or closing can't be rewound.

### Rewinding files

17. **Only this session's paths go back.** The set is the union of the paths changed by this session's turns N…latest (start→end diffs). Each goes back to its content in turn N's start checkpoint, and a path that didn't exist there is deleted. Files no turn of this session touched (the user's own edits, other sessions' work) are left alone. Restore reads blobs through a scratch index (`read-tree` + `checkout-index -f -- <paths>`), so modes and symlinks come back and the user's index is untouched.
18. **A pre-rewind checkpoint is captured first.** If any write fails, every restored path goes back to it. It is kept so a later "Undo rewind" can restore files (the conversation can't be un-rewound for Codex, so Undo is files only and says so). Undo is a follow-up, not in these PRs.
19. **The sheet warns before overwriting someone else's work**, listing the paths, when:
    - the user edited one of those paths since the turn that last changed it (current content ≠ that turn's end checkpoint);
    - another live session on the same checkout (Locals included; copy `wsserver/workspace.go:600 openIn`, keeping `Local != ""`) changed one of them in a turn after turn N.
20. **Commits and branches.** If `HEAD` moved since turn N started (the agent committed), files still go back but the commits stay. The sheet says so ("2 commits made after this message stay; their changes come back as uncommitted"). If the branch changed, "Rewind chat and files" is disabled with the reason, and "Rewind chat" still works.

### Wire protocol

21. New capability `checkpoint.v1`, checked like `git.v1`/`compare.v1` (`wsserver/git.go:45`). A client shows the chip, the Turns scope and "Edit from here" only for sessions whose pocketd has it, because hosts can run older versions.
22. New verbs, each with a TS schema (`packages/protocol/src/messages.ts`), golden frames (`internal/proto/testdata/golden/{client,server}`) and a scope in `internal/peer/check.go`:
    - `checkpoint.list {agent}` (Read) → `[{turn, item, start, end, head, branch, files, added, removed, skipped, status}]`.
    - `checkpoint.preview_rewind {agent, item}` (Read) → the paths that would change, the warnings of decision 19, commits made since, skipped files. The sheet opens at once and fills in from this, as the delete-worktree sheet does (`removal.rs:174-240`).
    - `checkpoint.rewind {agent, item, files}` (Drive) → `{prompt, attachments, restored, failed}`. Dispatched as an orchestrator command (`CmdSessionRewind`, effect `EffSessionRewind`) so it is ordered with prompts in the session's lane.
    - Server push `checkpoint.updated {agent, turn}` when a checkpoint lands, so chips appear without polling.
23. **Turn diffs.** The desktop already reads diffs with git through `hosts::runner_for` (local or a remote host's `exec`), so it diffs `start..end` itself: new `At::Range(from, to)` in `git_ui/diff.rs:47` and a `compare::read` variant for two shas. The iPhone asks pocketd: `DiffAt{kind:"range", from, to}` in `git.diff`/`git.compare` (`proto/git.go:29`, `gitview/compare.go`).

### UI

24. **Desktop:**
    - "Edit from here" is an icon in `user_bubble::actions` (`chat/user_bubble.rs:219-228`), beside Copy and the time, with the same tooltip pattern (`meta::action`). It shows on hover like the existing actions and is disabled with a tooltip while the session is working.
    - The sheet is a new `Confirm::Rewind` on the three-button `SwitchAgent` template (`modals/confirm.rs:459-462`): primary "Rewind chat", second "Rewind chat and files" (destructive style), Cancel.
    - The chip sits in the answer's meta row (`chat/meta.rs:43-68`, next to "Retry this turn").
    - "Turns" is a section in `changes/scope.rs` `scope_menu` (`:61`).
    - Chips and counts come from `checkpoint.list` and the push, never computed in render.
25. **iOS:** "Edit from here" in `PromptBubble`'s context menu (`FeatureChat/PromptBubble.swift:16-18`), a confirmation dialog with the same three choices, the chip on the answer opening `DiffScreen` with the range.
26. **Words:** "Edit from here", "Rewind chat", "Rewind chat and files", "This turn changed 7 files". The sheet's body says what happens to the files in plain words, including what is left alone.

## Steps

Seven PRs, each green on the full gate (`cargo fmt/build/clippy/test`, gofmt, `go vet`, staticcheck, protocol goldens, `swift test`).

1. **fix(desktop): leave `refs/anywhere` out of `commit_count`.** A test makes a scratch repo, adds a commit under `refs/anywhere/checkpoints/…`, and asserts `work()` still reports 0 commits.
2. **pocketd: `internal/checkpoint`.** Capture, diff stat, restore paths, delete refs. No caller yet. Tests against temp repos (`gitview/helpers_test.go` helpers), one per behaviour:
   - capture leaves `HEAD`, index, stash and branch unchanged;
   - capture includes untracked files and skips ignored ones;
   - an untracked file over 20 MB is skipped and reported;
   - an unborn branch captures from the empty tree;
   - restore brings back edits, deletions, new files, renames (as delete + add), the exec bit and symlinks;
   - restore leaves paths outside the set alone;
   - restore of a path absent at the checkpoint deletes it;
   - a failed restore puts every path back to the pre-rewind checkpoint;
   - two captures on the same repo at once serialize, and both refs are complete;
   - a benchmark on 20k files / 1.2k changed stays under 300 ms (fails the test above 1 s, so CI noise doesn't flake it).
3. **pocketd: capture per turn.** Migration `009_checkpoints.sql`, capture in `orchhost.prompt()` before delivery and in `OnTurn` at the end, native ids recorded (decision 13), retention, deletion with the session, `checkpoint.list`, `checkpoint.updated`, `checkpoint.v1`, goldens. Tests:
   - store: the migration, rows survive `Prune`, rows and refs go with the session, retention keeps 200;
   - e2e (`e2e/chat_test.go` style, `fakeclaude` `run <cmd>` to change files): two turns that change files give two checkpoints with the right counts; a mid-turn message makes no new checkpoint; a host-tagged mirror never captures; capture past the cap delivers the prompt and marks `unavailable`.
4. **pocketd: rewind.** `checkpoint.preview_rewind`, `checkpoint.rewind`, `CmdSessionRewind`, the four provider paths of decision 12, the transcript cut and epoch bump, the file restore with warnings. The fakes learn the real mechanisms:
   - `fakeclaude` accepts `--resume-session-at` and answers from the history up to that uuid;
   - `codextest` implements `thread/revert`;
   - `fakepi` implements `get_fork_messages` and `fork`;
   - `fakeacp` records the first prompt of a new session.

   e2e per provider family: turn 1 creates `a.txt`, turn 2 edits `a.txt` and creates `b.txt`, rewind to the turn-2 prompt:
   - with files: `b.txt` is gone, `a.txt` is as after turn 1;
   - without files: both stay;
   - either way: the transcript ends after turn 1, the prompt text comes back, and the fake shows the agent's history ends after turn 1 (Claude: the uuid passed; Codex: `beforeTurnId`; Pi: the forked entry; ACP: the seeded transcript).

   Plus:
   - a user edit to `a.txt` after turn 2 is reported by `preview_rewind`;
   - a file another session changed is never restored;
   - a branch switch disables files;
   - a turn in progress is stopped first.
5. **Desktop.** `At::Range`, the two-sha compare, the Turns scope, the chip, "Edit from here", `Confirm::Rewind`, take-back on success, the `checkpoint.v1` gate. Logic on plain types with tests beside it:
   - which user items offer the action;
   - the sheet's text for each warning and for commits made since;
   - the scope menu's rows;
   - `CompareView` landing a range.

   Capture screens before and after (`.ui-review/fixture/capture.sh`; a fixture chat with checkpoints in `.ui-review/fixture/chat/`): bubble hover, sheet (plain, with warnings, files disabled), chip, Turns scope, turn diff.
6. **iOS.** Wire types, the context-menu action, the dialog, the chip and range diff. `swift test` for the wire types and the store's restore-on-rewind.
7. **Docs and changelog.** `packages/web` docs page for checkpoints, including what is never captured (terminal sessions, ignored files, files over 20 MB).

## Proving it works

The PR tests above run in CI with fakes. On top of them, before merging steps 4–6:

1. **Real agents, end to end through pocketd.** Add `e2e/checkpoint_real_test.go`, skipped unless `ZOES_REAL_AGENTS=1`. For every agent found on `PATH` it starts a chat through `agent.create` in a temp repo and runs the codeword test of "Proven before planning" plus the file test of step 4, through `checkpoint.rewind`. It prints a table like the one above.

   Run it on this machine for Claude, Codex, Antigravity (`agy`), OpenCode, Cursor CLI and Grok. Pi and omp run against `fake_llm.py` (an OpenAI-compatible endpoint whose answer lists the codewords in the history it receives) when no account is signed in. Paste the table into each PR.
2. **Performance against the baselines in `CLAUDE.md`.** Run capture mode with `FIXTURE_SESSIONS=60 FIXTURE_CHANGED=1200` and confirm the frame draw stays at 5–7 ms p50 with chips on every turn. In a release build, measure prompt-to-first-token delay with and without the start checkpoint on a 1200-changed repo. Temporary timings are tagged `[DEBUG-checkpoint]` and removed.
3. **By hand on the installed app**, with `verify-anywhere`, on the desktop (Linux and macOS) and the iPhone:
   - rewind chat only;
   - rewind with files while a second Local session works in the same checkout;
   - a session on a remote host;
   - an older host pocketd without `checkpoint.v1`, where nothing shows.

## Out of scope

- Terminal sessions (decision 9).
- Undo of a rewind (decision 18).
- OpenCode's native revert over its HTTP API.
- Submodules: a submodule's own files are not captured, and the docs say so.
- Checkpoints that survive deleting the session.
