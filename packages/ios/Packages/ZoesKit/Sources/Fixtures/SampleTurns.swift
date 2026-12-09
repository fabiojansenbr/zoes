import Wire

/// A chat of three turns pocketd keeps checkpoints of, each changing two files: what the chip under an answer opens, and
/// what Edit from here asks about. The chat is `Sample.agents`' "a-done", in the main zoes worktree.
public enum SampleTurns {
    public static let agentId = "a-done"
    public static let tree = "/Users/mingo/dev/zoes"

    static let prompts = [
        ("Fold consecutive tool calls in the transcript into one row.", "Consecutive calls now fold into one row that opens on click.", 6),
        ("Keep a failed call outside the fold, so it stays in view.", "A failed call now breaks the fold and shows on its own row.", 9),
        ("Now name each fold by what its calls did, like \"Read 4 files\".", "Each fold is named by its calls, such as \"Read 4 files, edited 1\".", 12),
    ]

    /// The turn starting at item seq 1, 4 and 7, its prompt, answer and result.
    public static var items: [TimelineItem] {
        let json = prompts.enumerated().map { n, p in
            let seq = n * 3 + 1
            return [
                #"{"kind":"user","id":"i\#(seq)","seq":\#(seq),"text":"\#(escaped(p.0))"}"#,
                #"{"kind":"assistant","id":"i\#(seq + 1)","seq":\#(seq + 1),"text":"\#(escaped(p.1))"}"#,
                #"{"kind":"result","id":"i\#(seq + 2)","seq":\#(seq + 2),"ok":true,"durationMs":\#(14_000 + n * 3_000)}"#,
            ].joined(separator: ",")
        }
        return Sample.chatItems("[\(json.joined(separator: ","))]")
    }

    public static var turns: [CheckpointTurn] {
        prompts.enumerated().map { n, p in
            let seq = n * 3 + 1
            return CheckpointTurn(
                itemSeq: seq, top: tree, start: sha("s", n), end: sha("e", n), files: 2, added: p.2, removed: 0, at: Sample.now - (3 - n) * 60_000)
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

    /// Each turn's compare: the fold it edited and the file it added.
    public static var compares: [GitCompare] {
        prompts.indices.map { n in
            let added = prompts[n].2
            let files = [
                CommitFile(path: "src/transcript/fold.rs", status: .modified, added: added - 1, removed: 0),
                CommitFile(path: "src/transcript/turn_\(n + 1).rs", status: .added, added: 1, removed: 0),
            ]
            return GitCompare(tree: tree, against: range(n), totals: CompareTotals(files: 2, added: added, removed: 0), files: files)
        }
    }

    /// Each turn's diff of the fold, at `{kind:"base", rev:range}`.
    public static var diffs: [(diff: GitDiff, range: String)] {
        prompts.indices.map { n in
            let added = prompts[n].2 - 1
            let at = 40 + n * 12
            var lines = [
                DiffRow(k: .hunk, t: "@@ -\(at),4 +\(at),\(4 + added) @@ fn fold(items: &[Item]) -> Vec<Row> {"),
                DiffRow(k: .context, o: at, n: at, t: "    let mut rows = Vec::new();"),
                DiffRow(k: .context, o: at + 1, n: at + 1, t: "    for item in items {"),
            ]
            lines += (0..<added).map { i in DiffRow(k: .added, n: at + 2 + i, t: "        // turn \(n + 1): step \(i + 1)") }
            lines += [
                DiffRow(k: .context, o: at + 2, n: at + 2 + added, t: "        rows.push(row(item));"),
                DiffRow(k: .context, o: at + 3, n: at + 3 + added, t: "    }"),
            ]
            return (GitDiff(tree: tree, path: "src/transcript/fold.rs", language: "rust", added: added, removed: 0, lines: lines), range(n))
        }
    }

    /// What Edit from here on the second prompt would do.
    public static let preview = RewindPreview(
        agentId: agentId, itemSeq: 4, paths: ["src/transcript/fold.rs", "src/transcript/turn_2.rs", "src/transcript/turn_3.rs"],
        edited: ["src/transcript/fold.rs"], commits: 1)

    static func sha(_ kind: String, _ turn: Int) -> String {
        String(repeating: kind == "s" ? "5" : "e", count: 39) + String(turn)
    }

    static func escaped(_ text: String) -> String { text.replacingOccurrences(of: "\"", with: "\\\"") }
}
