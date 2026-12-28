import AttachUI
import DesignSystem
import Domain
import Stores
import SwiftUI
import Wire

enum StartProject: Hashable {
    case first
    case none
    case path(String)

    @MainActor
    func path(in workspace: WorkspaceStore) -> String {
        switch self {
        case .first: workspace.ownProjects.first?.path ?? ""
        case .none: ""
        case .path(let path): path
        }
    }
}

extension EnvironmentValues {
    /// The machines a new session can start on, which the app shell sets.
    @Entry public var launchHosts: [HostModel] = []
    @Entry package var sessionLaunch: SessionLaunch?
}

/// Once sent, the same screen looks like the chat it is about to be, and the chat takes its place.
@MainActor
public struct NewSessionScreen: View {
    @Environment(\.sessionLaunch) private var launch
    let host: HostModel
    let route: Route
    let picked: (HostModel) -> Void
    let sent: (String, [String]) -> AnyView

    /// `picked` hears which machine it starts on after another is picked; `sent` draws a sent prompt and its images' paths as the chat does.
    public init(host: HostModel, route: Route, picked: @escaping (HostModel) -> Void, sent: @escaping (String, [String]) -> AnyView) {
        self.host = host
        self.route = route
        self.picked = picked
        self.sent = sent
    }

    private func resume(_ form: LaunchForm) -> LaunchForm {
        launch?.resume(form, for: route) ?? form
    }

    public var body: some View {
        switch route {
        case .newSession(_, let project, let place, let prompt):
            NewSessionView(
                host: host, project: project.map(StartProject.path) ?? .first,
                place: place.map { Places.place(key: $0, locals: host.workspace.locals) }, prompt: prompt ?? "", defaults: .standard, resume: resume, picked: picked,
                sent: sent)
        case .starting(_, let requestId):
            NewSessionView(host: host, starting: requestId, defaults: .standard, resume: resume, picked: picked, sent: sent)
        default:
            EmptyView()
        }
    }
}

@MainActor
struct NewSessionView: View {
    @State var form: LaunchForm
    var host: HostModel { form.host }
    var images: LaunchImages { form.images }
    var requestId: String? { form.requestId }
    var draft: NewSessionDraft {
        get { form.draft }
        nonmutating set { form.draft = newValue }
    }
    let preview: NewSessionPreview
    /// Where the last picks are kept; nil keeps none.
    let defaults: UserDefaults?
    let picked: (HostModel) -> Void
    let sent: (String, [String]) -> AnyView
    @State var confirmingFull = false
    /// The machine's agents came since it was picked, and the draft was checked against them.
    @State private var checked = false
    @State var confirmingStart = false
    /// The start as last seen, kept once the store has let it go.
    @State private var last: Creation?
    @State private var chat: ChatStore?
    /// How far down the prompt starts its way up to where the chat shows it.
    @State private var rise: CGFloat = 0
    @State var worktreeOptions = false
    @State var worktreeDraft = NewSessionDraft(project: "", place: .newWorktree)
    @State private var confirmingDiscard = false
    @State var providersError: String?
    @State var effortOpen = false
    @State var attachSource: AttachSource?
    @State private var composerTop: CGFloat?
    /// How much taller the composer can get, with the note still over it.
    @State var headroom: CGFloat = 0
    @State var composerExpanded = false
    @FocusState var focused: Bool
    @Environment(\.openURL) private var openURL
    @Environment(\.dismiss) private var dismiss
    @Environment(\.projectFace) var face
    @Environment(\.sessionLaunch) private var launch
    @Environment(\.launchHosts) private var launchHosts
    @Environment(\.colorScheme) var scheme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    init(
        host: HostModel, project: StartProject, place: NewSessionDraft.Place?, prompt: String = "", images: LaunchImages? = nil,
        preview: NewSessionPreview = NewSessionPreview(), defaults: UserDefaults? = nil, resume: (LaunchForm) -> LaunchForm = { $0 },
        picked: @escaping (HostModel) -> Void = { _ in }, sent: @escaping (String, [String]) -> AnyView = { text, _ in AnyView(Text(text)) }
    ) {
        self.preview = preview
        self.defaults = defaults
        self.picked = picked
        self.sent = sent
        let last = defaults.map(LastSetup.init(from:)) ?? LastSetup()
        let lastProject = project == .first ? last.project(on: host.id, in: host.workspace.ownProjects) : nil
        var draft = NewSessionDraft(project: lastProject ?? project.path(in: host.workspace), place: place ?? .newWorktree)
        let accessPicked = last.fill(&draft, on: host.id, canMakeLocal: place == nil && host.workspace.canManage)
        draft.seed = Int.random(in: 0..<1_000_000)
        draft.prompt = prompt
        if let provider = preview.provider { (draft.provider, draft.model, draft.effort) = (provider, preview.model, preview.effort) }
        let form = LaunchForm(host: host, draft: draft, images: images)
        form.accessPicked = accessPicked
        _form = State(initialValue: resume(form))
    }

    init(host: HostModel, starting requestId: String, preview: NewSessionPreview = NewSessionPreview(), defaults: UserDefaults? = nil,
         resume: (LaunchForm) -> LaunchForm = { $0 }, picked: @escaping (HostModel) -> Void = { _ in }, sent: @escaping (String, [String]) -> AnyView) {
        let creation = preview.creation ?? host.workspace.creations[requestId]
        self.preview = preview
        self.defaults = defaults
        self.picked = picked
        self.sent = sent
        let draft = creation?.draft ?? NewSessionDraft(project: creation?.project ?? "", place: .newWorktree)
        _form = State(initialValue: resume(LaunchForm(host: host, draft: draft, images: creation?.images, requestId: requestId)))
    }

    var workspace: WorkspaceStore { host.workspace }
    var starting: Bool { requestId != nil }
    private var creation: Creation? { preview.creation ?? requestId.flatMap { workspace.creations[$0] } ?? last }
    var project: Project? { workspace.project(draft.project) }
    var mainTree: String { Self.main(of: project) ?? draft.project }
    var providers: AgentProviders? { workspace.providers }
    var info: ProviderInfo? { providers?.info(draft.provider.rawValue) }
    var neverAsks: Bool { info?.neverAsks == true }
    var branches: BranchList? { preview.branches ?? workspace.branches[mainTree] }
    var taken: Set<String> { Places.taken(project: project, branches: branches) }
    var canSpawn: Bool { host.hello?.scopes?.contains(.spawn) ?? true }
    var problem: String? {
        canSpawn ? draft.problem(taken: taken) : "Your machine doesn't let this device start sessions"
    }
    var places: [Places.Option] { Places.options(canManage: workspace.canManage, canSpawn: canSpawn) }
    var existing: Places.Option? {
        project.flatMap { Places.existing(draft.place, project: $0, locals: workspace.locals, names: workspace.names) }
    }
    var online: Bool { host.link == .online }
    var accounts: [Account] {
        (workspace.accounts[draft.provider.rawValue] ?? []).filter(\.signedIn)
    }

    var body: some View {
        screen
        .navigationTitle("New session")
        #if os(iOS)
            .navigationBarTitleDisplayMode(.inline)
            .navigationBarBackButtonHidden(hasDraft)
        #endif
        .toolbar { navigation }
        .sheet(isPresented: $worktreeOptions) { worktreeEditor }
        .onChange(of: ObjectIdentifier(host), initial: true) { _, _ in picked(host) }
        .task(id: host.id) { await load() }
        .task(id: [host.id, draft.provider.rawValue, online ? "online" : ""]) { await loadModels(workspace, draft.provider) }
        .task(id: creation?.agentId) {
            if let agentId = creation?.agentId { await handOver(to: agentId) }
        }
        .onChange(of: requestId, initial: true) { old, id in
            if let old, old != id { workspace.watch(old, false) }
            if let id { workspace.watch(id, true) }
        }
        .onChange(of: creation?.error != nil) { _, failed in
            if failed { Haptics.warning() }
        }
        .onDisappear {
            form.stopWatching(unlessKeptBy: launch)
            chat?.disappear()
        }
        .onChange(of: workspace.ownProjects.map(\.path)) { _, paths in
            guard let wantedProject = form.wantedProject, !paths.isEmpty else { return }
            draft.move(from: wantedProject, to: workspace.ownProjects, listed: workspace.models[draft.provider.rawValue] ?? [])
            form.wantedProject = nil
        }
        .onChange(of: places) { _, _ in settlePlace() }
        .onChange(of: hosts.map(ObjectIdentifier.init)) { _, _ in
            // Trying again or pairing again replaces a machine's link.
            guard !starting, !hosts.contains(where: { $0 === host }),
                  let again = hosts.first(where: { $0.credentials.host == host.credentials.host }) else { return }
            pick(host: again)
        }
        .onChange(of: online) { _, online in
            if online && !checked {
                Task { await load() }
            } else if online && workspace.branchErrors[mainTree] != nil {
                Task { await loadBranches() }
            }
        }
        .onChange(of: draft.provider) { _, provider in Task { [workspace] in try? await workspace.loadAccounts(provider: provider.rawValue) } }
        .onChange(of: draft.project) { _, _ in Task { await loadBranches() } }
    }

    nonisolated static let screenSpace = "screen"

    private var hasDraft: Bool {
        !starting && (!draft.prompt.isEmpty || !images.list.isEmpty)
    }

    @ToolbarContentBuilder
    private var navigation: some ToolbarContent {
        if hasDraft {
            ToolbarItem(placement: .navigation) {
                Button("Back", systemImage: "chevron.backward") { confirmingDiscard = true }
                    .labelStyle(.iconOnly)
                    .alert("Discard this draft?", isPresented: $confirmingDiscard) {
                        Button("Discard", role: .destructive) { dismiss() }
                        Button("Keep Editing", role: .cancel) {}
                    }
            }
        }
        if starting, let creation, let plan = creation.plan {
            ToolbarItem(placement: .principal) {
                VStack(spacing: 2) {
                    Text(creation.title.isEmpty ? "New session" : creation.title).font(Typography.headline)
                    Text(SessionText.launchPlace(plan, project: workspace.project(plan.spec.project)))
                        .font(.caption.monospaced()).foregroundStyle(Palette.text2.color).truncationMode(.middle)
                }
                .lineLimit(1)
            }
        }
    }

    private var worktreeEditor: some View {
        let problem = worktreeDraft.problem(taken: taken)
        return NavigationStack {
            WorktreeSheet(
                project: project?.name, draft: $worktreeDraft, branches: branches, branchError: workspace.branchErrors[mainTree],
                retryBranches: { Task { await loadBranches() } }, canChooseSource: workspace.canManage, taken: taken,
                setup: nil, actionTitle: "Done", actionEnabled: problem == nil, problem: problem, cancel: { worktreeOptions = false }
            ) {
                (draft.source, draft.base, draft.name) = (worktreeDraft.source, worktreeDraft.base, worktreeDraft.name)
                worktreeOptions = false
            }
        }
        .presentationDetents([.height(470), .large])
    }

    private var screen: some View {
        VStack(spacing: 0) {
            ZStack {
                if starting {
                    StartingThread(creation: creation, rise: rise, sent: sentPrompt, edit: editSetup) { requestId.map(workspace.runKept) }
                        .transition(.asymmetric(insertion: .identity, removal: .opacity))
                } else {
                    setupForm.transition(.opacity)
                }
            }
            .frame(maxHeight: .infinity)
            VStack(spacing: Space.m) {
                if !starting {
                    note.offset(y: composerExpanded ? -headroom : 0).animation(reduceMotion ? nil : .composer, value: composerExpanded)
                }
                composer
                    .onGeometryChange(for: CGFloat.self) { $0.frame(in: .named(Self.screenSpace)).minY } action: { composerTop = $0 }
            }
            .onGeometryChange(for: CGFloat.self) { $0.frame(in: .named(Self.screenSpace)).minY } action: { headroom = max($0 - Space.s, 0) }
            .padding(.horizontal, Space.l)
            .padding(.bottom, Space.s)
            .frame(maxWidth: 744)
        }
        .coordinateSpace(.named(Self.screenSpace))
        .background { if !starting { dither.transition(.opacity) } }
        .screenBackground()
    }

    private var setupForm: some View {
        GeometryReader { room in
            ScrollView {
                VStack(spacing: 0) {
                    Mascot(size: 76).padding(.bottom, 20).frame(height: focused ? 0 : nil, alignment: .top).opacity(focused ? 0 : 1)
                    setup.environment(\.tightSetup, focused)
                }
                .padding(.horizontal, Space.xl)
                .padding(.vertical, Space.s)
                .frame(maxWidth: 420)
                .frame(maxWidth: .infinity, minHeight: room.size.height)
                .animation(reduceMotion ? nil : .smooth(duration: 0.3), value: focused)
            }
            .scrollBounceBehavior(.basedOnSize)
            .scrollDismissesKeyboard(.interactively)
        }
    }

    private var dither: some View {
        Color.clear
            .ditherBackground(Dither.newSession(draft.provider.rawValue, dark: scheme == .dark), height: 470)
            .background {
                Color.clear.overlay(alignment: .bottom) {
                    DitherBackground(Dither.composerGlow(draft.provider.rawValue, dark: scheme == .dark)).frame(height: 300)
                }
                .ignoresSafeArea()
            }
    }

    private var sentPrompt: AnyView? {
        let paths = images.list.paths
        return draft.prompt.isEmpty && paths.isEmpty ? nil : sent(draft.prompt, paths)
    }

    private func editSetup() {
        guard let requestId, let creation else { return }
        draft = draft.resumed(after: creation)
        workspace.forget(creation: requestId)
        withAnimation(.easeOut(duration: 0.32)) { form.requestId = nil }
    }

    /// Opens the chat in this screen's place once it has the prompt to show, which the agent writes only once it's up; or
    /// sooner when it asks something or ends, and after a while whatever it shows.
    private func handOver(to agentId: String) async {
        guard let requestId else { return }
        Haptics.success()
        let chat = host.chat(agentId)
        chat.appear()
        self.chat = chat
        let deadline = ContinuousClock.now + .seconds(20)
        while !(chat.folded && (sentPrompt == nil || !chat.session.ids.isEmpty)), chat.requests.isEmpty, !chat.closed, .now < deadline {
            guard (try? await Task.sleep(for: .milliseconds(30))) != nil else { break }
        }
        if !form.followUp.isEmpty { chat.draft.text = form.followUp }
        guard !Task.isCancelled else { return }
        chat.opensOnPrompt = true
        chat.opensTyping = focused
        last = creation
        workspace.forget(creation: requestId)
        openURL(DeepLink.agent(mac: host.mac, agentId: agentId).url)
    }

    var hosts: [HostModel] { launchHosts.isEmpty ? [host] : launchHosts }

    /// A change made by hand, which the next new session starts with.
    func pick(_ change: (inout NewSessionDraft) -> Void) {
        change(&draft)
        keepSetup()
    }

    private func keepSetup() {
        guard let defaults else { return }
        var last = LastSetup(from: defaults)
        last.keep(draft, on: host.id, accessPicked: form.accessPicked, canMakeLocal: workspace.canManage)
        last.save(to: defaults)
    }

    func pick(host new: HostModel) {
        guard new !== host else { return }
        var name = project?.name
        if let defaults {
            var last = LastSetup(from: defaults)
            last.pick(machine: new.id)
            last.save(to: defaults)
            let there = new.workspace.ownProjects
            if !there.contains(where: { $0.name == name }), let path = last.project(on: new.id, in: there) {
                name = there.first { $0.path == path }?.name
            }
        }
        form.images = images.moved(to: new.files, macName: new.name)
        form.host = new
        providersError = nil
        draft.move(from: name, to: new.workspace.ownProjects, listed: new.workspace.models[draft.provider.rawValue] ?? [])
        form.wantedProject = draft.project.isEmpty ? name ?? "" : nil
        settlePlace()
        checked = false
        if draft.access == .full || !form.accessPicked {
            form.accessPicked = false
            draft.access = NewSessionDraft.defaultAccess()
        }
        if let providers { check(providers) }
    }

    /// Drops what this machine's agents don't offer.
    private func check(_ providers: AgentProviders) {
        if !form.accessPicked { draft.access = NewSessionDraft.defaultAccess(mac: providers.defaultAccess) }
        if !providers.providers.contains(where: { $0.id == draft.provider.rawValue && $0.available }),
           let first = providers.providers.first(where: \.available) {
            draft.pick(provider: ProviderId(rawValue: first.id))
        }
        keepSupported()
    }

    /// Waits for both the agents and their models: with one missing, it would drop a kept effort or setting the machine does offer.
    private func keepSupported() {
        let listed = workspace.models[draft.provider.rawValue]
        guard providers != nil, listed != nil || host.hello?.has(Caps.models) != true else { return }
        draft.keepSupported(info, listed: listed)
    }

    private func loadModels(_ workspace: WorkspaceStore, _ provider: ProviderId) async {
        try? await workspace.loadModels(provider: provider.rawValue)
        if workspace === self.workspace, provider == draft.provider { keepSupported() }
    }

    /// Off a place this machine doesn't offer.
    private func settlePlace() {
        guard existing == nil, !places.contains(where: { $0.place == draft.place }), let first = places.first else { return }
        draft.place = first.place
    }

    @ViewBuilder
    private var note: some View {
        // On a card, as Home's banners are: bare text over the dither is unreadable in dark.
        if let wait = Self.waiting(online: online, providers: providers != nil, failed: providersError != nil, mac: host.name) {
            Banner(wait, leading: .working)
        } else if let providersError {
            Banner(providersError, leading: .icon(.offline), actionTitle: "Try Again") { Task { await load() } }
        } else if let problem = problem ?? images.notice {
            Text(problem).font(Typography.footnote).foregroundStyle(Palette.red.color)
                .padding(.vertical, Space.s)
                .frame(maxWidth: .infinity, minHeight: 40, alignment: .leading)
                .padding(.horizontal, Space.m)
                .cardBackground()
        }
    }

    func attach(_ data: Data, _ name: String, _ thumbnail: Data?) {
        guard !starting else { return }
        images.attach(data, name: name, thumbnail: thumbnail)
    }

    func pickAccess(_ value: String) {
        if AccessPill.confirms(value, from: draft.access.rawValue) {
            Haptics.warning()
            confirmingFull = true
        } else {
            form.accessPicked = true
            pick { $0.access = Access(rawValue: value) }
        }
    }

    func startTapped() {
        if draft.confirmsStart(neverAsks: neverAsks) {
            Haptics.warning()
            confirmingStart = true
        } else {
            start()
        }
    }

    var startBlocked: Bool { requestId != nil || !online || providers == nil || problem != nil || images.blocksStart }

    private func load() async {
        let host = host, workspace = host.workspace
        providersError = nil
        do {
            let providers = try await workspace.loadProviders()
            guard host === self.host else { return }
            check(providers)
            checked = true
        } catch {
            guard host === self.host else { return }
            // Offline says so on its own line, and loads again once the Mac is back.
            if online && providers == nil { providersError = ErrorText.describe(error, mac: host.name) }
        }
        _ = try? await workspace.loadAccounts(provider: draft.provider.rawValue)
        if host === self.host { await loadBranches() }
    }

    func loadBranches() async {
        guard workspace.canManage, !draft.project.isEmpty else { return }
        _ = try? await workspace.loadBranches(tree: mainTree)
    }

    func start() {
        keepSetup()
        let id = WorkspaceStore.newRequestId()
        let plan = draft.plan(
            taken: taken, localId: Sidebar.newLocalId(), localName: workspace.nextLocalName(project: draft.project), neverAsks: neverAsks,
            images: images.list.paths)
        workspace.add(
            plan, requestId: id, title: Self.title(draft.prompt), place: Self.key(plan.spec.checkout, makesWorktree: plan.worktree != nil),
            draft: draft, images: images)
        focused = false
        composerExpanded = false
        rise = composerTop ?? 0
        withAnimation(.easeOut(duration: 0.32)) { form.requestId = id }
        workspace.runKept(id)
    }

    static func main(of project: Project?) -> String? {
        project.map { $0.worktrees.first(where: \.isMain)?.path ?? $0.path }
    }

    /// Why Start waits, when it waits on the Mac rather than on the draft.
    nonisolated static func waiting(online: Bool, providers: Bool, failed: Bool, mac: String) -> String? {
        if !online { return "\(mac) isn't connected. Start turns on when it's back." }
        if !providers && !failed { return "Loading agents from \(mac)…" }
        return nil
    }

    /// A start's row title: the prompt's first line.
    nonisolated static func title(_ prompt: String) -> String {
        prompt.split(whereSeparator: \.isNewline).first.map { $0.trimmingCharacters(in: .whitespaces) } ?? ""
    }

    /// The worktree or Local a plan starts in when it isn't a new worktree, as `.worktree` and `.local` routes key them.
    /// `makesWorktree`: a `worktree.create` runs first, and the checkout is only a stand-in until it has.
    nonisolated static func key(_ checkout: Checkout, makesWorktree: Bool) -> String? {
        switch checkout {
        case .worktree(let path, _): makesWorktree ? nil : path
        case .local(let id): id
        case .new: nil
        }
    }
}
