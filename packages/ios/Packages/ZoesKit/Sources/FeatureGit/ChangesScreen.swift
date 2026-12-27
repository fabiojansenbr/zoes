import DesignSystem
import DiffModel
import Domain
import Stores
import SwiftUI
import Wire

/// The files are a lazy stack of fixed-height rows rather than a `List`, which rediffs every row on each status read
/// (~300 ms a refresh at 1500 files on the Mac). Lines are made once per read, view and fold, and each row reads only its
/// own selection and swipe state.
@MainActor
struct ChangesScreen: View {
    let host: HostModel
    let mac: String
    let tree: String
    /// The agent whose chat opened Changes, which takes quotes from its diffs.
    let chat: String?
    let open: ((Route) -> Void)?
    @AppStorage private var asTree: Bool
    /// The branch this worktree's Compare is against; nil is its base.
    @AppStorage private var picked: String?
    @State private var comparing = false
    @State private var choosing = false
    @State private var draft: CommitDraft
    @State private var folded: Set<String> = []
    @State private var swiped: SwipeOpen
    @State private var selection: ChangeSelection
    @State private var lines = ChangeLines()
    @State private var filter = ""
    @State private var finding = false
    @State private var collapsed = false
    @State private var discarding: [String]?
    @Environment(\.colorScheme) private var scheme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    init(
        host: HostModel, mac: String, tree: String, chat: String? = nil, open: ((Route) -> Void)? = nil, held: [String: HorizontalEdge] = [:],
        message: String = "", selected: Set<String>? = nil, defaults: UserDefaults = .standard
    ) {
        self.host = host
        self.mac = mac
        self.tree = tree
        self.chat = chat
        self.open = open
        _picked = AppStorage("git.compare.\(tree)")
        _asTree = AppStorage(wrappedValue: false, "git.changes.tree", store: defaults)
        _swiped = State(initialValue: SwipeOpen(held: held))
        _selection = State(initialValue: ChangeSelection(selected))
        let draft = CommitDraft()
        draft.message = message
        _draft = State(initialValue: draft)
    }

    var body: some View {
        let _ = BodyCount.hit("ChangesScreen")
        let store = host.git
        let changes = store.changes(tree)
        let offline = host.link != .online
        let against = host.hello?.has(Caps.compare) == true ? picked ?? changes.head?.base : nil
        Group {
            if changes.head == nil, !changes.loading, offline || changes.error != nil {
                EmptyPane(
                    offline ? "Can't reach \(host.name)" : "Couldn't read the changes", systemImage: offline ? "wifi.slash" : "exclamationmark.triangle",
                    detail: offline ? nil : changes.error
                ) {
                    changes.error = nil
                    Task { await store.refresh(tree) }
                }
            } else if comparing, let against {
                CompareList(host: host, tree: tree, against: against, collapsed: $collapsed) { if picked != nil { picked = nil } }
            } else {
                uncommitted(changes, writable: !offline)
            }
        }
        .background(alignment: .top) {
            DitherBackground(.home(dark: scheme == .dark)).frame(height: 330).opacity(scheme == .dark ? 0.45 : 0.6).ignoresSafeArea(edges: .top)
        }
        .screenBackground()
        .safeAreaInset(edge: .top, spacing: 0) {
            VStack(spacing: 0) {
                if changes.head != nil {
                    TimelineView(.explicit(host.reachabilityMarks)) { _ in
                        if let asOf = host.staleAsOf(at: .now) { StaleStrip(mac: host.name, asOf: asOf) }
                    }
                }
                if finding, !comparing { FilterField(prompt: "Filter files", text: $filter) }
            }
        }
        .toolbar {
            ToolbarItem(placement: .principal) {
                Text(title(against)).font(Typography.headline).foregroundStyle(Palette.text.color).lineLimit(1)
                    .opacity(collapsed || changes.head == nil ? 1 : 0)
                    .animation(.easeOut(duration: 0.2), value: collapsed)
                    .accessibilityHidden(!collapsed)
            }
            if changes.head != nil {
                ToolbarItemGroup(placement: .primaryAction) {
                    Group {
                        if !comparing, !changes.files.isEmpty {
                            Button(finding ? "Stop filtering" : "Filter files", systemImage: (finding ? Icon.close : .search).systemName) {
                                finding.toggle()
                                if !finding { filter = "" }
                            }
                        }
                        Menu { options(against: against) } label: { Label("Options", systemImage: Icon.more.systemName) }
                    }
                    .tint(Palette.text.color)
                }
            }
        }
        .navigationTitle("Changes")
        #if os(iOS)
            .navigationBarTitleDisplayMode(.inline)
        #endif
        .safeAreaInset(edge: .bottom, spacing: 0) {
            if !comparing, changes.head != nil {
                if selection.selecting {
                    SelectionBar(selection: selection, writable: !offline, done: toggleSelecting, stage: { stage($0, staged: $1) }, discard: { discarding = $0 })
                } else {
                    CommitComposer(store: store, changes: changes, draft: draft)
                        .disabled(offline)
                }
            }
        }
        .navigationDestination(for: CompareFileRoute.self) { r in
            DiffScreen(host: host, tree: r.tree, path: r.path, at: .base(rev: r.against), files: .compare(against: r.against), chat: chat, open: open)
        }
        .sheet(isPresented: $choosing) {
            ComparePicker(host: host, tree: tree, base: changes.head?.base, picked: $picked)
        }
        .confirmationDialog(
            discardTitle, isPresented: Binding(get: { discarding != nil }, set: { if !$0 { discarding = nil } }), titleVisibility: .visible
        ) {
            Button("Discard", role: .destructive) {
                guard let paths = discarding else { return }
                selection.ids = []
                Haptics.warning()
                Task { await store.discard(tree, paths: paths) }
            }
        } message: {
            Text(GitText.discardFacts(discarding ?? [], files: changes.files))
        }
        .onChange(of: comparing) { collapsed = false }
        .onChange(of: picked) { if picked != nil { comparing = true } }
        .onAppear { store.show(tree) }
        .onDisappear { store.hide(tree) }
    }

    private func title(_ against: String?) -> String {
        comparing ? against.map { "vs \($0)" } ?? "Changes" : "Changes"
    }

    @ViewBuilder
    private func options(against: String?) -> some View {
        if !comparing {
            Section {
                MenuChoice("Show as Tree", icon: Image(systemName: Icon.tree.systemName), picked: asTree) { asTree.toggle() }
                Button("Select Files", systemImage: "checkmark.circle", action: toggleSelecting)
            }
        }
        if let against {
            Section {
                if comparing {
                    Button("Uncommitted Changes", systemImage: "plusminus") { comparing = false }
                } else {
                    Button("Compare with \(against)", systemImage: Icon.compare.systemName) { comparing = true }
                }
                Button("Compare with…", systemImage: "arrow.triangle.branch") { choosing = true }
                if picked != nil { Button("Compare with the Base", systemImage: Icon.discard.systemName) { picked = nil } }
            }
        }
        if let open {
            Section { Button("History", systemImage: Icon.history.systemName) { open(.history(mac: mac, tree: tree)) } }
        }
    }

    private func uncommitted(_ changes: TreeChanges, writable: Bool) -> some View {
        let store = host.git
        let lines = lines.lines(changes, tree: asTree, folded: folded, filter: filter)
        let actions = ChangeActions(
            fold: { ChangeTree.toggleFold(&folded, $0) }, stage: { stage($0, staged: $1) }, stageAll: { stageAll($0) }, discard: { discarding = $0 })
        let busy = changes.busy != nil || changes.bulk != nil || !writable
        let filtering = !filter.trimmingCharacters(in: .whitespaces).isEmpty
        return ScrollView {
            LazyVStack(spacing: 0) {
                if let head = changes.head {
                    ChangesTitle(title: "Changes", files: head.totals.files, added: head.totals.added, removed: head.totals.removed)
                    BranchBar(store: store, changes: changes, head: head, mac: mac).disabled(!writable)
                        .padding(.horizontal, Space.l).padding(.top, Space.m)
                } else if changes.loading {
                    HStack { ProgressView(); Text("Reading changes…").foregroundStyle(Palette.text3.color) }.padding(.top, Space.xl)
                }
                if let error = changes.error {
                    ErrorRow(message: error) { changes.error = nil }.padding(.horizontal, Space.l).padding(.top, Space.l)
                }
                if changes.head != nil, lines.isEmpty {
                    if changes.files.isEmpty {
                        EmptyState("No changes", detail: "Edits in this worktree show up here.").padding(.top, 70)
                    } else {
                        EmptyState("No matching files", detail: "Try a file or folder name.").padding(.top, 70)
                    }
                }
                ForEach(lines, id: \.slot) { line in
                    let header = line.header
                    ChangeLineView(
                        line: line, mac: mac, tree: tree, chat: chat, inTree: asTree, folded: header.map { folded.contains($0.section.rawValue) } ?? false,
                        stageAll: filtering ? nil : header.map { GitText.stageAll($0.section, bulk: changes.bulk) },
                        count: header.map { filtering ? $0.paths.count : changes.count($0.section) } ?? 0,
                        writable: writable, busy: busy, selecting: selection.selecting, selection: selection, swiped: swiped, actions: actions
                    )
                    .equatable()
                    // Else a row sliding to the other section comes apart, each piece on its own way.
                    .geometryGroup()
                }
                if changes.nextCursor != nil {
                    ProgressView().frame(maxWidth: .infinity).padding(.vertical, Space.l)
                        .onAppear { Task { await store.loadMore(tree) } }
                }
            }
            .padding(.bottom, Space.xl)
        }
        .scrollDismissesKeyboard(.interactively)
        .collapsesTitle($collapsed)
        .refreshable { await store.refresh(tree) }
        .closesSwipe(swiped)
    }

    private func toggleSelecting() {
        swiped.close()
        selection.selecting.toggle()
        if !selection.selecting { selection.ids = [] }
    }

    private var discardTitle: String {
        let n = discarding?.count ?? 0
        return n == 1 ? "Discard changes to \(GitText.split(discarding![0]).name)?" : "Discard changes to \(n) files?"
    }

    private func stage(_ paths: [String], staged: Bool) {
        guard !paths.isEmpty else { return }
        Haptics.tap()
        selection.ids = []
        // Ahead of the write, which would flip them a turn later, outside the animation.
        let slides = !reduceMotion && paths.count <= 20
        withAnimation(slides ? .timingCurve(0.32, 0.72, 0, 1, duration: 0.34) : nil) { host.git.changes(tree).flip(paths, staged: staged) }
        Task { await host.git.stage(tree, paths: paths, staged: staged) }
    }

    private func stageAll(_ section: ChangeSection) {
        Haptics.tap()
        Task { await host.git.stageAll(tree, section: section) }
    }
}

extension ChangeLine {
    fileprivate var header: (section: ChangeSection, paths: [String])? {
        if case .header(let s, let paths) = row { (s, paths) } else { nil }
    }
}
