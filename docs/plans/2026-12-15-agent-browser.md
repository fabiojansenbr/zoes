# Agent control of the desktop browser

## Goal

A user asks the agent to test a web app. The user sees the page beside the chat, can intervene, and receives evidence from that very tab. Linux uses the embedded Chromium build, macOS uses WKWebView and Windows uses WebView2. Each desktop talks to its local pocketd and, since [Agents on a host](#agents-on-a-host), to the pocketd of each host it links over SSH. Phones cannot claim these requests.

## Delivery plan

1. Add discoverable browser tools to the existing authenticated MCP server. Derive the session from the caller's terminal. Route a request to one owner desktop over the existing socket with a negotiated capability, a unique ID, a deadline and at most one outstanding call per session. Never broadcast it to phones or save it in the event log.
2. Open a private tab directly for the visible calling session. Show an agent indicator and a stop button. Keep normal tabs, profiles and downloads out of scope. Stop control on request, close or disconnect. Keep main-frame navigation to HTTP(S) (see [Sharing the tab](#sharing-the-tab)). Pause access when the tab is hidden.
3. Use CEF's in-process DevTools observer, WebView2's protocol API and WKWebView's script and snapshot APIs. Do not expose an HTTP debugging port or an arbitrary script/protocol tool. List visible controls and page text, act on a reference or unique CSS selector, emulate a viewport and collect recent console diagnostics. Treat page content as untrusted. Keep password values out of text snapshots.
4. Save a PNG of the current viewport and record short, bounded MP4 demonstrations with FFmpeg. Report missing support and errors. Keep image bytes out of the socket and give the agent the local path. Screenshots and recordings can include any visible information.
5. Test session and connection isolation, refusal, cancellation, malformed requests, navigation boundaries and the real Chromium path with a local fixture. Exercise a form, a narrow viewport, console errors, a screenshot and recording. Verify builds with and without CEF.

## Tool contract

The built-in browser is the Zoes tab beside the chat. Browser tools are listed at startup for all MCP clients, on `zoes-direct` for Codex and `zoes` for other clients. Users can request a browser test in plain language. `browser_open(url)` opens a page or navigates the session's existing tab to any site. It succeeds only once that page commits, so a 204 or a download is an error. Its answer carries what `browser_snapshot` would say of the page, taken once two looks 100 ms apart show the same or a second has passed, so the agent's first look costs one call. A page that shows a placeholder while it fetches can still be read early, and the agent then looks again. `browser_snapshot` returns text and short-lived control references, one line per control: its ref, `(disabled)` if it is, then its role and name. `browser_act` accepts click, fill, select, press and scroll. The violet pointer moves before the agent interacts with a control and briefly marks clicks. It ignores input and fades when idle. Reduced motion skips travel. Refresh the snapshot after navigation. `browser_resize` sets dimensions or resets them. `browser_console` reads bounded diagnostics. `browser_screenshot` saves a PNG. `browser_record` starts or stops a clip. A clip cut short by a capture failure comes back with `endedEarly` and the reason. A repeated stop returns the last clip, in case the first answer was lost. `browser_stop` releases the tab. Opening after a stop creates a fresh private tab.

## Usage

1. Keep the requesting chat visible. Ask the agent to test a local web app in the Zoes browser. There is no browser approval dialog. An open made while no desktop shows the chat is refused, and so is a read, an act or another open made while its browser tab is off screen, in words that tell the agent to stop retrying and ask its user: only they can bring it back.
2. The agent opens the page using `browser_open` with a URL such as `http://localhost:5173/`. A private tab appears beside the chat if space allows.
3. In a snapshot each control's line starts with its `ref`. Pass it to `browser_act`, for example `{"action":"fill","ref":"<ref>","value":"Ada"}`. A unique CSS selector also works. A ref works until the next snapshot, open or page load: after a navigation, obtain a fresh snapshot.
4. For mobile layout, use `browser_resize` with `{"width":390,"height":844}`. Send `{}` to restore the pane size. This tests CSS layout without changing the user agent or turning on touch emulation.
5. To keep a clip, call `browser_record` with `{"action":"start"}`, then `{"action":"stop"}` before releasing the tab. MP4 recording needs FFmpeg with libx264, runs at up to 12 frames per second, and stops capturing after 60 seconds. PNGs and MP4s are local temporary files. Use test data.
6. Choose **Agent · Stop** to release the tab. Nothing more is sent to the page from then on; a step it had already taken, such as a click, can still finish. Closing it, typing an address that isn't a web page or disconnecting also ends control. Another open starts a new private tab.

The browser does not fill password or file fields. WebKit uses DOM events for click and keyboard input, so sites that require trusted input can behave differently. On Windows and Linux the engines dispatch mouse and keyboard events.

## Sharing the tab

The agent and its user share one tab, so the user can step in when the agent meets something it didn't expect, and the agent goes on from there.

- **Navigation.** Links, `browser_open` and the address bar go to any site. A link that asks for a window of its own opens in this tab, if a press is behind it. A page that needs the window it came from (`window.opener`), as some sign-in pop-ups do, doesn't get it.
- **Local servers.** A website can't take the tab to a local address (loopback, private ranges, `.local` and the like) the tab hasn't opened. Otherwise a page could lead the agent to act on what only this machine reaches. Going back to one the tab opened works, as a sign-in does. `browser_open`, the address bar and, in Chromium, the user's own click open any. The check goes by the name in the address and doesn't look up what it resolves to.
- **Stepping in.** A press, a key, a paste, an address or a toolbar button of the user's drops the agent's action under way. Scrolling and moving the pointer don't count. Later actions are refused until `browser_snapshot`, which waits for two seconds without the user and answers `userActed`.
- **Answers.** A click or key press answers `navigating` when the tab is on its way to another page, and `blocked`, with the reason, when it was kept from going.

WKWebView and WebView2 learn of the user's input from a script in the page. A page can fake it, so it only holds the agent back and never opens a local address.

## Agents on a host

An agent that runs on an SSH host opens its tab in the desktop that shows its chat, as one on this machine does.

- **Routing.** The desktop offers `browser.v1` to a host's pocketd too, over the link it already has. With several desktops linked, pocketd asks the one holding the tab first, then each other one once, the last to connect first, until one shows the chat. The tab stays where it opened until it is opened on another. pocketd pings every desktop that takes these requests, so one whose link went quiet behind sshd is dropped within half a minute. The answer goes back to the pocketd that asked. A dropped link ends only that host's tabs.
- **`localhost` is the host's.** Chromium (Zoes on Linux) sends the tab's loopback through the host's preview port, in a private profile of its own. Without that port the page fails; it never falls back to this machine's servers. WKWebView and WebView2 tabs open public sites only.
- **This machine's network is off limits.** `browser_open` refuses private addresses, `.local` names and `0.0.0.0` for a host's agent, and no page takes its tab there. The user still can. As elsewhere, this goes by the name in the address: a public name that resolves to a private address isn't caught.
- **Files.** A screenshot or clip is copied to `attachments/browser` in pocketd's folder on the host, and the agent gets that path. If the copy fails, the file stays here and the error names it.
- **Secrets.** A page's field works as for a local agent. A `command` destination is refused, since it would run here rather than on the host.

Not covered: Windows hosts, whose owner connection is TCP, and Cloud machines.

## Repeatable checks

- `.ui-review/scenarios/host-agent-browser.txt` has a host's agent use the browser. The fixture prints each answer as `[devbox browser]`.

- From `packages/pocketd`, run `go test ./e2e -run TestABrowserTool` on Unix for the MCP round trip. Use `go test -race ./internal/browser ./internal/mcp ./internal/wsserver -run 'TestBrowser|TestOnlyTheChosen'` for routing and permission tests.
- From `packages/desktop` on macOS or Windows, run `cargo run -p web --example browser_control`. On Linux add `--features cef` and point `LD_LIBRARY_PATH` at the directory containing `libcef.so`. This starts a temporary loopback fixture and a real browser. It exercises the form, console, viewport, PNG and MP4 capture, then checks that controls stop working after release. With `-- --bench` it instead prints what an agent's first look at three pages costs: the calls, the characters they answer with and the browser's own milliseconds.

## Follow-up

A host's `localhost` in WKWebView and WebView2 tabs. Cross-origin sign-in, interacting inside nested frames, and attaching to an existing personal tab are outside this first delivery.
