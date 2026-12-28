import DesignSystem
import Domain
import Stores
import SwiftUI
import Wire

private struct WorktreeProject: Identifiable {
    let id: String
    let host: HostModel
}

enum Scope: Hashable {
    case all
    case threads
    /// The project with a checkout at this path, and that repository's checkouts on other machines.
    case project(String, machine: String? = nil)
}

@MainActor
struct HomeView: View {
    let host: HostModel
    let mac: String
    var only: String?
    /// Pushes a route from where a link can't, as a menu.
    var open: ((Route) -> Void)?
    let sidebar: Bool
    let machines: [HostModel]?
    @State private var scope: Scope
    @State private var query: String
    @AppStorage("sessions.sort") private var sort = Sidebar.SessionSort.newest
    @AppStorage("sessions.projectSort") private var projectSort = HomeList.ProjectSort.manual
    @AppStorage("sessions.grouping") private var grouping = HomeGrouping.status
    @State private var action: RowAction?
    @State private var showsAll = false
    @State private var newWorktree: WorktreeProject?
    @State private var toast: Toast?
    /// The list shows, connected or not: it was live here, or the user asked for what was saved.
    @State private var showsSaved: Bool
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.projectFace) private var face

    init(host: HostModel, mac: String, only: String? = nil, open: ((Route) -> Void)? = nil, sidebar: Bool = false, scope: Scope = .all,
         query: String = "", showsSaved: Bool = false, machines: [HostModel]? = nil) {
        self.host = host
        self.mac = mac
        self.only = only
        self.open = open
        self.sidebar = sidebar
        self.machines = machines
        _scope = State(initialValue: scope)
        _query = State(initialValue: query)
        _showsSaved = State(initialValue: showsSaved)
    }

    private var hosts: [HostModel] { machines ?? [host] }
    private var allMachines: Bool { machines != nil }

    var sources: [HomeSource] {
        hosts.map { HomeSource(host: $0, mac: allMachines ? $0.mac : mac, built: $0.homeList(sort: sort, projectSort: projectSort)) }
    }

    private func startingPoint(_ project: HomeProject?) -> HomeProject.Checkout? {
        project?.startingPoint(preferring: startingHost) { Self.canStart($0.reachability(at: .now)) }
    }

    private var startingHost: HostModel {
        guard allMachines, let last = LastSetup(from: .standard).machine else { return host }
        return hosts.first { $0.id == last && Self.canStart($0.reachability(at: .now)) } ?? host
    }

    var body: some View {
        let sources = sources
        let project = HomeProject.merge(sources).first { $0.holds(shown) }
        VStack(spacing: 0) {
            if showsHomeBar { topBar }
            if showsNoConnection {
                FirstLoad(host: host, showSaved: hasSaved ? { showsSaved = true } : nil)
            } else {
                list(sources, project)
            }
        }
        .ditherBackground(.home(dark: colorScheme == .dark), height: 420)
        .screenBackground()
        .onChange(of: host.link, initial: true) { _, link in
            if link == .online { showsSaved = true }
        }
        #if os(iOS)
            .toolbar(showsHomeBar ? .hidden : .visible, for: .navigationBar)
            .navigationBarTitleDisplayMode(.inline)
        #endif
        .toolbar {
            if only != nil, let project {
                ToolbarItem(placement: .primaryAction) {
                    Menu { projectMenu(project) } label: { Label("More", systemImage: Icon.more.systemName) }
                }
            }
        }
        .onChange(of: shown) { showsAll = false }
        .onChange(of: grouping) { showsAll = false }
        .onChange(of: hosts.map(\.id)) { _, ids in
            if case .project(_, let owner) = scope, !ids.contains(where: { $0 == owner }) { scope = .all }
        }
        .navigationTitle(allMachines ? "All machines" : only.flatMap { host.workspace.project($0)?.name } ?? host.name)
        .toast($toast)
        .sheet(item: $newWorktree) { project in NavigationStack { NewWorktreeView(host: project.host, project: project.id) } }
        .rowActions(host, $action, machines: machines)
    }

    private func list(_ sources: [HomeSource], _ project: HomeProject?) -> some View {
        List {
            if only == nil { title(sources, project).padding(.horizontal, Space.l).padding(.top, Space.s).bareRow() }
            if showsHomeBar || allMachines {
                ForEach(hosts) { machine in
                    ConnectionBanner(host: machine).padding(.horizontal, Space.l).padding(.top, Space.m).bareRow()
                }
            }
            content(sources)
            Color.clear.frame(height: Space.xl).bareRow()
        }
        .flatList()
        .scrollDismissesKeyboard(.immediately)
        .refreshable {
            for machine in hosts where machine.link == .online {
                var failed: (any Error)?
                async let sessions: Void = machine.sessions.refresh()
                async let projects: Void = machine.workspace.refreshProjects()
                do { try await sessions } catch { failed = error }
                do { try await projects } catch { failed = failed ?? error }
                if let note = Self.refreshNote(failed, mac: machine.name, online: machine.link == .online) { toast = Toast(note) }
            }
        }
        .modifier(HomeDock(query: $query, offline: { !Self.canStart((startingPoint(project)?.source.host ?? startingHost).reachability(at: .now)) },
                           marks: (project?.checkouts.map(\.source.host) ?? hosts).flatMap(\.reachabilityMarks).sorted()) {
            let start = startingPoint(project)
            open?(.newSession(mac: start?.source.mac ?? (allMachines ? startingHost.mac : mac), project: start?.section.id ?? only))
        })
    }

    private var showsHomeBar: Bool { only == nil && !sidebar }

    private var topBar: some View {
        HomeBar(host: host, settings: open.map { open in { open(.settings) } })
    }

    private func title(_ sources: [HomeSource], _ project: HomeProject?) -> some View {
        let picker = ScopePicker(name: scopeName(project), face: scopeFace(project), picked: scope, choices: { scopeChoices(sources) }, pick: { scope = $0 })
        let options = ChoiceMenu(icon: .more, label: "Session options") {
            Submenu("Group by", value: grouping == .project ? "Project" : "Status", icon: Icon.layers.image(size: 17)) {
                MenuChoice("Project", picked: grouping == .project) { grouping = .project }
                MenuChoice("Status", picked: grouping == .status) { grouping = .status }
            }
            if let project { projectMenu(project) }
            Menu("Sort worktree sessions") { ChoiceButtons(sortChoices) }
            let automations = automationChoices(project)
            if !automations.isEmpty { Section { ChoiceButtons(automations) } }
        }
        return ViewThatFits(in: .horizontal) {
            HStack(spacing: Space.s) {
                LargeTitle("Sessions")
                Spacer(minLength: 0)
                picker
                options
            }
            VStack(alignment: .leading, spacing: Space.xs) {
                HStack {
                    LargeTitle("Sessions").lineLimit(1).minimumScaleFactor(0.5)
                    Spacer()
                    options
                }
                picker
            }
        }
    }

    @ViewBuilder
    private func content(_ sources: [HomeSource]) -> some View {
        let mode = only == nil ? grouping : .status
        let sections = HomeSection.build(sources, grouping: mode, scope: shown, query: query)
        ForEach(sections) { section in
            HomeSectionRows(section: section, inProject: scopeProject != nil || mode == .project, allMachines: allMachines,
                            open: open, action: $action, showsAll: $showsAll)
        }
        if sections.isEmpty { empty(searching: !query.trimmingCharacters(in: .whitespaces).isEmpty).bareRow() }
    }

    @ViewBuilder
    private func empty(searching: Bool) -> some View {
        Group {
            if searching {
                EmptyState("No matching sessions", figure: { Icon.search.image(size: 26).font(.system(size: 24)).foregroundStyle(Palette.text3.color) },
                           detail: "Try a title, project, branch or agent.")
            } else if !sidebar && hosts.allSatisfy({ $0.workspace.loaded && $0.workspace.projects.isEmpty }) {
                EmptyState("No projects yet", mood: .waiting, detail: "Add a project on your machine to start sessions here.")
            } else {
                EmptyState("No sessions yet", mood: .waiting, detail: "Start one with the button below.")
            }
        }
        .padding(.vertical, Space.xxl)
    }

    /// The sessions on their way in `scope`, oldest first.
    nonisolated static func starting(_ creations: [String: Creation], in scope: Scope) -> [Starting] {
        creations.filter { _, creation in
            guard let project = creation.project, !creation.done else { return false }
            switch scope {
            case .all: return true
            case .threads: return false
            case .project(let path, _): return path == project
            }
        }
        .map { Starting(id: $0.key, creation: $0.value) }
        .sorted { ($0.creation.started, $0.id) < ($1.creation.started, $1.id) }
    }

    /// Whether anything the Mac sent can still be read.
    private var hasSaved: Bool { hosts.contains { $0.workspace.loaded || !$0.sessions.sessions.isEmpty } }

    private var showsNoConnection: Bool {
        only == nil && host.link != .online && !(hasSaved && showsSaved)
    }

    nonisolated static func canStart(_ reachability: Reachability) -> Bool {
        reachability == .online || reachability == .connecting
    }

    /// A new route can change `only` under the same view.
    private var shown: Scope {
        only.map { .project($0) } ?? scope
    }

    private func scopeName(_ project: HomeProject?) -> String {
        if scope == .threads { return "Threads" }
        return project?.name ?? "All projects"
    }

    private func scopeFace(_ project: HomeProject?) -> ProjectFace {
        if scope == .threads { return .icon(.sessions) }
        return project.map { face($0.name) } ?? .icon(.layers)
    }

    func scopeChoices(_ sources: [HomeSource]) -> [ScopeChoice] {
        var choices = [ScopeChoice(scope: .all, name: "All projects", face: .icon(.layers), groups: sources.map { $0.groups(in: .all) })]
        if !sidebar || allMachines {
            let projects = HomeProject.merge(sources)
            let named = Dictionary(grouping: projects, by: \.name)
            for project in projects {
                let first = project.checkouts[0]
                let scope = project.holds(shown) ? shown : .project(first.section.id, machine: allMachines ? first.source.host.id : nil)
                let machines = project.checkouts.map(\.source.host.name).joined(separator: ", ")
                let name = allMachines && named[project.name]!.count > 1 ? "\(project.name) · \(machines)" : project.name
                choices.append(ScopeChoice(scope: scope, name: name, face: face(project.name),
                                           groups: project.checkouts.map { $0.source.groups(in: .project($0.section.id)) }))
            }
        }
        choices.append(ScopeChoice(scope: .threads, name: "Threads", face: .icon(.sessions), groups: sources.map { $0.groups(in: .threads) }))
        return choices
    }

    private var scopeProject: String? {
        if case .project(let path, _) = shown { return path }
        return nil
    }

    var sortChoices: [Choice] {
        [("Newest", Sidebar.SessionSort.newest), ("Status", .status), ("Recent activity", .activity), ("Name", .name)].map { title, value in
            Choice(title: title, checked: sort == value) { sort = value }
        }
    }

    private func automationChoices(_ project: HomeProject?) -> [Choice] {
        // A link inside a Menu doesn't push onto the stack.
        guard only == nil, let open else { return [] }
        let available = project?.checkouts.map(\.source.host) ?? hosts
        return available.filter { $0.workspace.automations != nil }.map { machine in
            Choice(title: allMachines ? "Automations · \(machine.name)" : "Automations", icon: .automation) { open(.automations(mac: machine.mac)) }
        }
    }

    @ViewBuilder
    private func projectMenu(_ project: HomeProject) -> some View {
        if project.checkouts.count == 1 {
            checkoutMenu(project.checkouts[0])
        } else {
            ForEach(project.checkouts, id: \.key) { checkout in
                Menu(checkout.source.host.name) { checkoutMenu(checkout) }
            }
        }
    }

    @ViewBuilder
    private func checkoutMenu(_ checkout: HomeProject.Checkout) -> some View {
        Section { ChoiceButtons(projectChoices(checkout)) }
        Section { ChoiceButtons(treesChoices(checkout)) }
    }

    func treesChoices(_ checkout: HomeProject.Checkout) -> [Choice] {
        guard let open else { return [] }
        let section = checkout.section
        let worktrees = section.trees.count { $0.kind == .worktree }
        return [Choice(title: "Worktrees and Locals", detail: Workspaces.line(worktrees: worktrees, locals: section.trees.count - worktrees), icon: .folder) {
            open(.trees(mac: checkout.source.mac, project: section.id))
        }]
    }

    func projectChoices(_ checkout: HomeProject.Checkout) -> [Choice] {
        let (host, section) = (checkout.source.host, checkout.section)
        var choices: [Choice] = []
        if host.workspace.canManage {
            choices.append(Choice(title: "New Worktree", icon: .worktree) { newWorktree = WorktreeProject(id: section.id, host: host) })
            choices.append(Choice(title: "New Local", icon: .laptop) { action = .newLocal(machine: host.id, project: section.id) })
        }
        if let open, host.hello?.has(Caps.gh) == true {
            choices.append(Choice(title: "Pull Requests", icon: .prOpen) { open(.pullRequests(mac: checkout.source.mac, project: section.id)) })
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
    public func newSession(in route: Route?) -> Route {
        let project: String?
        switch route {
        case .project(_, let path): project = path
        case .worktree(_, let path): project = workspace.place(of: path)?.project
        case .local(_, let id): project = workspace.locals.first { $0.id == id }?.project
        default: project = nil
        }
        return .newSession(mac: mac, project: project, place: route?.tree)
    }

    /// The chats of the worktree or Local `route` names, in its list's order; of a project, those of its main checkout.
    public func chats(in route: Route) -> [Route] {
        let trees = homeList().sections.flatMap { section in section.trees.map { (section, $0) } }
        let found = trees.first { section, tree in
            if case .project(_, let path) = route { return section.id == path && tree.kind == .own }
            return TreeRow.route(tree, mac: mac) == route
        }
        return found?.1.sessions.map { .chat(mac: mac, agentId: $0) } ?? []
    }

    /// The worktree or Local that closing session `id` would empty, or nil when the phone can't delete it.
    func emptied(closing id: String) -> HomeList.Tree? {
        guard workspace.canManage else { return nil }
        let starting = Set(workspace.creations.values.filter { !$0.done && $0.error == nil }.compactMap(\.place))
        return homeList().emptied(closing: id, starting: starting) { sessions.session($0)?.listing.terminalId }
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
