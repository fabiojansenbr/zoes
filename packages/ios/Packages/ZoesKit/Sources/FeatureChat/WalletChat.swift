import Fixtures
import Foundation
import Wire

enum WalletChat {
    static let title = "Wallet connect retry loop"
    static let branch = "fix/wallet-retry"
    static let prompt = "Users hit an infinite loop when wallet connect times out. Add backoff and cap it at 3 retries."
    static let brief = "Find every place that calls reconnect() or retries a wallet connection. Return file, line and whether it awaits."
    static let report = """
        Found 4 call sites:

        - `session.ts:42` — retries forever, not awaited
        - `connect.ts:17` — awaited, no cap
        - `ConnectButton.tsx:58` — user-triggered, fine
        - `sync.ts:203` — background, no backoff
        """

    /// The prompt's time: the gallery's frozen clock reads 42s later, so the Explore sub-agent has run the design's 41s.
    private static let start = Sample.now - 42_000

    /// Their phase needs a line of text after it, or the thought would join it.
    static var running: [TimelineItem] { items(runningItems) }

    private static var runningItems: [[String: Any]] {
        [
            user(prompt + "\n\n# Attached images\n\n- /att/field.png\n- /att/horizon.png", at: 0),
            agent("ag1", "Explore · find retry call sites", status: "running", at: 500),
            agent("ag2", "Plan · backoff strategy", status: "running", at: 600),
            tool("ag1-c1", parent: "ag1", "Grep", ["kind": "search", "query": "\"reconnect(\"", "path": "src/"], at: 700),
            assistant("a0", "Two sub-agents are mapping the callers meanwhile.", at: 800),
            ["id": "th1", "kind": "thinking", "text": "The retry has no exit. Find where reconnect() calls itself.", "ts": start + 1000],
            assistant("a1", "The loop comes from `reconnect()` calling itself on every timeout. I’ll look at the call sites first.", at: 4000),
            tool("t1", "Read", ["kind": "read", "path": "src/wallet/connect.ts"], output: lines(84), at: 5000),
            tool("t2", "Grep", ["kind": "search", "query": "\"reconnect(\"", "path": "src/"], output: lines(6), at: 6000),
            tool("t3", "Edit", ["kind": "edit", "path": "src/wallet/session.ts", "diff": sessionDiff], at: 7000),
            tool("t4", "Bash", ["kind": "shell", "command": "pnpm test wallet"], output: testOutput, at: 8000),
        ]
    }

    static func running(background: Int, helper: Bool = false) -> [TimelineItem] {
        let commands = [
            ("pnpm dev", "Start the dev server", "VITE v5.4.2  ready in 312 ms\nlocalhost:5173"), ("tsc --watch", "Watch types", "no errors"),
            ("pnpm test --watch", "Watch tests", "Tests 10 passed (10)"),
        ].prefix(background)
        let earlier: [[String: Any]] =
            [["id": "u0", "kind": "user", "text": "Start the dev server and keep the checks watching", "ts": start - 710_000]]
            + commands.enumerated().map { i, c in
                tool("bg\(i)", "Bash", ["kind": "shell", "command": c.0, "description": c.1], status: "running", output: c.2, at: -700_000 + i * 1000)
            }
            + [["id": "r0", "kind": "result", "ok": true, "durationMs": 9_000, "ts": start - 690_000]]
        return items(earlier + soloItems + (helper ? [assistant("a2", helperText, at: 9000)] : []))
    }

    private static let helperText = """
        Here’s the new helper:

        ```ts
        export async function connectWithRetry(opts: ConnectOpts) {
          for (let attempt = 0; attempt < 3; attempt++) {
            const res = await connect(opts)
            if (res) return res
            await sleep(1000 * 2 ** attempt)
          }
          throw new WalletTimeout()
        }
        ```
        """

    static var solo: [TimelineItem] { items(soloItems) }

    private static var soloItems: [[String: Any]] {
        let agents: Set<String> = ["ag1", "ag2", "ag1-c1", "a0"]
        return runningItems.filter { !agents.contains($0["id"] as? String ?? "") }
    }

    static func question(agentId: String) -> PermissionRequest {
        func q(_ header: String, _ question: String, _ options: [(String, String)]) -> JSONValue {
            .object(["header": .string(header), "question": .string(question), "multiSelect": .bool(false),
                     "options": .array(options.map { .object(["label": .string($0.0), "description": .string($0.1)]) })])
        }
        return PermissionRequest(
            requestId: "r-backoff", agentId: agentId, toolName: "AskUserQuestion",
            detail: .other(name: "AskUserQuestion", input: .object(["questions": .array([
                q("Backoff", "How should retries back off?", [
                    ("Exponential", "1s → 2s → 4s, then give up"), ("Fixed delay", "Every 2s, 3 times"), ("Immediate", "Retry at once, no delay"),
                ]),
                q("Errors", "What should the UI show once it gives up?", [("A toast", "With a Retry button"), ("Inline", "Under the connect button")]),
            ])]), description: nil))
    }

    static func permission(agentId: String) -> PermissionRequest {
        PermissionRequest(
            requestId: "r-mock", agentId: agentId, toolName: "Bash", detail: .shell(command: "pnpm add -D @wallet/mock-provider", description: "Add the mock provider"),
            feedback: true)
    }

    static var done: [TimelineItem] {
        items(
            [
                user(prompt, at: 0),
                tool("t1", "Edit", ["kind": "edit", "path": "src/wallet/connect.ts", "diff": connectDiff], at: 2000),
                tool("t2", "Bash", ["kind": "shell", "command": "pnpm test wallet"], output: testOutput, at: 3000),
                agent("ag1", "Explore", status: "ok", output: report, at: 4000),
            ] + explore(parent: "ag1", calls: 9) + [
                [
                    "id": "td1", "kind": "tasks", "ts": start + 50_000,
                    "items": [
                        ["text": "Find every caller of reconnect()", "status": "completed"],
                        ["text": "Add connectWithRetry with backoff", "status": "completed"],
                        ["text": "Cap retries at 3", "status": "completed"],
                        ["text": "Update tests for timeout path", "status": "in_progress"],
                        ["text": "Track wallet_retry event", "status": "pending"],
                    ],
                ],
                ["id": "th1", "kind": "thinking", "text": "Check the delays add up.", "ts": start + 60_000],
                assistant("a1", "Retries now back off 1s → 2s → 4s and stop after 3 tries with a `WalletTimeout` the UI can show.", at: 63_000),
                ["id": "c1", "kind": "compact", "trigger": "manual", "ts": start + 63_500],
                assistant("a2", "Picking up from the summary: the tests for the timeout path come next.", at: 63_800),
                ["id": "r1", "kind": "result", "ok": true, "durationMs": 64_000, "ts": start + 64_000, "usage": ["inputTokens": 84_000, "outputTokens": 900]],
            ])
    }

    /// A prompt that names a skill and a file, links an issue, quotes a line and holds code.
    static let skillPrompt = """
        /review-pr focus on the retry logic in @src/wallet/connect.ts and check it against github.com/acme/ferry/issues/212
        > Retries should stop after 3 tries and surface `WalletTimeout` instead of looping.
        Keep the review short.
        """

    static var skill: [TimelineItem] {
        items([
            user(skillPrompt, at: 0),
            ["id": "th1", "kind": "thinking", "text": "Read the issue before the diff.", "ts": start + 500],
            assistant("a1", "Using **review-pr** on #128. I’ll read the issue first, then the diff in `connect.ts`.", at: 2500),
            tool("t1", "WebFetch", ["kind": "other", "name": "WebFetch", "input": ["url": "github.com/acme/ferry/issues/212"]], output: lines(12), at: 3500),
            tool("t2", "Read", ["kind": "read", "path": "src/wallet/connect.ts"], output: lines(84), at: 4500),
        ])
    }

    static func explorer(running: Bool) -> [TimelineItem] {
        items(
            [
                user(prompt, at: 0),
                agent("ag1", "Explore", status: running ? "running" : "ok", output: running ? nil : report, tokens: 18_200, at: 1000),
            ] + explore(parent: "ag1", calls: running ? 6 : 9))
    }

    static var team: [TimelineItem] {
        func calls(_ parent: String, _ n: Int, from: Int) -> [[String: Any]] {
            (0..<n).map { i in tool("\(parent)-c\(i)", parent: parent, "Read", ["kind": "read", "path": "src/wallet/f\(i).ts"], output: lines(4), at: from + i * 100) }
        }
        // Times before the prompt's, so Implement has run 3m and its test runner 1m by the frozen clock.
        return items(
            [user(prompt, at: -360_000), agent("ag1", "Explore · find retry call sites", status: "ok", at: -300_000)] + calls("ag1", 9, from: -299_000)
                + [agent("ag2", "Plan · backoff strategy", status: "ok", ran: 22_000, at: -280_000)] + calls("ag2", 4, from: -279_000)
                + [agent("ag3", "Implement · connectWithRetry", status: "running", at: -138_000)] + calls("ag3", 19, from: -137_000)
                + [
                    agent("ag4", "Test runner", status: "running", parent: "ag3", at: -18_000),
                    tool("ag4-c0", parent: "ag4", "Bash", ["kind": "shell", "command": "pnpm test"], status: "running", at: -17_900),
                    agent("ag5", "Lint & types", status: "running", parent: "ag3", at: -17_000),
                ])
    }

    private static func items(_ list: [[String: Any]]) -> [TimelineItem] {
        guard let data = try? JSONSerialization.data(withJSONObject: list), let json = String(data: data, encoding: .utf8) else { return [] }
        return Sample.chatItems(json)
    }

    private static func user(_ text: String, at: Int) -> [String: Any] {
        ["id": "u1", "kind": "user", "text": text, "ts": start + at]
    }

    private static func assistant(_ id: String, _ text: String, at: Int) -> [String: Any] {
        ["id": id, "kind": "assistant", "text": text, "ts": start + at]
    }

    private static func tool(
        _ id: String, parent: String? = nil, _ name: String, _ detail: [String: Any], status: String = "ok", output: String? = nil, at: Int
    ) -> [String: Any] {
        var call: [String: Any] = ["toolUseId": "tu-\(id)", "name": name, "detail": detail, "status": status, "durationMs": 400]
        if let output { call["output"] = output }
        var item: [String: Any] = ["id": id, "kind": "tool", "call": call, "ts": start + at]
        if let parent { item["parentToolUseId"] = "tu-\(parent)" }
        return item
    }

    private static func agent(
        _ id: String, _ description: String, status: String, output: String? = nil, tokens: Int? = nil, ran: Int = 41_000, parent: String? = nil,
        at: Int
    ) -> [String: Any] {
        var detail: [String: Any] = ["kind": "task", "description": description, "model": "claude-sonnet-4-5"]
        if let tokens { detail["tokens"] = tokens }
        var call: [String: Any] = ["toolUseId": "tu-\(id)", "name": "Agent", "detail": detail, "status": status]
        if status != "running" { call["durationMs"] = ran }
        if let output { call["output"] = output }
        var item: [String: Any] = ["id": id, "kind": "tool", "call": call, "ts": start + at]
        if let parent { item["parentToolUseId"] = "tu-\(parent)" }
        return item
    }

    private static func explore(parent: String, calls: Int) -> [[String: Any]] {
        let steps: [(String, [String: Any], String)] = [
            ("Grep", ["kind": "search", "query": "\"reconnect(\"", "path": "src/"], lines(6)),
            ("Read", ["kind": "read", "path": "src/wallet/connect.ts"], lines(84)),
            ("Read", ["kind": "read", "path": "src/wallet/session.ts"], lines(210)),
            ("Grep", ["kind": "search", "query": "\"retry\"", "path": "src/ui/"], lines(3)),
            ("Read", ["kind": "read", "path": "src/ui/wallet/ConnectButton.tsx"], lines(96)),
            ("Read", ["kind": "read", "path": "src/wallet/session.ts"], lines(210)),
            ("Read", ["kind": "read", "path": "src/sync/sync.ts"], lines(240)),
            ("Grep", ["kind": "search", "query": "\"backoff\"", "path": "src/"], lines(0)),
            ("Read", ["kind": "read", "path": "src/wallet/errors.ts"], lines(31)),
        ]
        var list: [[String: Any]] = [["id": "\(parent)-s0", "kind": "user", "parentToolUseId": "tu-\(parent)", "text": brief, "ts": start + 1500]]
        for (i, step) in steps.prefix(calls).enumerated() {
            list.append(tool("\(parent)-c\(i)", parent: parent, step.0, step.1, output: step.2, at: 2000 + i * 4000))
        }
        return list
    }

    private static func lines(_ n: Int) -> String {
        n == 0 ? "" : (1...n).map { "\($0)\tline \($0)" }.joined(separator: "\n")
    }

    private static let testOutput = " ✓ connect.test.ts (6)\n ✓ retry.test.ts (4)  212ms\n Tests 10 passed (10)"

    private static var sessionDiff: [String: Any] { [
        "lines": [
            ["number": 41, "kind": "context", "text": "  const res = await connect(opts)"],
            ["number": 42, "kind": "del", "text": "  if (!res) return connect(opts)"],
            ["number": 42, "kind": "add", "text": "  if (!res) return connectWithRetry(opts)"],
            ["number": 43, "kind": "add", "text": "  analytics.track('wallet_retry')"],
        ],
        "additions": 2, "deletions": 1,
    ] }

    private static var connectDiff: [String: Any] { [
        "lines": [
            ["number": 12, "kind": "add", "text": "export async function connectWithRetry(opts: ConnectOpts) {"],
            ["number": 13, "kind": "add", "text": "  for (let i = 0; i < 3; i++) {"],
        ],
        "additions": 38, "deletions": 0,
    ] }
}
