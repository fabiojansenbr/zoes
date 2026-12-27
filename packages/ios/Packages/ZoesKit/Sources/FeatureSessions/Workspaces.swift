import DesignSystem
import Domain
import Stores

struct SessionPlace: Hashable {
    let project: String
    let projectPath: String
    let kind: HomeList.Tree.Kind
    let name: String
    /// A worktree's, or its folder when detached.
    let branch: String?
}

struct SessionPlaces {
    var places: [String: SessionPlace] = [:]
    var threads: Set<String> = []

    init(_ built: HomeList.Built) {
        for section in built.sections {
            for tree in section.trees {
                let branch = tree.kind == .worktree ? tree.branch ?? tree.place ?? tree.label : nil
                for id in tree.sessions {
                    places[id] = SessionPlace(project: section.name, projectPath: section.id, kind: tree.kind, name: tree.label, branch: branch)
                }
            }
        }
        threads = Set(built.elsewhere)
    }

    @MainActor
    func line(_ session: SessionModel, inProject: Bool) -> SessionLine {
        let status = session.status
        let state = SessionText.state(session.summary, status, requests: session.requests)
        return SessionLine(pinned: session.summary.pinned == true, parts: parts(session.id, status, state: state, inProject: inProject))
    }

    /// A state that asks for something, or says what is being done, takes the whole line.
    func parts(_ id: String, _ status: Status, state: SessionLine.Part?, inProject: Bool) -> [SessionLine.Part] {
        if let state, status != .done { return [state] }
        return [state].compactMap(\.self) + place(id, inProject: inProject)
    }

    private func place(_ id: String, inProject: Bool) -> [SessionLine.Part] {
        guard let place = places[id] else { return threads.contains(id) ? [.thread] : [] }
        if inProject { return [place.branch.map { .branch($0) } ?? .local(place.name)] }
        return [.project(place.project)] + (place.branch.map { [.text($0)] } ?? [])
    }
}

/// What the Sessions home says about projects and sessions, over plain data.
enum Workspaces {
    /// "GM" for glow-me; a one-word name gives its first two letters.
    static func initials(_ name: String) -> String {
        let words = name.split { !$0.isLetter && !$0.isNumber }
        let letters = words.count > 1 ? words.prefix(2).compactMap(\.first).map(String.init).joined() : String(words.first?.prefix(2) ?? "")
        return letters.isEmpty ? "?" : letters.uppercased()
    }

    /// "1 needs you": a roll-up's count and the status those sessions have.
    static func label(_ status: Status, count: Int) -> String? {
        status.label.map { "\(count) \($0.lowercased())" }
    }

    /// "1 failed, 2 done": how many sessions have each status, for VoiceOver.
    static func breakdown(_ statuses: [Status]) -> String {
        Sidebar.breakdown(statuses).compactMap { label($0.status, count: $0.count) }.joined(separator: ", ")
    }

    /// The sessions working now, the last to move first.
    static func working(_ cards: [Sidebar.Card]) -> [String] {
        cards.filter { $0.status == .working }.sorted(by: latestFirst).map(\.id)
    }

    static func recent(_ cards: [Sidebar.Card], skipping: Set<String>) -> [String] {
        cards.filter { !skipping.contains($0.id) && $0.status != .working }
            .sorted(by: latestFirst).map(\.id)
    }

    static func latestFirst(_ a: Sidebar.Card, _ b: Sidebar.Card) -> Bool {
        a.updatedAt != b.updatedAt ? a.updatedAt > b.updatedAt : a.id < b.id
    }

    /// Every word of `query` is in the session's title, project, branch or agent.
    static func matches(_ query: String, in fields: [String]) -> Bool {
        query.split(whereSeparator: \.isWhitespace).allSatisfy { word in fields.contains { $0.localizedStandardContains(word) } }
    }

    /// What a project's corner dot says: the most urgent of the sessions that want a look.
    static func alert(_ statuses: [Status]) -> Status? {
        [.needsYou, .failed, .done].first { statuses.contains($0) }
    }

    /// "2 worktrees · 1 Local".
    static func line(worktrees: Int, locals: Int) -> String {
        var parts: [String] = []
        if worktrees > 0 { parts.append("\(worktrees) worktree\(worktrees == 1 ? "" : "s")") }
        if locals > 0 { parts.append("\(locals) Local\(locals == 1 ? "" : "s")") }
        if parts.isEmpty { parts.append("No worktrees") }
        return parts.joined(separator: " · ")
    }
}
