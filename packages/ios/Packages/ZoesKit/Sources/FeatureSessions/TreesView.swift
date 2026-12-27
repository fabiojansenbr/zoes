import DesignSystem
import Domain
import Stores
import SwiftUI

/// A project's worktrees and Locals, those without sessions too.
@MainActor
struct TreesView: View {
    let host: HostModel
    let mac: String
    let project: String
    let open: ((Route) -> Void)?
    @State private var action: RowAction?

    var body: some View {
        let trees = Self.ordered(host.homeList().sections.first { $0.id == project }?.trees ?? [])
        Group {
            if trees.isEmpty {
                EmptyState("No worktrees yet", figure: { Icon.worktree.image(size: 28).foregroundStyle(Palette.text3.color) },
                           detail: "Make one from the project's menu.")
                    .frame(maxHeight: .infinity)
            } else {
                List {
                    ForEach(trees) { tree in
                        RouteButton(route: TreeRow.route(tree, mac: mac), open: open) {
                            TreeLine(host: host, tree: tree, checkout: checkout(tree))
                        }
                        .flatRow(first: tree.id == trees.first?.id)
                        .modifier(TreeActions(
                            tree: tree, canManage: host.workspace.canManage,
                            newSession: { open?(.newSession(mac: mac, project: project, place: tree.id)) }, action: $action))
                    }
                }
                .flatList()
            }
        }
        .screenBackground()
        .navigationTitle("Worktrees and Locals")
        #if os(iOS)
            .navigationBarTitleDisplayMode(.inline)
        #endif
        .stale(host)
        .rowActions(host, $action)
    }

    /// The project's own checkout last.
    nonisolated static func ordered(_ trees: [HomeList.Tree]) -> [HomeList.Tree] {
        trees.filter { $0.kind != .own } + trees.filter { $0.kind == .own }
    }

    /// A Local's is its project's own checkout.
    private func checkout(_ tree: HomeList.Tree) -> String {
        guard tree.kind == .local else { return tree.id }
        return NewSessionView.main(of: host.workspace.project(project)) ?? project
    }
}

/// Its git is watched only while it's on screen.
@MainActor
struct TreeLine: View {
    let host: HostModel
    let tree: HomeList.Tree
    let checkout: String
    @Environment(\.staleSince) private var stale
    @ScaledMetric(relativeTo: .body) private var titleSize: CGFloat = 17
    @ScaledMetric(relativeTo: .subheadline) private var detailSize: CGFloat = 15

    var body: some View {
        let totals = host.git.changes(checkout).head?.totals
        HStack(spacing: FlatRow.gap) {
            tile
            VStack(alignment: .leading, spacing: 4) {
                Text(tree.label).font(.system(size: titleSize, weight: .semibold)).foregroundStyle(Palette.text.color)
                    .lineLimit(1).truncationMode(.middle)
                HStack(spacing: 5) {
                    Image.named(TreeRow.symbol(tree.kind), size: 14).foregroundStyle(Palette.text3.color).accessibilityHidden(true)
                    Text(Self.detail(tree)).lineLimit(1).truncationMode(.middle)
                }
                .font(.system(size: detailSize)).foregroundStyle(Palette.text2.color)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if let totals, totals.added + totals.removed > 0 { DiffStat(added: totals.added, removed: totals.removed) }
        }
        .padding(.horizontal, FlatRow.margin)
        .padding(.vertical, Space.m)
        .opacity(stale == nil ? 1 : 0.55)
        .accessibilityElement(children: .combine)
        .onAppear { host.git.show(checkout) }
        .onDisappear { host.git.hide(checkout) }
    }

    @ViewBuilder
    private var tile: some View {
        let agents = Self.agents(tree.sessions.compactMap { host.sessions.session($0)?.summary }.map { ($0.provider, $0.updatedAt) })
        if let latest = agents.first {
            AgentTile(latest, size: FlatRow.tile)
                .overlay(alignment: .bottomTrailing) {
                    if agents.count > 1 {
                        AgentTile(agents[1], size: 20)
                            .padding(2)
                            .background(Palette.bg.color, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                            .offset(x: 6, y: 6)
                    }
                }
        } else {
            Image.named(TreeRow.symbol(tree.kind), size: 20).foregroundStyle(Palette.text3.color)
                .frame(width: FlatRow.tile, height: FlatRow.tile)
                .overlay { RoundedRectangle(cornerRadius: Radius.agentTile(FlatRow.tile), style: .continuous).strokeBorder(Palette.line.color, lineWidth: 1) }
                .accessibilityHidden(true)
        }
    }

    /// The agents that ran in a tree, the last to move first.
    nonisolated static func agents(_ sessions: [(provider: String, updatedAt: Int)]) -> [String] {
        sessions.sorted { $0.updatedAt > $1.updatedAt }.reduce(into: []) { if !$0.contains($1.provider) { $0.append($1.provider) } }
    }

    /// Its branch where the title doesn't already say it, else what it is.
    nonisolated static func detail(_ tree: HomeList.Tree) -> String {
        let place = tree.branch ?? tree.place
        let name = place.flatMap { $0 == tree.label ? nil : $0 } ?? (tree.kind == .worktree ? "Worktree" : "Local")
        return tree.sessions.isEmpty ? "\(name) · No sessions" : name
    }
}
