# The sidebar shows the sessions you are working on

With a few dozen worktrees the sidebar lists everything, and the handful in use is lost in it. After this, a switch in the list's header narrows it to the active sessions. The rest fold into one line per project and stay a click away.

## Words

- **Row**: one worktree or Local on the sidebar, with all the sessions in it.
- **Active**: a row the sidebar lists. **Quiet**: a row it folds away. "Focus" is taken: ⌘. is the Focus layout, which hides the whole sidebar.

## The rule

A row is active while any of these holds:

- it is the open one, pinned, holds a pinned session, or was told to **Keep active**;
- its mark says something: needs you, failed, done and not read, working, setting up;
- it last moved within **Quiet after** (4 hours, 1 day, 3 days, 1 week; 1 day unless changed).

A worktree whose pull request merged is quiet as soon as its mark says nothing, whatever its age. A row whose age isn't known stays active.

"Last moved" is the session's `updatedAt`, the age the row already prints, so a row leaves as that age passes the limit. A worktree with no session goes by when it was made. pocketd keeps it across restarts. It keeps no time of the last prompt, and none is added.

## What it looks like

1. **Header.** `Active 9  All 29` replaces the word Sessions. All is today's list, and the default. ⌘⇧H switches.
2. **A line under a project's rows**: `2 working · 7 quiet`. Either half opens its own rows below. It never wraps.
3. **Working rows fold too**, once a project has two or more that aren't open, pinned or kept. One that asks, fails or finishes comes back as a row.
4. **Quiet projects**, a shelf at the bottom, holds the projects with nothing active, and those of a group all of whose projects are quiet. A pinned project and the open one stay where they are. An empty group keeps its hint.
5. **Grouped by None or Status**, quiet rows go on the shelf as rows, and working ones stay in the list. A pinned project keeps its own line.
6. **Leaving.** A row that turns quiet, or joins the working count, stays two seconds, and until the pointer is off the list. So the row you just left stays while you click through the list. Changing between Active and All, or picking a menu item, folds at once.
7. **Filtering** searches everything, as now.
8. **Agent icon.** With Model on in Settings › Details on each row, the agent's icon comes before the model.

A project the user folded stays folded: its row already carries the count of what needs them.

## Where it goes

- `store::sections`: `active_only`, `quiet_after`, `kept`. This desktop's view, like the sort and the folds beside them.
- `pocket/src/sidebar/quiet.rs`: the rule and where each row stands, over plain data. `Quiet::observe` runs once a sync, before the header and the list read it.
- `sections.rs` builds no row for what is folded; `aside.rs` draws the line and the shelf, `header.rs` the switch and the Quiet after menu.

## Not here

- Answering a session from the sidebar. The controls belong to `Inbox`; taking them out is its own change.
- The Chats section, and the iOS app.

## Done when

- A `desktop.json` from before draws the list it drew.
- A row at exactly the limit is active, one a millisecond past it is quiet.
- A row whose mark says something is never folded into quiet, nor is a pinned, kept or open one.
- Every row is in exactly one place: listed, working, quiet, or in a project on the shelf.
- The worst case (150-character titles, thousands of lines changed, 1,000 sessions, long group names, a folded group with a session waiting, pinned rows of every kind) keeps the count line on one line at the narrowest sidebar, and every row reachable.
- One frame's draw with 66 sessions and 1,200 changed files is no slower than before, in either list.
