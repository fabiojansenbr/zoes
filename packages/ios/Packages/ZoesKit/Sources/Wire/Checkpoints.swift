/// One chat turn's checkpoints: the work tree when its prompt, the user item at `itemSeq`, went out, and when the turn
/// ended. `end` is "" while the turn runs, or when its end couldn't be captured (`partial`).
public struct CheckpointTurn: Codable, Hashable, Sendable {
    public struct Status: OpenString {
        public let rawValue: String
        public init(rawValue: String) { self.rawValue = rawValue }
        public static let captured: Self = "captured"
        public static let partial: Self = "partial"
    }

    public var itemSeq: Int
    /// The work tree's top folder, on the machine that runs the session.
    public var top: String
    public var start: String
    public var end: String
    public var files: Int
    public var added: Int
    public var removed: Int
    public var status: Status
    /// Unix milliseconds.
    public var at: Int

    public init(
        itemSeq: Int, top: String, start: String, end: String = "", files: Int = 0, added: Int = 0, removed: Int = 0,
        status: Status = .captured, at: Int = 0
    ) {
        self.itemSeq = itemSeq
        self.top = top
        self.start = start
        self.end = end
        self.files = files
        self.added = added
        self.removed = removed
        self.status = status
        self.at = at
    }
}

/// `checkpoint.list`: a chat's turns.
public struct CheckpointList: Codable, Hashable, Sendable {
    public var agentId: String
    public var turns: [CheckpointTurn]
    public init(agentId: String, turns: [CheckpointTurn]) {
        self.agentId = agentId
        self.turns = turns
    }
}

/// `checkpoint.update`: a turn whose checkpoints changed, its start or its end.
public struct CheckpointUpdate: Codable, Hashable, Sendable {
    public var agentId: String
    public var turn: CheckpointTurn
    public init(agentId: String, turn: CheckpointTurn) {
        self.agentId = agentId
        self.turn = turn
    }
}

/// `checkpoint.preview`: what a rewind to before the prompt at `itemSeq` would do to the files.
public struct RewindPreview: Codable, Hashable, Sendable {
    public var agentId: String
    public var itemSeq: Int
    /// Every file the rewind would put back.
    public var paths: [String]
    /// Of `paths`, those changed since the session last wrote them: by hand, or by something else.
    public var edited: [String]
    /// Of `paths`, those another session's turns in the same checkout also changed since.
    public var others: [String]
    /// Files too large to keep, which the rewind can't put back.
    public var skipped: [String]
    /// Commits made on top of the branch since the prompt; their files go back too, the commits stay.
    public var commits: Int
    /// Whether the files can go back; `reason` says why not.
    public var files: Bool
    public var reason: String?

    public init(
        agentId: String, itemSeq: Int, paths: [String] = [], edited: [String] = [], others: [String] = [], skipped: [String] = [],
        commits: Int = 0, files: Bool = true, reason: String? = nil
    ) {
        self.agentId = agentId
        self.itemSeq = itemSeq
        self.paths = paths
        self.edited = edited
        self.others = others
        self.skipped = skipped
        self.commits = commits
        self.files = files
        self.reason = reason
    }
}

/// `checkpoint.rewind`'s answer: the prompt taken back, for the composer, and the files put back or deleted.
public struct CheckpointRewound: Codable, Hashable, Sendable {
    public var agentId: String
    public var prompt: String
    public var restored: [String]
    public var removed: [String]
    public init(agentId: String, prompt: String, restored: [String] = [], removed: [String] = []) {
        self.agentId = agentId
        self.prompt = prompt
        self.restored = restored
        self.removed = removed
    }
}

extension ClientMessage {
    /// `checkpoint.preview`.
    public struct CheckpointItem: Codable, Hashable, Sendable {
        public var agentId: String
        public var itemSeq: Int
        public init(agentId: String, itemSeq: Int) {
            self.agentId = agentId
            self.itemSeq = itemSeq
        }
    }

    /// Takes the chat back to before the prompt at `itemSeq`; with `files`, the files its turns changed from there on too.
    public struct CheckpointRewind: Codable, Hashable, Sendable {
        public var agentId: String
        public var itemSeq: Int
        public var files: Bool?
        public init(agentId: String, itemSeq: Int, files: Bool? = nil) {
            self.agentId = agentId
            self.itemSeq = itemSeq
            self.files = files
        }
    }
}
