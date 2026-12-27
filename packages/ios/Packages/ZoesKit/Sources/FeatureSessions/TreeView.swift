import DesignSystem
import Domain
import Stores
import SwiftUI
import Wire

/// One worktree's or Local's Changes, Files and pull request, then its sessions, with what can be done to it. `key` is
/// the worktree's path or the Local's id.
@MainActor
struct TreeView: View {
    let host: HostModel
    let mac: String
    let key: String
    var open: ((Route) -> Void)?
    var leave: ((String) -> Void)?
    @AppStorage("sessions.sort") private var sort = Sidebar.SessionSort.newest
    @State private var action: RowAction?
    var bar: ((HomeList.Section, HomeList.Tree) -> AnyView)?
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        let built = host.homeList(sort: sort, open: key)
        let found = built.sections.lazy.compactMap { s in s.trees.first { $0.id == key }.map { (s, $0) } }.first
        Group {
            if let (section, tree) = found {
                let creations = host.workspace.creations.filter { !$0.value.done && $0.value.place == key }.sorted { $0.key < $1.key }.map { Starting(id: $0.key, creation: $0.value) }
                List {
                    VStack(alignment: .leading, spacing: 0) {
                        if let bar { bar(section, tree) }
                        TreeHeader(section: section, tree: tree, head: host.git.changes(checkout(tree, project: section.id)).head)
                            .padding(.top, Space.s)
                            .padding(.bottom, Space.l)
                        TreeLinks(host: host, mac: mac, project: section.id, tree: checkout(tree, project: section.id), open: open)
                    }
                    .padding(.horizontal, Space.l)
                    .bareRow()
                    FlatHeader("Sessions", count: tree.sessions.count)
                    ForEach(creations) { item in
                        CreationRow(host: host, item: item)
                            .onTapGesture { open?(.starting(mac: mac, requestId: item.id)) }
                            .flatRow(first: item.id == creations.first?.id)
                    }
                    if tree.sessions.isEmpty && creations.isEmpty {
                        Text("No sessions here yet.").textStyle(.body).foregroundStyle(Palette.text2.color)
                            .padding(.horizontal, FlatRow.margin).padding(.vertical, Space.m)
                            .bareRow()
                    }
                    ForEach(tree.sessions, id: \.self) { id in
                        if let session = host.sessions.session(id) {
                            SessionListRow(host: host, session: session, route: .chat(mac: mac, agentId: id), first: creations.isEmpty && id == tree.sessions.first,
                                           open: open, action: $action, line: Self.line)
                        }
                    }
                }
                .flatList()
                .screenBackground()
                .navigationTitle(tree.label)
                .toolbar {
                    NoBarTitle()
                    let manage = TreeActions.manage(tree, canManage: host.workspace.canManage, action: $action)
                    if !manage.isEmpty {
                        ToolbarItem(placement: .primaryAction) {
                            Menu { ChoiceButtons(manage) } label: { Label("More", systemImage: Icon.more.systemName) }
                        }
                    }
                    #if os(iOS) && compiler(>=6.2)
                        if #available(iOS 26, *) { ToolbarSpacer(.fixed, placement: .primaryAction) }
                    #endif
                    ToolbarItem(placement: .primaryAction) { newSession(section, tree) }
                }
                #if os(iOS)
                    .navigationBarTitleDisplayMode(.inline)
                #endif
            } else {
                EmptyState("It's gone", figure: { Icon.folder.image(size: 28).font(.system(size: 26)).foregroundStyle(Palette.text3.color) },
                           detail: "This worktree or Local is no longer on the machine.")
                    .frame(maxHeight: .infinity)
                    .screenBackground()
            }
        }
        .stale(host)
        /* Back to the list first: the tree is gone from it at once, and the list says how the delete went. On iPad this
           screen is the column's root, which only the navigator can leave. */
        .rowActions(host, $action, deleting: { if let leave { leave(key) } else { dismiss() } })
    }

    static func line(_ session: SessionModel) -> SessionLine {
        let s = session.summary
        let state = SessionText.state(s, session.status, requests: session.requests) ?? SessionText.detail(s, session.status).map { .text($0) }
        return SessionLine(pinned: s.pinned == true, parts: [state].compactMap(\.self))
    }

    private func newSession(_ section: HomeList.Section, _ tree: HomeList.Tree) -> some View {
        Button { open?(.newSession(mac: mac, project: section.id, place: tree.id)) } label: {
            Label("New Session", systemImage: Icon.plus.systemName)
        }
    }

    /// The folder its git and files are read in: a Local's is its project's own checkout.
    private func checkout(_ tree: HomeList.Tree, project: String) -> String {
        guard tree.kind == .local else { return tree.id }
        return NewSessionView.main(of: host.workspace.project(project)) ?? project
    }
}

@MainActor
struct TreeHeader: View {
    let section: HomeList.Section
    let tree: HomeList.Tree
    let head: GitHead?

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 6) {
                ProjectInitial(section.name)
                Text(section.name)
            }
            .textStyle(.meta)
            .foregroundStyle(Palette.text2.color)
            .padding(.bottom, 6)
            let mono = Font.system(size: 18, weight: .semibold, design: .monospaced)
            Group {
                if let base = head?.base, let branch = tree.branch {
                    Text("\(Text(branch).font(mono)) \(Text("from").font(.system(size: 20, weight: .medium)).foregroundColor(Palette.text2.color)) \(Text(base).font(mono))")
                } else {
                    Text(tree.branch ?? tree.label).font(tree.branch == nil ? .system(size: 20, weight: .semibold) : mono)
                }
            }
            .foregroundStyle(Palette.text.color)
            .lineLimit(2)
            if let head, head.base != nil {
                Text("\(head.ahead) ahead").textStyle(.meta).foregroundStyle(Palette.text2.color).padding(.top, Space.xs)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(section.name), \(Self.branchLine(branch: tree.branch, head: head) ?? tree.label)")
    }

    /// "fix/ws-reconnect from main · 3 ahead".
    nonisolated static func branchLine(branch: String?, head: GitHead?) -> String? {
        guard let branch else { return nil }
        guard let base = head?.base else { return branch }
        return "\(branch) from \(base) · \(head?.ahead ?? 0) ahead"
    }
}
