import DesignSystem
import Domain
import Stores
import SwiftUI
import Wire

private struct WorktreeProject: Identifiable {
    let id: String
}

enum Scope: Hashable {
    case all
    case threads
    case project(String)
}

/// `only` fixes it to one project, without the title or filter; without `projects` the filter leaves projects out. Both serve a column beside a sidebar.
@MainActor
struct HomeView: View {
    let host: HostModel
    let mac: String
    var only: String?
    /// Pushes a route from where a link can't, as a menu.
    var open: ((Route) -> Void)?
    var projects = true
    @State private var scope: Scope
    @State private var query: String
    @AppStorage("sessions.sort") private var sort = Sidebar.SessionSort.newest
    @AppStorage("sessions.projectSort") private var projectSort = HomeList.ProjectSort.manual
    @State private var action: RowAction?
    @State private var showsAll = false
    @State private var newWorktree: WorktreeProject?
    @State private var toast: Toast?
    /// The list shows, connected or not: it was live here, or the user asked for what was saved.
    @State private var showsSaved: Bool
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.projectFace) private var face

    init(host: HostModel, mac: String, only: String? = nil, open: ((Route) -> Void)? = nil, projects: Bool = true, scope: Scope = .all,
         query: String = "", showsSaved: Bool = false) {
        self.host = host
        self.mac = mac
        self.only = only
        self.open = open
        self.projects = projects
        _scope = State(initialValue: scope)
        _query = State(initialValue: query)
        _showsSaved = State(initialValue: showsSaved)
    }

    var body: some View {
        let built = host.homeList(sort: sort, projectSort: projectSort)
        VStack(spacing: 0) {
            if only == nil { topBar }
            if showsNoConnection {
                FirstLoad(host: host, showSaved: hasSaved ? { showsSaved = true } : nil)
            } else {
                list(built)
            }
        }
        .ditherBackground(.home(dark: colorScheme == .dark), height: 420)
        .screenBackground()
        .onChange(of: host.link, initial: true) { _, link in
            if link == .online { showsSaved = true }
        }
        #if os(iOS)
            .toolbar(only == nil ? .hidden : .automatic, for: .navigationBar)
        #endif
        .toolbar {
            if only != nil, let section = section(built) {
                ToolbarItem(placement: .primaryAction) {
                    Menu { projectMenu(section) } label: { Label("More", systemImage: Icon.more.systemName) }
                }
            }
        }
        .onChange(of: shown) { showsAll = false }
        .navigationTitle(only.flatMap { host.workspace.project($0)?.name } ?? host.name)
        .stale(host)
        .toast($toast)
        .sheet(item: $newWorktree) { project in NavigationStack { NewWorktreeView(host: host, project: project.id) } }
        .rowActions(host, $action)
    }

    private func list(_ built: HomeList.Built) -> some View {
        List {
            if only == nil { title(built).padding(.horizontal, Space.l).padding(.top, Space.s).bareRow() }
            // Elsewhere (a pushed project, the iPad's column) the shell draws it above the screen.
            if only == nil && projects { ConnectionBanner(host: host).padding(.horizontal, Space.l).padding(.top, Space.m).bareRow() }
            content(built)
            Color.clear.frame(height: Space.xl).bareRow()
        }
        .flatList()
        .scrollDismissesKeyboard(.immediately)
        .refreshable {
            var failed: (any Error)?
            async let sessions: Void = host.sessions.refresh()
            async let projects: Void = host.workspace.refreshProjects()
            do { try await sessions } catch { failed = error }
            do { try await projects } catch { failed = failed ?? error }
            if let note = Self.refreshNote(failed, mac: host.name, online: host.link == .online) { toast = Toast(note) }
        }
        .modifier(HomeDock(query: $query, offline: { !Self.canStart(host.reachability(at: .now)) }, marks: host.reachabilityMarks) { open?(.newSession(mac: mac, project: scopeProject)) })
    }

    private var topBar: some View {
        // The iPad's sidebar holds Settings.
        HomeBar(host: host, settings: projects ? open.map { open in { open(.settings) } } : nil)
    }

    private func title(_ built: HomeList.Built) -> some View {
        HStack(spacing: Space.s) {
            Text("Sessions").textStyle(.largeTitle).foregroundStyle(Palette.text.color).lineLimit(1).minimumScaleFactor(0.5).layoutPriority(1)
            Spacer(minLength: 0)
            ScopePicker(name: scopeName(built), face: scopeFace(built), picked: scope, choices: { scopeChoices(built) }, pick: { scope = $0 })
            ChoiceMenu(icon: .more, label: "Session options") {
                if let section = section(built) { projectMenu(section) }
                Menu("Sort worktree sessions") { ChoiceButtons(sortChoices) }
                if !automationChoices.isEmpty { Section { ChoiceButtons(automationChoices) } }
            }
        }
    }

    @ViewBuilder
    private func content(_ built: HomeList.Built) -> some View {
        let places = SessionPlaces(built)
        let groups = groups(built, places, in: shown, matching: query)
        let searching = !query.trimmingCharacters(in: .whitespaces).isEmpty
        let starting = searching ? [] : Self.starting(host.workspace.creations, in: shown)
        UpNextSections(host: host, mac: mac, groups: groups, starting: starting, places: places, inProject: scopeProject != nil, open: open,
                       action: $action, showsAll: $showsAll)
        if groups.isEmpty && starting.isEmpty { empty(searching: searching).bareRow() }
    }

    @ViewBuilder
    private func empty(searching: Bool) -> some View {
        Group {
            if searching {
                EmptyState("No matching sessions", figure: { Icon.search.image(size: 26).font(.system(size: 24)).foregroundStyle(Palette.text3.color) },
                           detail: "Try a title, project, branch or agent.")
            } else if projects && host.workspace.loaded && host.workspace.projects.isEmpty {
                EmptyState("No projects yet", mood: .waiting, detail: "Add a project on your machine to start sessions here.")
            } else {
                EmptyState("No sessions yet", mood: .waiting, detail: "Start one with the button below.")
            }
        }
        .padding(.vertical, Space.xxl)
    }

    private func groups(_ built: HomeList.Built, _ places: SessionPlaces, in scope: Scope, matching query: String = "") -> SessionGroups {
        let listed = host.sessions.recent.compactMap { host.sessions.session($0)?.listing.card }
        var ids: Set<String>
        switch scope {
        // Recent leaves out what another chat started; up next lists it once it asks for help.
        case .all: ids = Set(host.sessions.recent + host.sessions.upNext)
        case .threads: ids = places.threads
        case .project(let path): ids = Set(built.sections.first { $0.id == path }?.trees.flatMap(\.sessions) ?? [])
        }
        if !query.isEmpty {
            ids = ids.filter { id in
                guard let s = host.sessions.session(id)?.summary else { return false }
                let place = places.places[id]
                return Workspaces.matches(query, in: [SessionText.title(s), place?.project, place?.name, place?.branch, s.branch, AgentName.full(s.provider)].compactMap(\.self))
            }
        }
        return SessionGroups(upNext: host.sessions.upNext, cards: listed, ids: ids)
    }

    /// The sessions on their way in `scope`, oldest first.
    nonisolated static func starting(_ creations: [String: Creation], in scope: Scope) -> [Starting] {
        creations.filter { _, creation in
            guard let project = creation.project, !creation.done else { return false }
            switch scope {
            case .all: return true
            case .threads: return false
            case .project(let path): return path == project
            }
        }
        .map { Starting(id: $0.key, creation: $0.value) }
        .sorted { ($0.creation.started, $0.id) < ($1.creation.started, $1.id) }
    }

    /// Whether anything the Mac sent can still be read.
    private var hasSaved: Bool { host.workspace.loaded || !host.sessions.sessions.isEmpty }

    private var showsNoConnection: Bool {
        only == nil && host.link != .online && !(hasSaved && showsSaved)
    }

    nonisolated static func canStart(_ reachability: Reachability) -> Bool {
        reachability == .online || reachability == .connecting
    }

    /// A new route can change `only` under the same view.
    private var shown: Scope {
        only.map(Scope.project) ?? scope
    }

    private func scopeName(_ built: HomeList.Built) -> String {
        switch scope {
        case .all: "All projects"
        case .threads: "Threads"
        case .project(let path): built.sections.first { $0.id == path }?.name ?? "All projects"
        }
    }

    private func scopeFace(_ built: HomeList.Built) -> ProjectFace {
        switch scope {
        case .threads: .icon(.sessions)
        case .project(let path) where built.sections.contains { $0.id == path }: face(scopeName(built))
        default: .icon(.layers)
        }
    }

    func scopeChoices(_ built: HomeList.Built) -> [ScopeChoice] {
        let places = SessionPlaces(built)
        func choice(_ scope: Scope, _ name: String, _ face: ProjectFace) -> ScopeChoice {
            ScopeChoice(scope: scope, name: name, face: face, groups: groups(built, places, in: scope))
        }
        return [choice(.all, "All projects", .icon(.layers))]
            + (projects ? built.sections : []).map { choice(.project($0.id), $0.name, face($0.name)) }
            + [choice(.threads, "Threads", .icon(.sessions))]
    }

    private var scopeProject: String? {
        if case .project(let path) = shown { return path }
        return nil
    }

    var sortChoices: [Choice] {
        [("Newest", Sidebar.SessionSort.newest), ("Status", .status), ("Recent activity", .activity), ("Name", .name)].map { title, value in
            Choice(title: title, checked: sort == value) { sort = value }
        }
    }

    var automationChoices: [Choice] {
        // A link inside a Menu doesn't push onto the stack.
        guard only == nil, let open, host.workspace.automations != nil else { return [] }
        return [Choice(title: "Automations", icon: .automation) { open(.automations(mac: mac)) }]
    }

    private func section(_ built: HomeList.Built) -> HomeList.Section? {
        built.sections.first { $0.id == scopeProject }
    }

    @ViewBuilder
    private func projectMenu(_ section: HomeList.Section) -> some View {
        Section { ChoiceButtons(projectChoices(section)) }
        Section { ChoiceButtons(treesChoices(section)) }
    }

    func treesChoices(_ section: HomeList.Section) -> [Choice] {
        guard let open else { return [] }
        let worktrees = section.trees.count { $0.kind == .worktree }
        return [Choice(title: "Worktrees and Locals", detail: Workspaces.line(worktrees: worktrees, locals: section.trees.count - worktrees), icon: .folder) {
            open(.trees(mac: mac, project: section.id))
        }]
    }

    func projectChoices(_ section: HomeList.Section) -> [Choice] {
        var choices: [Choice] = []
        if host.workspace.canManage {
            choices.append(Choice(title: "New Worktree", icon: .worktree) { newWorktree = WorktreeProject(id: section.id) })
            choices.append(Choice(title: "New Local", icon: .laptop) { action = .newLocal(project: section.id) })
        }
        if let open, host.hello?.has(Caps.gh) == true {
            choices.append(Choice(title: "Pull Requests", icon: .prOpen) { open(.pullRequests(mac: mac, project: section.id)) })
        }
        return choices
    }

    /// Nothing while offline, which the stale strip already says, or when cancelled.
    nonisolated static func refreshNote(_ error: (any Error)?, mac: String, online: Bool) -> String? {
        guard let error, online, let why = ErrorText.describe(error, mac: mac) else { return nil }
        return "Couldn't refresh · \(why)"
    }
}

enum TreeRow {
    static func route(_ tree: HomeList.Tree, mac: String) -> Route {
        tree.kind == .local ? .local(mac: mac, id: tree.id) : .worktree(mac: mac, path: tree.id)
    }

    static func symbol(_ kind: HomeList.Tree.Kind) -> String {
        switch kind {
        case .own: Icon.laptop.systemName
        case .local: Icon.laptop.systemName
        case .worktree: Icon.worktree.systemName
        }
    }
}

extension HostModel {
    /// The chats of the worktree or Local `route` names, in its list's order; of a project, those of its main checkout.
    public func chats(in route: Route) -> [Route] {
        let trees = homeList().sections.flatMap { section in section.trees.map { (section, $0) } }
        let found = trees.first { section, tree in
            if case .project(_, let path) = route { return section.id == path && tree.kind == .own }
            return TreeRow.route(tree, mac: mac) == route
        }
        return found?.1.sessions.map { .chat(mac: mac, agentId: $0) } ?? []
    }

    /// The home list from what the stores hold now, without the trees being deleted.
    func homeList(sort: Sidebar.SessionSort = .newest, projectSort: HomeList.ProjectSort = .manual, open: String? = nil)
        -> HomeList.Built
    {
        let w = workspace
        let listed = sessions.recent.compactMap { sessions.session($0)?.listing }
        return HomeList.build(projects: w.projects, names: w.names, locals: w.locals, localOfTerminal: w.localOfTerminal, sessions: listed,
                              terminalCwds: w.terminalCwds, open: open, sort: sort, projectSort: projectSort, hiding: w.hidden)
    }
}
