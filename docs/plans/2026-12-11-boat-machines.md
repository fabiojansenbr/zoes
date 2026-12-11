# Boat machines: a place to run a session, not a Space

Builds on PR #728 (Boat machines as linked hosts that sleep when idle). Prototype: `.ui-review/prototypes/boat-handoff.html`, variant "Footer menu".

## Why

PR #728 makes a Boat machine a linked host, so it shows up like one: an item in the rail, a row under Other machines, its own Space. A Boat machine is rented and disposable, though. The user wants one thing from it: run this session somewhere bigger or always-on, then bring the work back. Three things are in the way:

- **Machines pile up in the rail.** A Space per machine, each one sleeping most of the day.
- **Sign-in is a pasted API key.** The user goes to boat.dev, makes a key and pastes it. Boat has OAuth for this ("Sign in with boat").
- **A new machine is empty.** Handoff needs the project already cloned and the agent signed in on the destination (`crates/handoff/src/checks.rs`). On a new machine both are missing, so the sheet shows commands to run by hand.

t3boat (github.com/paukraft/t3boat) shows the machine side working: clone over HTTPS with the GitHub login Boat gives each sandbox, write the `.env` files in, and sign the agent in on the machine. It doesn't move a session; the user starts a new thread there and brings work back with a PR. Zoes adds what it already has: the handoff bundle and the forked transcript.

## Decisions

### Where Boat shows

1. A Boat machine is never a Space. The rail and the sidebar's machine header leave it out. Internally it stays a linked host (`hosts.boat` set), so the remote client, `host.wake` and handoff work on it unchanged.
2. A session moved to Boat stays in its project in the sidebar, in the Space it was in. Its row shows the Boat glyph and the machine's name; asleep, a moon.
3. The entry point is the machine line under the composer ("This Mac ⌄"). Its menu lists This Mac and your hosts, then a **Boat** group: each Boat machine with size, state and price, then "New Boat machine…". Picking a machine moves the session there.
4. Settings › Machines lists Boat machines in their own **Boat** group below Other machines. The group heading carries the account (name, plan, balance, cost today) with New machine and Disconnect. Each row shows state, sessions on it, size, cost today. The row's ⋯ menu offers Wake, Keep awake…, Resize…, Open its session, Delete….
5. No Cloud button in the titlebar and no "Soon" rows for other vendors.

### Signing in

6. Zoes signs in with Boat's OAuth (`docs.boat.dev/oauth-apps`): authorization code with PKCE (S256), a public client (`--no-secret`), redirect to `http://127.0.0.1:<port>/callback`. Zoes is registered once as a Boat OAuth app; its `boatapp_…` client id ships in pocketd.
7. pocketd runs the flow and keeps the tokens, as it keeps every shared setting. `boat.signin` makes it listen on a loopback port and answer with the authorize URL; the desktop opens it in the browser. pocketd exchanges the code, stores the refresh token in the `boat` table in place of `api_key`, and sends `boat.account`. Tokens never appear in a frame or a log. iOS doesn't sign in.
8. Scopes asked for: `account.read sandbox.read sandbox.create sandbox.resume sandbox.stop sandbox.delete ssh`. The user can untick any; pocketd reads the granted `scope` and says which action is missing when one is refused.
9. The access token lives an hour. pocketd refreshes it ahead of expiry and stores the rotated refresh token before using the new access token, since Boat disconnects an app that reuses an old one after a minute. Disconnect revokes at `/oauth2/revoke` and clears the row.
10. The API key path (`boat.connect`) goes. PR #728 isn't released, so no stored key needs migrating.
11. Not connected, the footer menu's Boat group is one row: "Sign in with Boat…, machines that sleep when idle · from $0.018/h". It opens the Run on Boat sheet: Sign in with Boat, what Zoes may do on the account, and a note for new users that Boat runs its own 7-day trial checkout. While the browser is out, the sheet waits with Open again and Cancel; the link lasts 15 minutes.
12. Signed in, the same sheet shows the account line, the trial's 2-hour limit when on trial, a size (Large greyed on the trial), what will move, and **Create cloud-1 & move**.

### Preparing a machine

13. A new Boat machine has git, gh, Node, bun, Python, Go, Rust, Docker, `claude` and `codex` (Boat's base image). Zoes installs pocketd on it at create, as PR #728 does.
14. Handoff gains a **Prepare** step that runs before Pack, only when the destination is a Boat machine and the probe finds something missing. It fixes what `checks.rs` today lists as commands to run by hand:
    - **Project missing**: clone it on the machine from its origin, rewritten to HTTPS (`git@github.com:o/r` → `https://github.com/o/r`), so git uses the GitHub login Boat gives the sandbox. It goes where `clone_dir` says.
    - **Files git ignores**: the project's copy set (root `.env*` and `.worktreeinclude`, `worktree/copy.go`) is written into the clone.
    - **Repo setup**: the repo's own setup (`.zoes/config.json` or `.zoes/setup.sh`, `RepoSetup`) runs in the clone.
    - **Agent not signed in**: see 16–17.
    A project already on the machine skips all of this, so a second move is as fast as a move to a host.
15. Boat has no GitHub connection, so the clone is refused: the move still goes, with a bundle of the branch's full history instead of only what origin lacks, into a fresh repo with origin set. The move card says "cloud-1 can't push: connect GitHub in Boat" with a link. Nothing else changes.
16. Agent sign-in, first choice: Boat's own credential (Agents & Proxying). Boat puts it only in login shells (`/run/ascii-secrets/env.sh`). When pocketd on the machine starts Claude, it reads `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `ANTHROPIC_BASE_URL` and `CLAUDE_CODE_OAUTH_TOKEN` from a clean login shell each time, the way t3boat's launcher does, unless the agent has its own login there. Codex reads `~/.codex/auth.json`, which Boat writes.
17. Second choice, when neither exists: the vendor's own login runs on the machine (`claude auth login`, `codex login`), its localhost callback forwarded to this Mac, so Authorize in the browser lands on the machine. The move card shows "Sign in Claude on cloud-1" with the button; the move waits there and can be cancelled. The credential stays on the machine. This Mac's login is never copied.
18. A Prepare step that fails stops the move at that step, with the reason and Retry, like any handoff step. The machine keeps what was done.

### Moving and back

19. Everything after Prepare is the existing handoff: stop the turn, pack the bundle, send it, fork the transcript, start the agent. The move card shows Create and Install (new machine), then Prepare's steps, then the usual ones.
20. Moving back is the same handoff with This Mac as the destination, picked from the same menu. cloud-1 keeps its copy until deleted.
21. A session on an asleep machine reads as today. Sending wakes it; the composer says so first ("cloud-1 is asleep · sending wakes it, about 10 s").

## Steps

Four PRs, each shippable.

1. **Boat leaves the rail.** Rail and machine header skip hosts with `boat`; Settings › Machines moves them to a Boat group with the account heading and row menu; the footer menu gains the Boat group (existing machines and New Boat machine…, still API key). Desktop only.
2. **Sign in with Boat.** OAuth app registered; pocketd `boat.signin`, loopback callback, token store, refresh with rotation, revoke on disconnect; protocol (TS, Go goldens, Swift decode) drops `boat.connect` for `boat.signin`; the Run on Boat sheet's three states; Settings row's Sign in with Boat.
3. **Prepare.** `crates/handoff` gets a Prepare step for Boat destinations: HTTPS clone, copy set, repo setup, full-history bundle when the clone is refused. pocketd on the machine reads Boat's agent credential when starting Claude. Tests run Prepare against a temp repo standing in for the machine.
4. **Agent login on the machine.** Remote vendor login with the forwarded callback, its card state, cancel.

## Done when

- The rail and the sidebar never show a Boat machine; Settings › Machines shows them only in the Boat group.
- A user with no Boat account picks "Sign in with Boat…", signs up in the browser, and lands back in the sheet signed in, without making a key.
- A session on this Mac moves to a new Boat machine with no setup by hand: the project is cloned, `.env` is there, setup ran, Claude continues the conversation with the uncommitted changes in place.
- A second session from the same project moves to that machine without cloning again.
- With Boat lacking a GitHub connection, the move still lands and the card says the machine can't push.
- Moving back to this Mac brings the branch, the changes and the conversation home.
- No Boat token or agent credential appears in a frame, a log or this Mac's disk outside pocketd's db.
