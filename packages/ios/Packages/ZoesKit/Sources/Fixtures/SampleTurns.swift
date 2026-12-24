import Foundation
import Wire

/// A chat of two turns pocketd kept checkpoints of, on wallet connection retries: what each did and changed, what is
/// uncommitted now, and what Edit from here asks about. The chat is `Sample.agents`' "a-done", in the main zoes worktree.
public enum SampleTurns {
    public static let agentId = "a-done"
    public static let tree = "/Users/mingo/dev/zoes"

    struct Patch {
        let path: String
        let start: Int
        /// Each line behind its sign, as git prints it.
        let lines: [String]

        var added: Int { lines.count { $0.hasPrefix("+") } }
        var removed: Int { lines.count { $0.hasPrefix("-") } }
        var status: FileStatus { added == lines.count ? .added : .modified }

        /// Each line's text and kind, with its number on either side.
        var numbered: [(kind: DiffRow.Kind, old: Int?, new: Int?, text: String)] {
            var (old, new) = (start, start)
            return lines.map { line in
                let text = String(line.dropFirst())
                switch line.first {
                case "+":
                    defer { new += 1 }
                    return (.added, nil, new, text)
                case "-":
                    defer { old += 1 }
                    return (.deleted, old, nil, text)
                default:
                    defer { (old, new) = (old + 1, new + 1) }
                    return (.context, old, new, text)
                }
            }
        }

        var diff: GitDiff {
            let header = "@@ -\(start),\(lines.count - added) +\(start),\(lines.count - removed) @@"
            return GitDiff(
                tree: tree, path: path, language: "typescript", added: added, removed: removed,
                lines: [DiffRow(k: .hunk, t: header)] + numbered.map { DiffRow(k: $0.kind, o: $0.old, n: $0.new, t: $0.text) })
        }

        /// The edit that made it, as a tool call's detail.
        var edit: [String: Any] {
            let lines = numbered.map { line -> [String: Any] in
                ["number": line.new ?? line.old ?? 0, "kind": line.kind == .added ? "add" : line.kind == .deleted ? "del" : "context", "text": line.text]
            }
            return ["kind": "edit", "path": "\(tree)/\(path)", "diff": ["lines": lines, "additions": added, "deletions": removed] as [String: Any]]
        }
    }

    struct Turn {
        let prompt: String
        let answer: String
        let patches: [Patch]
        let seconds: Int
        let command: String
        let output: String
    }

    static let retry = Patch(path: "src/wallet/retry.ts", start: 9, lines: [
        " function showRetryButton() {", "   retryButton.hidden = false", "+  retryButton.focus()", " }",
    ])

    static let all = [
        Turn(
            prompt: "Wallet connect keeps looping after a timeout. Cap it at 3 retries and add backoff.",
            answer: """
                I fixed the loop. The wallet now retries up to **3 times**, waiting **1s, 2s, then 4s** between attempts.

                If the last attempt fails, the user can tap **Try again**.
                """,
            patches: [
                Patch(path: "src/wallet/connect.ts", start: 17, lines: [
                    " async function connect() {", "-  const wallet = await open()", "-  if (!wallet) return connect()", "-  return wallet",
                    "+  let wallet = await open()", "+  const wait = [1, 2, 4]", "+", "+  for (const seconds of wait) {", "+    if (wallet) return wallet",
                    "+    await sleep(seconds * 1000)", "+    wallet = await open()", "+  }", "+", "+  if (wallet) return wallet",
                    "+  throw new WalletTimeout()", " }",
                ]),
                Patch(path: "src/wallet/session.ts", start: 42, lines: [
                    "   try {", "     return await connect()", "   } catch (error) {", "-    return reconnect()", "+    if (error instanceof WalletTimeout) {",
                    "+      showRetryButton()", "+      return", "+    }", "+    throw error", "   }",
                ]),
                Patch(path: "src/wallet/connect.test.ts", start: 8, lines: [
                    "+it(\"stops after three retries\", async () => {", "+  open.mockResolvedValue(null)", "+  const result = connect()",
                    "+  await vi.runAllTimersAsync()", "+  await expect(result).rejects", "+    .toThrow(WalletTimeout)",
                    "+  expect(open).toHaveBeenCalledTimes(4)", "+})",
                ]),
            ], seconds: 42, command: "pnpm test wallet", output: "✓ connect.test.ts (8 tests)\n✓ session.test.ts (4 tests)\n\n12 tests passed"),
        Turn(
            prompt: "Move keyboard focus to Try again when it appears.",
            answer: "Focus now moves to **Try again** after the last timeout. Pressing Return starts a new attempt.",
            patches: [retry], seconds: 11, command: "pnpm test retry", output: "✓ retry.test.ts (3 tests)\n\n3 tests passed"),
    ]

    static let uncommitted = [
        retry,
        Patch(path: "src/wallet/retry.test.ts", start: 13, lines: [
            "+it(\"focuses the retry button\", () => {", "+  showRetryButton()", "+  expect(retryButton).toHaveFocus()", "+})",
        ]),
    ]

    /// The seq of the prompt that began each turn.
    static let seqs = [1, 9]

    public static var items: [TimelineItem] {
        var items: [[String: Any]] = []
        for (n, turn) in all.enumerated() {
            let start = Sample.now - (2 - n) * 180_000
            let calls: [(String, [String: Any], String)] =
                [("Read", ["kind": "read", "path": "\(tree)/\(turn.patches[0].path)"], "async function connect() {\n  const wallet = await open()\n  if (!wallet) return connect()\n  return wallet\n}")] + turn.patches.map { ("Edit", $0.edit, "") }
                + [("Bash", ["kind": "shell", "command": turn.command], turn.output)]
            func add(_ item: [String: Any], at: Int) {
                let seq = seqs[n] + items.count { ($0["seq"] as? Int ?? 0) >= seqs[n] }
                items.append(item.merging(["id": "i\(seq)", "seq": seq, "ts": start + at]) { $1 })
            }
            add(["kind": "user", "text": turn.prompt], at: 0)
            for (i, call) in calls.enumerated() {
                add(["kind": "tool", "call": [
                    "toolUseId": "tu-\(n)-\(i)", "name": call.0, "detail": call.1, "status": "ok", "output": call.2, "durationMs": call.0 == "Bash" ? 4_000 : 40,
                ] as [String: Any]], at: (i + 1) * 1_000)
            }
            add(["kind": "assistant", "text": turn.answer], at: turn.seconds * 1_000 - 500)
            add(["kind": "result", "ok": true, "durationMs": turn.seconds * 1_000], at: turn.seconds * 1_000)
        }
        let json = (try? JSONSerialization.data(withJSONObject: items)) ?? Data()
        return Sample.chatItems(String(decoding: json, as: UTF8.self))
    }

    public static var turns: [CheckpointTurn] {
        all.enumerated().map { n, turn in
            CheckpointTurn(
                itemSeq: seqs[n], top: tree, start: sha("s", n), end: sha("e", n), files: turn.patches.count, added: turn.patches.reduce(0) { $0 + $1.added },
                removed: turn.patches.reduce(0) { $0 + $1.removed }, at: Sample.now - (2 - n) * 180_000)
        }
    }

    /// The range a turn's diff reads, `start..end`.
    public static func range(_ turn: Int) -> String { "\(sha("s", turn))..\(sha("e", turn))" }

    /// What pocketd sends of the chat: its timeline and its turns.
    public static var messages: [ServerMessage] {
        let items = items
        return [
            .agentTimeline(AgentTimeline(agentId: agentId, epoch: 1, items: items, hasOlder: false, maxSeq: items.last?.seq ?? 0)),
            .checkpointList(CheckpointList(agentId: agentId, turns: turns)),
        ]
    }

    public static var compares: [GitCompare] {
        all.enumerated().map { n, turn in
            GitCompare(
                tree: tree, against: range(n), totals: CompareTotals(files: turn.patches.count, added: turns[n].added, removed: turns[n].removed),
                files: turn.patches.map { CommitFile(path: $0.path, status: $0.status, added: $0.added, removed: $0.removed) })
        }
    }

    /// Each turn's diffs, at `{kind:"base", rev:range}`.
    public static var diffs: [(diff: GitDiff, range: String)] {
        all.enumerated().flatMap { n, turn in turn.patches.map { ($0.diff, range(n)) } }
    }

    /// The work tree now: what no commit holds, whichever turn left it.
    public static var status: GitStatus {
        let files = uncommitted.map { GitFile(path: $0.path, status: $0.status, staged: false, unstaged: true, added: $0.added, removed: $0.removed) }
        return GitStatus(
            tree: tree, rev: "r1", branch: "fix/wallet-retry", upstream: nil, base: "main", ahead: 0, behind: 0, unpushed: 0,
            totals: GitTotals(files: files.count, added: 5, removed: 0, staged: 0), files: files, commits: [])
    }

    public static var workingDiffs: [GitDiff] { uncommitted.map(\.diff) }

    /// What Edit from here on the second prompt would do.
    public static let preview = RewindPreview(agentId: agentId, itemSeq: 9, paths: [retry.path], edited: [retry.path], commits: 1)

    static func sha(_ kind: String, _ turn: Int) -> String {
        String(repeating: kind == "s" ? "5" : "e", count: 39) + String(turn)
    }
}
