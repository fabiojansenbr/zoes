import DesignSystem
import Domain
import Stores
import SwiftUI
import Wire

/// `tree` is the checkout they read: the worktree, or a Local's project checkout.
@MainActor
struct TreeLinks: View {
    let host: HostModel
    let mac: String
    let project: String
    let tree: String
    let open: ((Route) -> Void)?

    var body: some View {
        let head = host.git.changes(tree).head
        let item = host.github.lists[project]?.first { $0.tree == tree }
        let pr = Self.pullRequest(item, gh: host.github.status?.state, problem: host.github.pullRequest(tree).problem, readsGitHub: host.hello?.has(Caps.gh) == true)
        HStack(alignment: .top, spacing: Space.s) {
            TileLink("Changes", icon: .commit, value: Route.changes(mac: mac, tree: tree), open: open) {
                if let totals = head?.totals, totals.files > 0 {
                    Text("\(Self.changes(totals.files) ?? "") · \(Text("+\(totals.added)").font(Typography.diffStat).foregroundColor(Palette.green.color)) \(Text("−\(totals.removed)").font(Typography.diffStat).foregroundColor(Palette.red.color))")
                } else {
                    Text(Self.changes(head?.totals.files) ?? " ")
                }
            }
            if let pr {
                TileLink(pr, icon: .prOpen, tint: item == nil ? nil : Palette.green, value: Route.pullRequest(mac: mac, tree: tree), open: open) {
                    if let item {
                        PrBadge(item: item)
                    } else {
                        Text(Self.unopened(head) ?? " ")
                    }
                }
            }
            TileLink("Files", icon: .folder, value: Route.files(mac: mac, tree: tree, dir: ""), open: open) {
                Text("Browse")
            }
        }
        // Every tile as tall as the tallest, so a two-line title doesn't leave its neighbours short.
        .fixedSize(horizontal: false, vertical: true)
        .onAppear { host.git.show(tree) }
        .onDisappear { host.git.hide(tree) }
        .task {
            guard host.hello?.has(Caps.gh) == true else { return }
            // Only the tree's own answer says it has no GitHub remote.
            await host.github.refresh(tree)
            try? await host.github.refreshList(project)
        }
    }

    /// "No changes", "1 file", "12 files"; nil before the status loads.
    nonisolated static func changes(_ files: Int?) -> String? {
        files.map { $0 == 0 ? "No changes" : $0 == 1 ? "1 file" : "\($0) files" }
    }

    nonisolated static func unopened(_ head: GitHead?) -> String? {
        guard let head, let base = head.base, head.ahead > 0 else { return nil }
        return head.upstream == nil ? "Not pushed yet" : "\(head.ahead) ahead of \(base)"
    }

    /// The pull request tile's title: "Create pull request" once gh can make one. Nil hides the tile, for a repository with
    /// no GitHub remote or a Mac that can't read GitHub.
    nonisolated static func pullRequest(_ item: PrItem?, gh: GhState?, problem: GhState?, readsGitHub: Bool) -> String? {
        if !readsGitHub || problem == .noRemote { return nil }
        return item == nil && gh == .ready ? "Create pull request" : "Pull request"
    }
}

@MainActor
private struct TileLink<Detail: View>: View {
    let title: String
    let icon: Icon
    var tint: Token?
    let value: Route
    let open: ((Route) -> Void)?
    @ViewBuilder let detail: Detail

    init(_ title: String, icon: Icon, tint: Token? = nil, value: Route, open: ((Route) -> Void)?, @ViewBuilder detail: () -> Detail) {
        self.title = title
        self.icon = icon
        self.tint = tint
        self.value = value
        self.open = open
        self.detail = detail()
    }

    var body: some View {
        Button { open?(value) } label: {
            VStack(alignment: .leading, spacing: 10) {
                icon.image(size: 18).font(.system(size: 16)).foregroundStyle((tint ?? Palette.text).color).frame(height: 20)
                VStack(alignment: .leading, spacing: 2) {
                    Text(title).font(.system(size: 15, weight: .semibold)).foregroundStyle(Palette.text.color).lineLimit(2)
                    detail.textStyle(.meta).foregroundStyle(Palette.text2.color).lineLimit(1).minimumScaleFactor(0.8)
                }
            }
            .padding(Space.m)
            .frame(maxWidth: .infinity, minHeight: 96, maxHeight: .infinity, alignment: .topLeading)
            .cardBackground()
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}
