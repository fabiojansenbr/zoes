import ChatModel
import Wire

/// One stop on a reply's timeline.
enum ActivityItem: Hashable, Identifiable {
    case thought(id: String, label: String, text: String, live: Bool)
    /// Files read, or files edited, one after another.
    case files(id: String, edited: Bool, calls: [Call])
    case call(id: String, Call)

    var id: String {
        switch self {
        case .thought(let id, _, _, _), .files(let id, _, _), .call(let id, _): id
        }
    }

    func holds(_ call: String) -> Bool {
        switch self {
        case .thought: false
        case .files(_, _, let calls): calls.contains { $0.id == call }
        case .call(_, let own): own.id == call
        }
    }

    /// What to open so `call` shows in full; nil for a failure, which shows why by itself.
    func fold(of call: String) -> String? {
        switch self {
        case .thought: nil
        case .files(_, _, let calls): Self.paths(calls.filter { $0.id == call }).first.map { fold($0.path) }
        case .call(_, let own): own.status == .failed ? nil : own.id
        }
    }

    /// A file's own fold here, as another stop may edit it too.
    func fold(_ path: String) -> String { "\(id)#\(path)" }

    static func items(_ work: TurnWork) -> [ActivityItem] {
        var out: [ActivityItem] = []
        for step in work.steps {
            switch step.block {
            case .thinking(let m):
                let live = work.live && step == work.steps.last && step.next == nil
                out.append(.thought(id: step.id, label: live ? "Thinking" : Phase.thoughtFor(m.at, step.next) ?? "Thought", text: m.text, live: live))
            case .tool(let call):
                guard let edited = touches(call) else {
                    out.append(.call(id: step.id, call))
                    continue
                }
                if case .files(let id, edited, let calls)? = out.last {
                    out[out.count - 1] = .files(id: id, edited: edited, calls: calls + [call])
                } else {
                    out.append(.files(id: step.id, edited: edited, calls: [call]))
                }
            default: break
            }
        }
        return out
    }

    /// Whether a call that went well edited a file (true) or read one (false); nil for the rest.
    private static func touches(_ call: Call) -> Bool? {
        guard call.status == .ok else { return nil }
        return switch call.kind {
        case .edit, .write: true
        case .read: false
        default: nil
        }
    }

    /// The files of a run, each once, with what its edits came to.
    static func paths(_ calls: [Call]) -> [(path: String, added: Int, removed: Int)] {
        var out: [(path: String, added: Int, removed: Int)] = []
        for call in calls {
            let (path, diff): (String, FileDiff?)
            switch call.kind {
            case .edit(let p, let d), .write(let p, let d): (path, diff) = (p, d)
            case .read(let p): (path, diff) = (p, nil)
            default: continue
            }
            let at = out.firstIndex { $0.path == path } ?? out.count
            if at == out.count { out.append((path, 0, 0)) }
            out[at].added += diff?.additions ?? 0
            out[at].removed += diff?.deletions ?? 0
        }
        return out
    }
}
