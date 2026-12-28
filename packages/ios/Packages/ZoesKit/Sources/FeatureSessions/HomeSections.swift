import Domain
import Stores

enum HomeGrouping: String {
    case project, status
}

@MainActor
struct HomeSource {
    let host: HostModel
    let mac: String
    let built: HomeList.Built
    let places: SessionPlaces
    private let visible: Set<String>
    private var projectSessions: [String: Set<String>] = [:]

    init(host: HostModel, mac: String, built: HomeList.Built) {
        self.host = host
        self.mac = mac
        self.built = built
        var places = SessionPlaces(built)
        for id in host.sessions.upNext where places.places[id] == nil && !places.threads.contains(id) {
            var ancestor = id
            var seen = Set<String>()
            while let parent = host.sessions.session(ancestor)?.listing.parent, seen.insert(parent).inserted {
                ancestor = parent
                if places.places[ancestor] != nil || places.threads.contains(ancestor) { break }
            }
            if let place = places.places[ancestor] { places.places[id] = place }
            else if places.threads.contains(ancestor) { places.threads.insert(id) }
        }
        self.places = places
        visible = Set(places.places.keys).union(places.threads)
        for (id, place) in places.places {
            projectSessions[place.projectPath, default: []].insert(id)
        }
    }

    func groups(in scope: Scope, matching query: String = "") -> SessionGroups {
        var ids: Set<String>
        switch scope {
        case .all: ids = visible
        case .threads: ids = places.threads
        case .project(let path, _): ids = projectSessions[path] ?? []
        }
        if !query.isEmpty {
            ids = ids.filter { id in
                guard let s = host.sessions.session(id)?.summary else { return false }
                let place = places.places[id]
                return Workspaces.matches(query, in: [SessionText.title(s), place?.project, place?.name, place?.branch, s.branch, AgentName.full(s.provider)].compactMap(\.self))
            }
        }
        let cards = ids.compactMap { host.sessions.session($0)?.listing.card }
        return SessionGroups(upNext: host.sessions.upNext, cards: cards, ids: ids)
    }
}

@MainActor
struct HomeSection: Identifiable {
    enum Key: Hashable {
        case upNext, working, recent, project(machine: String, path: String), threads
    }

    struct Row: Identifiable {
        let source: HomeSource
        let session: SessionModel
        let id: Route
    }

    struct Launch: Identifiable {
        let host: HostModel
        let item: Starting
        let id: Route
    }

    let id: Key
    let title: String
    /// The one machine a project's sessions are on; nil when they are on several.
    var machine: String?
    var launches: [Launch] = []
    var rows: [Row] = []
    var count: Int { launches.count + rows.count }
    var isProject: Bool { if case .project = id { true } else { false } }

    static func build(_ sources: [HomeSource], grouping: HomeGrouping, scope: Scope, query: String) -> [Self] {
        var upNext = Self(id: .upNext, title: "Up next")
        var working = Self(id: .working, title: "Working")
        var recent = Self(id: .recent, title: "Recent")
        let merged = HomeProject.merge(sources)
        let picked = merged.first { $0.holds(scope) }
        let searching = !query.trimmingCharacters(in: .whitespaces).isEmpty
        for source in sources {
            let host = source.host
            var scope = scope
            if let picked {
                guard let checkout = picked.checkouts.first(where: { $0.source.host === host }) else { continue }
                scope = .project(checkout.section.id)
            } else if case .project(_, let machine?) = scope, machine != host.id {
                continue
            }
            let groups = source.groups(in: scope, matching: query)
            if !searching {
                working.launches += HomeView.starting(host.workspace.creations, in: scope).map {
                    Launch(host: host, item: $0, id: .starting(mac: source.mac, requestId: $0.id))
                }
            }
            func rows(_ ids: [String]) -> [Row] {
                ids.compactMap { id in
                    host.sessions.session(id).map { Row(source: source, session: $0, id: .chat(mac: source.mac, agentId: id)) }
                }
            }
            upNext.rows += rows(groups.upNext)
            working.rows += rows(groups.working)
            recent.rows += rows(groups.recent)
        }
        if sources.count > 1 {
            upNext.rows.sort { Order.upNextFirst($0.session.ranked, $1.session.ranked) }
            working.launches.sort { $0.item.creation.started < $1.item.creation.started }
            working.rows.sort { Workspaces.latestFirst($0.session.listing.card, $1.session.listing.card) }
            recent.rows.sort { Workspaces.latestFirst($0.session.listing.card, $1.session.listing.card) }
        }
        let status = [upNext, working, recent].filter { $0.count > 0 }
        guard grouping == .project else { return status }
        let owner = Dictionary(uniqueKeysWithValues: merged.flatMap { project in project.checkouts.map { ($0.key, project.key) } })
        func key(_ host: HostModel, _ path: String?) -> Key {
            path.flatMap { owner[.project(machine: host.id, path: $0)] } ?? .threads
        }
        let rows = Dictionary(grouping: status.flatMap(\.rows)) { key($0.source.host, $0.source.places.places[$0.session.id]?.projectPath) }
        let launches = Dictionary(grouping: working.launches) { key($0.host, $0.item.creation.project) }
        var projects = merged.compactMap { project -> Self? in
            var section = Self(id: project.key, title: project.name, launches: launches[project.key] ?? [], rows: rows[project.key] ?? [])
            guard section.count > 0 else { return nil }
            let machines = project.checkouts.map(\.source.host).filter { host in
                section.launches.contains { $0.host === host } || section.rows.contains { $0.source.host === host }
            }
            if machines.count == 1 { section.machine = machines[0].name }
            return section
        }
        if rows[.threads] != nil || launches[.threads] != nil {
            projects.append(Self(id: .threads, title: "Threads", launches: launches[.threads] ?? [], rows: rows[.threads] ?? []))
        }
        return projects
    }
}
