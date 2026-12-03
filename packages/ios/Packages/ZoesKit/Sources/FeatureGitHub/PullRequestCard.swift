import ChatModel
import DesignSystem
import Domain
import Foundation
import Stores
import SwiftUI
import Wire

@MainActor
struct PullRequestCard: View {
    let store: GitHubStore
    let model: TreePullRequest
    let pr: PullRequest
    let mac: PrMac
    let cleanup: WorktreeCleanup?
    let deleteTree: (@MainActor () -> Void)?
    let fix: FixContext
    let newPr: NewPr
    let now: Int
    let checksOpen: Bool
    let descriptionOpen: Bool

    @State private var fixing: FixRequest?
    /// Delete after merging, once the reader has set it; until then the cleanup's default.
    @State private var deleteAfter: Bool?
    @State private var confirmingDelete = false
    @State private var choosing: Bool
    @State private var barHeight: CGFloat = 0
    @AppStorage private var method: MergeMethod

    init(
        store: GitHubStore, model: TreePullRequest, pr: PullRequest, mac: PrMac = PrMac(), cleanup: WorktreeCleanup? = nil,
        deleteTree: (@MainActor () -> Void)? = nil, fix: FixContext = FixContext(), newPr: NewPr = NewPr(), now: Int = Int(Date().timeIntervalSince1970),
        methodMenuOpen: Bool = false, checksOpen: Bool = false, descriptionOpen: Bool = false
    ) {
        self.store = store
        self.model = model
        self.pr = pr
        self.mac = mac
        self.cleanup = cleanup
        self.deleteTree = deleteTree
        self.fix = fix
        self.newPr = newPr
        self.now = now
        self.checksOpen = checksOpen
        self.descriptionOpen = descriptionOpen
        _choosing = State(initialValue: methodMenuOpen)
        _method = AppStorage(wrappedValue: .squash, "github.mergeMethod.\(PullRequestText.repo(pr.url) ?? "")")
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: Space.xl) {
                PrHeader(
                    pr: pr, branch: newPr.branch, target: fix.target, now: now, markReady: markReady, checksOpen: checksOpen,
                    descriptionOpen: descriptionOpen)
                if pr.state == "OPEN", pr.gate == .conflicts { ConflictCard(base: PullRequestText.baseBranch(pr.base), resolve: resolve, offline: mac.offline) }
                if pr.state == "OPEN" { callout }
                if pr.state == "OPEN" || !pr.threads.isEmpty {
                    CommentsRow(threads: pr.threads, route: .reviewThreads(mac: mac.id, tree: model.tree, chat: fix.opener))
                }
            }
            .padding(.horizontal, Space.l)
            .padding(.top, 6)
            .padding(.bottom, Space.xl)
        }
        .screenBackground()
        .refreshable { await store.recheck(model.tree) }
        .safeAreaInset(edge: .bottom, spacing: 0) { bar }
        .overlay { scrim }
        .overlay(alignment: .bottomTrailing) {
            if choosing {
                MergeMethodMenu(method: $method, open: $choosing)
                    .padding(.trailing, Space.l)
                    .padding(.bottom, barHeight + 6)
                    .transition(.opacity)
            }
        }
        .animation(.snappy(duration: 0.18), value: choosing)
        .errorAlert(model)
        .sendsFixes($fixing, store: store, tree: model.tree, context: fix)
        .confirmationDialog(deletable?.confirmTitle ?? "", isPresented: $confirmingDelete, titleVisibility: .visible) {
            Button("Delete Worktree", role: .destructive) { deleteTree?() }
        } message: {
            Text(deletable?.confirmMessage ?? "")
        }
    }

    @ViewBuilder
    private var scrim: some View {
        if choosing {
            Color(red: 24 / 255, green: 24 / 255, blue: 22 / 255).opacity(0.12)
                .ignoresSafeArea()
                .contentShape(Rectangle())
                .onTapGesture { choosing = false }
                .accessibilityHidden(true)
        }
    }

    @ViewBuilder
    private var bar: some View {
        Group {
            if pr.state == "OPEN" {
                MergeBar(
                    store: store, model: model, pr: pr, offline: mac.offline, cleanup: deletable, deleteAfter: deleteAfterBinding,
                    method: $method, choosing: $choosing, resolving: resolving
                ) {
                    if deleteAfter ?? deletable?.deletesByDefault ?? false { startDelete() }
                }
            } else if pr.state == "MERGED", let deletable, !model.kept {
                MergedTreeBar(cleanup: deletable, offline: mac.offline) {
                    model.kept = true
                } delete: {
                    startDelete()
                }
            }
        }
        .background(GeometryReader { Color.clear.preference(key: BarHeight.self, value: $0.size.height) })
        .onPreferenceChange(BarHeight.self) { barHeight = $0 }
    }

    private var deletable: WorktreeCleanup? {
        deleteTree == nil ? nil : cleanup
    }

    private var deleteAfterBinding: Binding<Bool> {
        Binding(get: { deleteAfter ?? deletable?.deletesByDefault ?? false }, set: { deleteAfter = $0 })
    }

    private func startDelete() {
        guard let deletable else { return }
        if deletable.asks { confirmingDelete = true } else { deleteTree?() }
    }

    private var markReady: (() -> Void)? {
        guard pr.draft, pr.state == "OPEN", !mac.offline, model.busy == nil else { return nil }
        return { Task { await store.markReady(model.tree) } }
    }

    private var resolving: String? {
        model.fixing?.conflict == true ? PullRequestText.resolving(fix.target.agent ?? "agent") : nil
    }

    private var resolve: ResolveAction? {
        guard fix.offered else { return nil }
        return ResolveAction(title: fix.target.title("Resolve with"), provider: fix.target.provider, progress: resolving) {
            fixing = FixRequest(prompt: FixPrompt.conflict(base: pr.base), conflict: true)
        }
    }

    @ViewBuilder
    private var callout: some View {
        let (checks, threads) = ThreadGroups.unsent(pr, fixing: model.fixing)
        if (model.fixing?.items ?? 0) == 0 && !(checks.isEmpty && threads.isEmpty) {
            FixCallout(
                checks: checks.count, comments: threads.count, send: fix.offered ? fix.target.title("Send all to") : nil,
                provider: fix.target.provider, canDrive: fix.canDrive, mac: mac
            ) {
                fixing = FixRequest(prompt: FixPrompt.fix(pr, checks: checks, threads: threads), threads: threads.map(\.id), checks: checks.map(\.name))
            }
        }
    }
}

private struct BarHeight: PreferenceKey {
    static let defaultValue: CGFloat = 0

    static func reduce(value: inout CGFloat, nextValue: () -> CGFloat) {
        value = max(value, nextValue())
    }
}

extension View {
    /// What went wrong acting on the PR, until dismissed.
    @MainActor
    func errorAlert(_ model: TreePullRequest) -> some View {
        alert("Pull request", isPresented: Binding(get: { model.error != nil }, set: { if !$0 { model.error = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(model.error ?? "")
        }
    }
}
