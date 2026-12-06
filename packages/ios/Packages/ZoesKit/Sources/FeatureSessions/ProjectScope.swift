import DesignSystem
import Domain
import Stores
import SwiftUI

@MainActor
struct ProjectScope: View {
    let host: HostModel
    let mac: String
    let section: HomeList.Section
    let menu: [Choice]
    @Binding var making: Making?
    @Binding var action: RowAction?
    var swiped: Set<String> = []

    var body: some View {
        let mine = Set(section.trees.flatMap(\.sessions))
        let upNext = host.sessions.upNext.filter(mine.contains)
        let branches = Dictionary(section.trees.flatMap { t in t.sessions.map { ($0, t.sessionPlace) } }, uniquingKeysWith: { a, _ in a })
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 10) {
                VStack(alignment: .leading, spacing: 1) {
                    Text(section.name).font(.system(size: 17, weight: .semibold)).foregroundStyle(Palette.text.color).lineLimit(1)
                    Text(FileText.home(section.id)).font(.system(size: 13, design: .monospaced)).foregroundStyle(Palette.text2.color).lineLimit(1)
                        .truncationMode(.middle)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                if !menu.isEmpty { ChoiceMenu(icon: .more, label: "\(section.name) options") { ChoiceButtons(menu) } }
            }
            .padding(.leading, Space.xs)
            .padding(.bottom, 14)
            if !upNext.isEmpty {
                SectionHeader("Up next", count: "\(upNext.count)")
                SessionCard(host: host, mac: mac, ids: upNext, look: true, action: $action, swiped: swiped, meta: { [.branch(branches[$0.id] ?? "")] })
                    .padding(.bottom, Space.xl)
            }
            let creations = creations
            if !creations.isEmpty {
                GroupCard(creations, id: \.id, separatorInset: Space.m) { creation in
                    CreationRow(creation: creation.value, retry: { host.workspace.runKept(creation.id) }, dismiss: { host.workspace.forget(creation: creation.id) })
                        .padding(.horizontal, Space.m)
                        .onTapGesture { making = .progress(requestId: creation.id) }
                }
                .padding(.bottom, Space.xl)
            }
            SectionHeader("Worktrees and Locals", count: "\(section.trees.count)")
            GroupCard(Self.items(section.trees), id: \.id, separatorInset: Space.m) { item in
                switch item {
                case .tree(let tree):
                    PushRow(value: TreeRow.route(tree, mac: mac)) { TreeLine(host: host, tree: tree, checkout: checkout(tree)) }
                        .modifier(TreeActions(tree: tree, project: section.id, canManage: host.workspace.canManage, making: $making, action: $action, open: swiped.contains(tree.id)))
                case .session(let id):
                    if let session = host.sessions.session(id) {
                        PushRow(value: Route.chat(mac: mac, agentId: id)) { SessionRow(session: session, look: upNext.contains(id), nested: true) }
                            .modifier(SessionActions(host: host, session: session, action: $action, open: swiped.contains(id)))
                    }
                }
            }
        }
    }

    enum Item: Hashable, Identifiable {
        case tree(HomeList.Tree)
        case session(String)

        /// Stays the same when a status changes, so the row keeps its swipe state and git watch.
        var id: String {
            switch self {
            case .tree(let tree): "t:" + tree.id
            case .session(let id): "s:" + id
            }
        }
    }

    nonisolated static func items(_ trees: [HomeList.Tree]) -> [Item] {
        (trees.filter { $0.kind != .own } + trees.filter { $0.kind == .own }).flatMap { tree in [Item.tree(tree)] + tree.sessions.map(Item.session) }
    }

    private var creations: [(id: String, value: Creation)] {
        host.workspace.creations.filter { $0.value.project == section.id && !$0.value.done }.sorted { $0.key < $1.key }.map { ($0.key, $0.value) }
    }

    /// A Local's is its project's own checkout.
    private func checkout(_ tree: HomeList.Tree) -> String {
        guard tree.kind == .local else { return tree.id }
        return NewSessionView.main(of: host.workspace.project(section.id)) ?? section.id
    }
}

/// Its git is watched only while it's on screen.
@MainActor
struct TreeLine: View {
    let host: HostModel
    let tree: HomeList.Tree
    let checkout: String

    var body: some View {
        let totals = host.git.changes(checkout).head?.totals
        HStack(spacing: 10) {
            Image.named(TreeRow.symbol(tree.kind), size: 15).font(.system(size: 14)).foregroundStyle(Palette.text2.color).frame(width: 16)
            Text(TreeLine.name(tree)).font(.system(size: 13, weight: .medium, design: .monospaced)).foregroundStyle(Palette.text.color).lineLimit(1)
                .truncationMode(.middle).frame(maxWidth: .infinity, alignment: .leading)
            if let totals, totals.files > 0 {
                DiffStat(added: totals.added, removed: totals.removed)
            } else if tree.sessions.isEmpty {
                Text("no sessions").textStyle(.meta).foregroundStyle(Palette.text2.color)
            }
        }
        .padding(.horizontal, Space.m)
        .frame(minHeight: 50)
        .contentShape(Rectangle())
        .onAppear { host.git.show(checkout) }
        .onDisappear { host.git.hide(checkout) }
    }

    nonisolated static func name(_ tree: HomeList.Tree) -> String {
        guard let place = tree.place, place != tree.label else { return tree.label }
        return "\(tree.label) · \(place)"
    }
}
