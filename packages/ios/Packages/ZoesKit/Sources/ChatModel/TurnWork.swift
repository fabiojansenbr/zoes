import Wire

/// Names one reply of a chat for as long as its details are open. An older page can join the first turn held, which
/// then takes that page's id, so the reply's first block finds it again.
public struct TurnRef: Hashable, Sendable {
    public var turn: String
    public var block: String?

    public init(turn: String, block: String? = nil) {
        self.turn = turn
        self.block = block
    }

    /// The reply holding turn `ix`: its prompt's turn and the steers sent into it.
    public init?(_ t: Transcript, holding ix: Int) {
        guard t.turns.indices.contains(ix), let head = foldOf(t, ix) else { return nil }
        self.init(turn: t.turns[head].id, block: folded(t, head).lazy.flatMap { t.turns[$0].blocks }.first.map(blockId))
    }
}

/// What the agent did in one reply, as its details list it.
public struct TurnWork: Hashable, Sendable {
    public struct Step: Hashable, Sendable, Identifiable {
        public var id: String
        public var block: Block
        /// When the next thing the agent did began, which is when a thought ended.
        public var next: Int?
    }

    /// What the reply changed in the work tree.
    public enum Changes: Hashable, Sendable {
        /// It edited nothing, or its edits came to nothing.
        case none
        /// It edited files, and its end isn't captured yet.
        case pending
        /// It edited files, but no checkpoint says what they came to.
        case missing
        case ready(TurnChange)
    }

    public var live: Bool
    public var steps: [Step]
    /// How long it took, in ms; 0 when nothing says.
    public var ms: Int
    public var start: Int?
    public var changes: Changes

    public var hasDetails: Bool { !steps.isEmpty || changes != .none }

    /// Nil once the reply `ref` names has left the transcript, as after a rewind.
    public init?(_ t: Transcript, _ ref: TurnRef, checkpoints: Checkpoints) {
        guard
            let at = t.turns.firstIndex(where: { $0.id == ref.turn })
                ?? t.turns.firstIndex(where: { $0.blocks.contains { blockId($0) == ref.block } }),
            let head = foldOf(t, at)
        else { return nil }
        let turns = folded(t, head)
        live = atWorkOn(t, turns)
        steps = turns.flatMap { ix in
            Phase.steps(t.turns[ix].blocks[...]).map { Step(id: "\(t.turns[ix].id)/\($0.index)", block: $0.block, next: nextAt(t, ix, $0.index + 1)) }
        }
        ms = took(t, turns)
        start = began(t.turns[head])
        let edited = steps.contains { edits($0.block) }
        let prompt = t.turns[head].prompt?.id
        if let changed = prompt.flatMap(checkpoints.changed) {
            changes = .ready(changed)
        } else if !edited {
            changes = .none
        } else if let kept = prompt.flatMap(promptSeq).flatMap(checkpoints.turn) {
            changes = kept.range == nil ? .pending : .none
        } else {
            changes = live ? .pending : .missing
        }
    }
}

func edits(_ block: Block) -> Bool {
    guard case .tool(let call) = block, call.status == .ok else { return false }
    switch call.kind {
    case .edit, .write: return true
    default: return false
    }
}

private func blockId(_ block: Block) -> String {
    switch block {
    case .text(let m), .thinking(let m), .plan(let m), .notice(let m, _): m.id
    case .tool(let call): call.id
    case .todos(let id, _), .compacted(let id, _): id
    }
}

private func began(_ turn: Turn) -> Int? { start(turn) }
