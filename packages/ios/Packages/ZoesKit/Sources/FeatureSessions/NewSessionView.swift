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

@MainActor
struct NewSessionView: View {
    let host: HostModel
    let mac: String
    let preview: NewSessionPreview
    @State var confirmingFull = false
    @State var confirmingStart = false
    @State var draft: NewSessionDraft
    @State var images: LaunchImages
    @State var requestId: String?
    @State var worktreeOptions = false
    @State var providersError: String?
    @State var open: NewSessionOpen?
    @State var modelTail: CGFloat = 140
    @State var agentTail: CGFloat = 49
    @State var composerTop: CGFloat?
    @State var placeRowTop: CGFloat?
    @FocusState var focused: Bool
    @Environment(\.dismiss) private var dismiss
    @Environment(\.projectFace) var face
    @Environment(\.colorScheme) private var scheme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    init(
        host: HostModel, mac: String, project: StartProject, place: NewSessionDraft.Place?, prompt: String = "", images: LaunchImages? = nil,
        preview: NewSessionPreview = NewSessionPreview()
    ) {
        self.host = host
        self.mac = mac
        self.preview = preview
        var draft = NewSessionDraft(project: project.path(in: host.workspace), place: place ?? .newWorktree)
        draft.seed = Int.random(in: 0..<1_000_000)
        draft.prompt = prompt
        if let provider = preview.provider { draft.provider = provider }
        (draft.model, draft.effort) = (preview.model, preview.effort)
        _draft = State(initialValue: draft)
        _images = State(initialValue: images ?? LaunchImages(files: host.files, macName: host.name))
        _open = State(initialValue: preview.open)
    }

    var workspace: WorkspaceStore { host.workspace }
    var project: Project? { workspace.project(draft.project) }
    var mainTree: String { Self.main(of: project) ?? draft.project }
    var providers: AgentProviders? { workspace.providers }
    var info: ProviderInfo? { providers?.info(draft.provider.rawValue) }
    var neverAsks: Bool { info?.neverAsks == true }
    var branches: BranchList? { preview.branches ?? workspace.branches[mainTree] }
    var taken: Set<String> { Places.taken(project: project, branches: branches) }
    var canSpawn: Bool { host.hello?.scopes?.contains(.spawn) ?? true }
    var problem: String? {
        canSpawn ? draft.problem(taken: taken) : "Your machine doesn't let this phone start sessions"
    }
    var places: [Places.Option] { Places.options(canManage: workspace.canManage, canSpawn: canSpawn) }
    var existing: Places.Option? {
        project.flatMap { Places.existing(draft.place, project: $0, locals: workspace.locals, names: workspace.names) }
    }
    var online: Bool { host.link == .online }
    var accounts: [Account] {
        (preview.accounts ?? workspace.accounts[draft.provider.rawValue] ?? []).filter(\.signedIn)
    }

    var body: some View {
        Group {
            if let requestId {
                LaunchProgress(host: host, mac: mac, requestId: requestId)
            } else {
                compose
            }
        }
        .hidesNavigationBar()
        .sheet(isPresented: $worktreeOptions) {
            NavigationStack {
                WorktreeSheet(
                    project: project?.name, draft: $draft, branches: branches, branchError: workspace.branchErrors[mainTree],
                    retryBranches: { Task { await loadBranches() } }, canChooseSource: workspace.canManage, taken: taken,
                    setup: nil, actionTitle: "Done", cancel: { worktreeOptions = false }, action: { worktreeOptions = false })
            }
            .presentationDetents([.height(470), .large])
        }
        .task { await load() }
        .onChange(of: online) { _, online in
            if online && providers == nil {
                Task { await load() }
            } else if online && workspace.branchErrors[mainTree] != nil {
                Task { await loadBranches() }
            }
        }
        .onAppear { focused = open == nil && preview.focuses }
        .onChange(of: draft.provider) { _, provider in Task { try? await workspace.loadAccounts(provider: provider.rawValue) } }
        .onChange(of: draft.project) { _, _ in Task { await loadBranches() } }
        .animation(reduceMotion ? nil : .spring(duration: 0.28, bounce: 0.12), value: open)
    }

    // MARK: Compose

    static let screenSpace = "screen"

    private var compose: some View {
        ZStack {
            if open != nil { Color.clear.contentShape(Rectangle()).onTapGesture { open = nil } }
            VStack(alignment: .leading, spacing: 0) {
                Button("Cancel") { dismiss() }
                    .buttonStyle(.plain)
                    .font(.system(size: 17))
                    .foregroundStyle(Palette.text.color)
                    .frame(minWidth: HitTarget.minimum, minHeight: HitTarget.minimum, alignment: .leading)
                    .padding(EdgeInsets(top: 6, leading: Space.l, bottom: 0, trailing: Space.l))
                    .frame(height: 52)
                ViewThatFits(in: .vertical) {
                    headline
                    Color.clear
                }
                .frame(maxHeight: .infinity, alignment: .top)
                VStack(spacing: Space.m) {
                    note
                    composer
                    placeRow
                }
                .padding(.horizontal, Space.l)
                .padding(.bottom, Space.s)
                .frame(maxWidth: 744)
                .frame(maxWidth: .infinity)
            }
        }
        .coordinateSpace(.named(Self.screenSpace))
        .ditherBackground(Dither.newSession(draft.provider.rawValue, dark: scheme == .dark), height: 470)
        .background {
            Color.clear.overlay(alignment: .bottom) {
                DitherBackground(Dither.composerGlow(draft.provider.rawValue, dark: scheme == .dark)).frame(height: 300)
            }
            .ignoresSafeArea()
        }
        .screenBackground()
    }

    private var headline: some View {
        VStack(alignment: .leading, spacing: Space.s) {
            Text("What should we build next?")
                .font(.system(size: 30, weight: .bold))
                .foregroundStyle(Palette.text.color)
                .frame(maxWidth: 280, alignment: .leading)
            HStack(spacing: 6) {
                if let project {
                    ProjectIcon(face(project.name), size: 16).accessibilityHidden(true)
                    Text(project.name)
                    Text("·").foregroundStyle(Palette.text3.color)
                    Text(ProjectPath.short(project.path)).font(.system(size: 12, design: .monospaced)).lineLimit(1).truncationMode(.middle)
                } else {
                    Icon.folder.image(size: 14).foregroundStyle(Palette.text3.color)
                    Text("No project")
                }
            }
            .font(Typography.meta)
            .foregroundStyle(Palette.text2.color)
        }
        .padding(.top, 28)
        .padding(.horizontal, Space.l)
        .frame(maxWidth: .infinity, alignment: .leading)
        .allowsHitTesting(false)
    }

    @ViewBuilder
    private var note: some View {
        // On a card, as Home's banners are: bare text over the dither is unreadable in dark.
        if let wait = Self.waiting(online: online, providers: providers != nil, failed: providersError != nil, mac: host.name) {
            Banner(wait, leading: .working)
        } else if let providersError {
            Banner(providersError, leading: .icon(.offline), actionTitle: "Try Again") { Task { await load() } }
        } else if let problem = (preview.noProject ? nil : problem) ?? images.notice {
            Text(problem).font(Typography.footnote).foregroundStyle(Palette.red.color)
                .padding(.vertical, Space.s)
                .frame(maxWidth: .infinity, minHeight: 40, alignment: .leading)
                .padding(.horizontal, Space.m)
                .cardBackground()
        }
    }


    func toggle(_ menu: NewSessionOpen) {
        focused = false
        open = open == menu ? nil : menu
    }

    func attach(_ data: Data, _ name: String, _ thumbnail: Data?) {
        images.attach(data, name: name, thumbnail: thumbnail)
    }

    func pickAccess(_ value: String) {
        open = nil
        if AccessPill.confirms(value, from: draft.access.rawValue) {
            Haptics.warning()
            confirmingFull = true
        } else {
            draft.access = Access(rawValue: value)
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

    var startBlocked: Bool { requestId != nil || !online || providers == nil || (problem != nil && !preview.noProject) || images.blocksStart }

    private func load() async {
        providersError = nil
        do {
            let providers = try await workspace.loadProviders()
            draft.access = NewSessionDraft.defaultAccess(mac: providers.defaultAccess)
            if !providers.providers.contains(where: { $0.id == draft.provider.rawValue && $0.available }),
               let first = providers.providers.first(where: \.available) {
                draft.pick(provider: ProviderId(rawValue: first.id))
            }
        } catch {
            // Offline says so on its own line, and loads again once the Mac is back.
            if online && providers == nil { providersError = ErrorText.describe(error, mac: host.name) }
        }
        _ = try? await workspace.loadAccounts(provider: draft.provider.rawValue)
        await loadBranches()
    }

    func loadBranches() async {
        guard workspace.canManage, !draft.project.isEmpty else { return }
        _ = try? await workspace.loadBranches(tree: mainTree)
    }

    func start() {
        let id = WorkspaceStore.newRequestId()
        let plan = draft.plan(
            taken: taken, localId: Sidebar.newLocalId(), localName: workspace.nextLocalName(project: draft.project), neverAsks: neverAsks,
            images: images.list.paths)
        workspace.add(plan, requestId: id, title: Self.title(draft.prompt), place: Self.key(plan.spec.checkout, makesWorktree: plan.worktree != nil))
        requestId = id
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
