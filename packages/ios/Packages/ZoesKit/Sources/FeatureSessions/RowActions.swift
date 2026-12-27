import DesignSystem
import Domain
import Stores
import SwiftUI

/// A rename, delete or close a row asked for, waiting on the user's word, or a new Local, which needs none.
enum RowAction: Identifiable, Hashable {
    case rename(HomeList.Tree)
    case delete(HomeList.Tree)
    /// Deleting the worktree's branch was refused: `removal.unpushed` commits on it are nowhere else.
    case forceDelete(machine: String, Removal)
    case close(machine: String, sessionId: String, title: String)
    case newLocal(project: String)

    var id: String {
        switch self {
        case .rename(let t): "rename:" + t.id
        case .delete(let t): "delete:" + t.id
        case .forceDelete(let machine, let r): "force:\(machine):\(r.id)"
        case .close(let machine, let id, _): "close:\(machine):\(id)"
        case .newLocal(let project): "local:" + project
        }
    }

    var confirms: Bool {
        switch self {
        case .delete, .forceDelete, .close: true
        case .rename, .newLocal: false
        }
    }
}

/// The asks behind row menus and swipes: a name for a rename, a confirm before deleting or closing, and what went wrong.
/// While its list is on screen it also says what happened out of sight: a worktree or Local being deleted, or failing
/// to be, and a session that started after its sheet was hidden. `deleting` runs before a delete goes out, so a screen
/// of the tree being deleted can leave first.
@MainActor
struct RowActions: ViewModifier {
    let host: HostModel
    @Binding var action: RowAction?
    var machines: [HostModel]?
    var deleting: (() -> Void)?
    @State private var name = ""
    @State private var failure: String?
    @State private var toast: Toast?
    @State private var visible = false
    @Environment(\.openURL) private var openURL

    private var hosts: [HostModel] { machines ?? [host] }

    func body(content: Content) -> some View {
        content
            .alert("Rename", isPresented: shown { if case .rename = $0 { true } else { false } }, presenting: action) { action in
                TextField("Name", text: $name)
                Button("Cancel", role: .cancel) {}
                Button("Rename") { if case .rename(let tree) = action { rename(tree) } }
            }
            .confirmationDialog(title, isPresented: shown(\.confirms), titleVisibility: .visible, presenting: action) { action in
                switch action {
                case .delete(let tree) where tree.kind == .worktree:
                    Button("Delete Worktree", role: .destructive) { delete(tree, branch: false) }
                    if let branch = tree.branch { Button("Delete Worktree and \(branch)", role: .destructive) { delete(tree, branch: true) } }
                case .delete(let tree):
                    Button("Delete \(tree.label)", role: .destructive) { delete(tree, branch: false) }
                case .forceDelete(let machine, let removal):
                    Button("Delete Anyway", role: .destructive) {
                        guard let owner = hosts.first(where: { $0.id == machine }) else { return }
                        var forced = removal
                        forced.force = true
                        remove(forced, on: owner)
                    }
                case .close(let machine, let id, _):
                    Button("Close Session", role: .destructive) {
                        guard let owner = hosts.first(where: { $0.id == machine }) else { return }
                        run(on: owner) { try await owner.sessions.close(id) }
                    }
                case .rename, .newLocal:
                    EmptyView()
                }
            } message: { action in
                switch action {
                case .delete(let tree) where tree.kind == .worktree: Text("Its terminals close and its folder is removed.")
                case .delete: Text("Its terminals close. The project's files stay.")
                case .forceDelete(_, let removal): Text(Self.lostMessage(removal.unpushed ?? 0))
                case .close: Text("The agent and its terminal end.")
                case .rename, .newLocal: EmptyView()
                }
            }
            .alert("Something went wrong", isPresented: Binding(get: { failure != nil }, set: { if !$0 { failure = nil } })) {
                Button("OK", role: .cancel) {}
            } message: {
                Text(failure ?? "")
            }
            .toast($toast)
            .onAppear {
                visible = true
                notice()
            }
            .onDisappear { visible = false }
            .onChange(of: hosts.map(\.workspace.removals)) { notice() }
            .onChange(of: hosts.map(\.workspace.creations)) { notice() }
            .onChange(of: toast?.id) { _, id in if id == nil { notice() } }
            .onChange(of: action) { _, new in
                switch new {
                case nil: notice()
                case .rename(let tree)?:
                    name = tree.label
                case .newLocal(let project)?:
                    action = nil
                    run { try await host.workspace.createLocal(project: project) }
                default:
                    break
                }
            }
    }

    private var title: String {
        switch action {
        case .delete(let tree)?: "Delete \(tree.label)?"
        case .forceDelete(_, let removal)?: Self.lostTitle(removal.unpushed ?? 0, branch: removal.branch ?? removal.label)
        case .close(_, _, let title)?: "Close \(title)?"
        default: ""
        }
    }

    nonisolated static func lostTitle(_ count: Int, branch: String) -> String {
        "Delete \(branch) and its \(count) unpushed commit\(count == 1 ? "" : "s")?"
    }

    nonisolated static func lostMessage(_ count: Int) -> String {
        count == 1
            ? "That commit is on no other branch, remote or tag, so it will be lost."
            : "Those \(count) commits are on no other branch, remote or tag, so they will be lost."
    }

    private func shown(_ matches: @escaping (RowAction) -> Bool) -> Binding<Bool> {
        Binding(get: { action.map(matches) ?? false }, set: { if !$0 { action = nil } })
    }

    /// Says what happened while this list was out of sight, or since: one list says it, the one on screen.
    private func notice() {
        guard visible, action == nil, toast?.lasts == nil else { return }
        for machine in hosts {
            guard let failed = machine.workspace.takeFailedRemoval() else { continue }
            Haptics.warning()
            if failed.unpushed != nil {
                toast = nil
                action = .forceDelete(machine: machine.id, failed)
            } else {
                toast = Toast(failed.error ?? "", lasts: .seconds(6), actionTitle: "Try Again") { remove(failed, on: machine) }
            }
            return
        }
        if let going = hosts.lazy.compactMap({ $0.workspace.removals.values.first { !$0.failed } }).first {
            let text = "Deleting \(going.label)…"
            if toast?.text != text { toast = Toast(text, lasts: nil) }
        } else if toast?.lasts == nil {
            toast = nil
        }
        for machine in hosts {
            guard let agentId = machine.workspace.takeStarted().last?.agentId else { continue }
            Haptics.success()
            let mac = machine.mac
            toast = Toast("Session started", actionTitle: "Open") { openURL(DeepLink.agent(mac: mac, agentId: agentId).url) }
            return
        }
    }

    private func rename(_ tree: HomeList.Tree) {
        let title = name
        run {
            if tree.kind == .local {
                try await host.workspace.renameLocal(id: tree.id, title: title)
            } else {
                try await host.workspace.renameWorktree(path: tree.id, title: title)
            }
        }
    }

    private func delete(_ tree: HomeList.Tree, branch: Bool) {
        deleting?()
        remove(Removal(id: tree.id, label: tree.label, local: tree.kind == .local, branch: tree.branch, deleteBranch: branch), on: host)
    }

    private func remove(_ removal: Removal, on machine: HostModel) {
        let workspace = machine.workspace
        Task {
            await workspace.remove(removal)
            if workspace.removals[removal.id] == nil { Haptics.success() }
        }
    }

    private func run(on machine: HostModel? = nil, _ work: @escaping @MainActor () async throws -> Void) {
        Task {
            do { try await work() } catch {
                guard let text = ErrorText.describe(error, mac: (machine ?? host).name) else { return }
                Haptics.warning()
                failure = text
            }
        }
    }
}

extension View {
    @MainActor
    func rowActions(_ host: HostModel, _ action: Binding<RowAction?>, machines: [HostModel]? = nil, deleting: (() -> Void)? = nil) -> some View {
        modifier(RowActions(host: host, action: action, machines: machines, deleting: deleting))
    }
}

@MainActor
struct SessionActions: ViewModifier {
    let machine: String
    let session: SessionModel
    @Binding var action: RowAction?

    func body(content: Content) -> some View {
        content
            // No long-press menu: holding a row before a drag would open it instead of scrolling the list.
            .swipeActions(edge: .trailing, allowsFullSwipe: false) {
                // Not the destructive role, which takes the row away before the dialog has asked.
                Button { action = .close(machine: machine, sessionId: session.id, title: SessionText.title(session.summary)) } label: {
                    Image(systemName: "xmark").accessibilityLabel("Close")
                }
                    .tint(Palette.redBar.color)
            }
    }
}

enum SwipeTint {
    static let neutral = Color(red: 0x5E / 255, green: 0x5E / 255, blue: 0x59 / 255)
}
