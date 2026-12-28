import DesignSystem
import Domain
import Stores
import SwiftUI

/// A tree's files and a file's preview.
@MainActor
public struct FilesView: View {
    let host: HostModel
    let route: Route
    let open: ((Route) -> Void)?
    /// Read on appear rather than in `body`, so sessions changing elsewhere don't redraw the files.
    @State private var target = ChatTarget.none

    /// `open` shows another feature's screen: the chat a mention went to, or a new session for lines on a tree without
    /// one. It should go back to a chat already on the stack rather than push it again.
    public init(host: HostModel, route: Route, open: ((Route) -> Void)? = nil) {
        self.host = host
        self.route = route
        self.open = open
    }

    public var body: some View {
        switch route {
        case .files(_, let tree, let dir, let chat):
            FileTreeScreen(files: host.files, model: host.files.tree(tree), dir: dir, context: context(tree, chat: chat))
                .onAppear { target = host.chatTarget(tree, opener: chat) }
        case .file(_, let tree, let path, let line, let chat):
            if let path = Self.previewed(path, tree: tree, chat: chat) {
                FilePreviewScreen(
                    files: host.files, preview: host.files.preview(tree: tree, path: path, agentId: chat), line: line, context: context(tree, chat: chat)
                )
                .onAppear { target = host.chatTarget(tree, opener: chat) }
            } else {
                EmptyState("This file is outside \(FileText.baseName(tree))", detail: path).frame(maxHeight: .infinity).screenBackground()
            }
        default:
            EmptyState("Files").frame(maxHeight: .infinity).screenBackground()
        }
    }

    /// The path a preview reads: relative to `tree`, or the whole one of a file outside it that a chat named; nil to refuse.
    static func previewed(_ path: String, tree: String, chat: String?) -> String? {
        FileText.relative(path, tree: tree) ?? (chat != nil && FileText.isAbsolute(path) ? path : nil)
    }

    private func context(_ tree: String, chat: String?) -> FilesContext {
        let project = host.workspace.projects.first { $0.path == tree || $0.worktrees.contains { $0.path == tree } }
        return FilesContext(
            mac: route.mac ?? host.mac,
            target: target,
            retarget: { host.chatTarget(tree, opener: chat) },
            project: project?.path,
            place: project.map { ($0.name, $0.worktrees.first { $0.path == tree }?.branch ?? "") },
            open: open,
            git: host.git)
    }
}
