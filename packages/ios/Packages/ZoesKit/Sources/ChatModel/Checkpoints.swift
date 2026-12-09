import Wire

/// A chat's turns as pocketd lists them, oldest first: what each turn changed, and which prompts a rewind can go back to.
public struct Checkpoints: Hashable, Sendable {
    public private(set) var turns: [CheckpointTurn] = []

    public init(_ turns: [CheckpointTurn] = []) { replace(turns) }

    /// The turn the prompt at `itemSeq` started.
    public func turn(_ itemSeq: Int) -> CheckpointTurn? { turns.first { $0.itemSeq == itemSeq } }

    /// Takes the turns whole, as `checkpoint.list` answers.
    public mutating func replace(_ turns: [CheckpointTurn]) {
        self.turns = turns.sorted { $0.itemSeq < $1.itemSeq }
    }

    /// Takes one turn, as `checkpoint.update` pushes it.
    public mutating func update(_ turn: CheckpointTurn) {
        if let at = turns.firstIndex(where: { $0.itemSeq == turn.itemSeq }) {
            turns[at] = turn
        } else {
            turns.insert(turn, at: turns.firstIndex { $0.itemSeq > turn.itemSeq } ?? turns.count)
        }
    }

    /// Drops the turns from the prompt at `itemSeq` on, as a rewind there does.
    public mutating func cut(from itemSeq: Int) {
        turns.removeAll { $0.itemSeq >= itemSeq }
    }

    /// The item seq Edit from here on the prompt `promptId` takes the chat back to before; none when pocketd keeps no turn
    /// it started, as for a message sent into a running turn.
    public func editable(_ promptId: String) -> Int? {
        promptSeq(promptId).flatMap { turn($0)?.itemSeq }
    }

    /// What the turn the prompt `promptId` started changed, for the chip under its answer: none until its end is captured,
    /// or when it changed no file. Turns are numbered among the chat's, as the desktop's Chat turns menu numbers them.
    public func changed(_ promptId: String) -> TurnChange? {
        guard let seq = promptSeq(promptId), let n = turns.firstIndex(where: { $0.itemSeq == seq }) else { return nil }
        let t = turns[n]
        guard t.files > 0, let range = t.range else { return nil }
        return TurnChange(files: t.files, added: t.added, removed: t.removed, tree: t.top, range: range, number: n + 1)
    }
}

/// What one turn changed in the work tree.
public struct TurnChange: Hashable, Sendable {
    public var files: Int
    public var added: Int
    public var removed: Int
    /// The work tree it changed, on the machine that runs the chat.
    public var tree: String
    /// Its checkpoints, `start..end`, which `git.compare` reads.
    public var range: String
    /// Its place among the chat's turns, from 1.
    public var number: Int

    public init(files: Int, added: Int, removed: Int, tree: String = "", range: String = "", number: Int = 1) {
        self.files = files
        self.added = added
        self.removed = removed
        self.tree = tree
        self.range = range
        self.number = number
    }

    /// "1 file", "7 files".
    public var count: String { files == 1 ? "1 file" : "\(files) files" }

    /// "Turn 3", the title of the screen showing it.
    public var title: String { "Turn \(number)" }

    /// What a screen reader says of it.
    public var spoken: String { "This turn changed \(count), \(added) lines added, \(removed) removed" }
}

extension CheckpointTurn {
    /// The range its diff reads, `start..end`; none until its end is captured.
    public var range: String? { end.isEmpty || start.isEmpty ? nil : "\(start)..\(end)" }
}

/// The item seq a prompt's item id names, `i<seq>`.
public func promptSeq(_ itemId: String) -> Int? {
    guard itemId.hasPrefix("i") else { return nil }
    return Int(itemId.dropFirst())
}

/// Edit from here's confirmation.
public enum RewindText {
    public static let title = "Edit from here?"
    public static let lead = "The chat goes back to before this message, which comes back to the composer to edit and send again."
    public static let chat = "Rewind chat"
    public static let chatAndFiles = "Rewind chat and files"
}

extension RewindPreview {
    /// The sheet's words on what a rewind with files does, and what it warns of.
    public var summary: [String] {
        guard files else {
            let reason = (reason ?? "").trimmingSuffix(".")
            return ["\(reason). Files can't go back, but the chat can."]
        }
        var lines: [String] = []
        switch paths.count {
        case 0: lines.append("No file changed from this message on, so only the chat goes back.")
        case 1: lines.append("With files, \(paths[0]) goes back to how it was before this message.")
        case let n: lines.append("With files, \(n) files this chat changed go back to how they were before this message.")
        }
        lines.append("Files this chat didn't change are left as they are.")
        if !edited.isEmpty { lines.append("Changed since by you or another tool, and overwritten: \(Self.list(edited)).") }
        if !others.isEmpty { lines.append("Also changed since by another chat: \(Self.list(others)).") }
        switch commits {
        case 0: break
        case 1: lines.append("1 commit made after this message stays; its changes come back as uncommitted.")
        case let n: lines.append("\(n) commits made after this message stay; their changes come back as uncommitted.")
        }
        if !skipped.isEmpty { lines.append("Too large to keep, so left as they are: \(Self.list(skipped)).") }
        return lines
    }

    /// A few paths, then how many more.
    static func list(_ paths: [String]) -> String {
        let shown = 3
        let head = paths.prefix(shown).joined(separator: ", ")
        return paths.count > shown ? "\(head) and \(paths.count - shown) more" : head
    }
}

extension String {
    /// Without every trailing `suffix`, as Rust's `trim_end_matches`.
    fileprivate func trimmingSuffix(_ suffix: Character) -> String {
        var s = Substring(self)
        while s.last == suffix { s = s.dropLast() }
        return String(s)
    }
}
