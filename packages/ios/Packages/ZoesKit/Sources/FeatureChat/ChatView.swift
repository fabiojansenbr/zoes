import ChatModel
import DesignSystem
import Domain
import MarkdownView
import Stores
import SwiftUI
import Wire

/// One agent's chat.
@MainActor
public struct ChatView: View {
    let host: HostModel
    let agentId: String
    let open: (Route) -> Void

    /// `open` takes the screens the chat links to, such as a file it names.
    public init(host: HostModel, agentId: String, open: @escaping (Route) -> Void = { _ in }) {
        self.host = host
        self.agentId = agentId
        self.open = open
    }

    public var body: some View {
        // A Mac paired again is a new host: the chat takes its store, not the dead connection's.
        HostedChat(host: host, agentId: agentId, open: open).id(ObjectIdentifier(host))
    }
}

@MainActor
private struct HostedChat: View {
    let host: HostModel
    let agentId: String
    let open: (Route) -> Void
    @State private var store: ChatStore
    /// Set once `show` has made the tree's entry, which `body` must not make.
    @State private var changes: TreeChanges?
    @Environment(\.openURL) private var openURL

    init(host: HostModel, agentId: String, open: @escaping (Route) -> Void) {
        self.host = host
        self.agentId = agentId
        self.open = open
        _store = State(initialValue: host.chat(agentId))
    }

    private var mac: String { host.hello?.serverId ?? host.id }

    var body: some View {
        let cwd = store.summary?.cwd
        ChatScreen(
            store: store, machine: host.name, host: host, openAgent: { open(.subAgent(mac: mac, agentId: agentId, callId: $0)) },
            openLink: { follow($0, in: store) }, git: changes ?? cwd.flatMap(host.git.existingChanges), more: cwd.map(more) ?? [])
        .task(id: cwd) {
            guard let cwd else {
                changes = nil
                return
            }
            let shown = changes ?? host.git.existingChanges(cwd)
            // Held open so `hide` runs when the chat leaves or moves to another folder.
            host.git.show(cwd)
            let made = host.git.changes(cwd)
            // Setting what `body` already shows would lay the whole chat out again, mid-push.
            if made !== shown { changes = made }
            while !Task.isCancelled { try? await Task.sleep(for: .seconds(60)) }
            host.git.hide(cwd)
        }
        .onChange(of: host.link == .online, initial: true) { _, online in store.follow(online: online, mac: host.name) }
        .onChange(of: store.newSession) { _, ask in
            guard let ask else { return }
            store.openedNewSession()
            let at = ask.cwd.flatMap(host.workspace.place(of:))
            open(.newSession(mac: mac, project: at?.project, place: at?.tree, prompt: ask.prompt))
        }
    }

    private func more(_ cwd: String) -> [ChatMenuItem] {
        var items = [
            ChatMenuItem(title: "Changes", icon: .commit) { open(.changes(mac: mac, tree: cwd, chat: agentId)) },
            ChatMenuItem(title: "Files", icon: .folder) { open(.files(mac: mac, tree: cwd, dir: "", chat: agentId)) },
        ]
        if host.hello?.has(Caps.gh) == true {
            items.append(ChatMenuItem(title: "Pull request", icon: .prOpen) { open(.pullRequest(mac: mac, tree: cwd, chat: agentId)) })
        }
        return items
    }

    /// A file opens in Files at its line; a link to the worktree's own pull request opens it here, any other on the web.
    private func follow(_ link: MarkdownLink, in store: ChatStore) {
        guard let cwd = store.summary?.cwd else {
            if case .web(let url) = link { openURL(url) }
            return
        }
        switch link {
        case .file(let path, let line):
            open(.file(mac: mac, tree: cwd, path: FileText.linked(path, from: "", tree: cwd) ?? path, line: line, chat: agentId))
        case .web(let url):
            guard let pr = PrLink(url.absoluteString), host.hello?.has(Caps.gh) == true else { return openURL(url) }
            let tree = host.github.pullRequest(cwd)
            Task {
                if !tree.loaded { await host.github.refresh(cwd) }
                if let own = tree.pr.flatMap({ PrLink($0.url) }), own.same(pr) {
                    open(.pullRequest(mac: mac, tree: cwd, chat: agentId))
                } else {
                    openURL(url)
                }
            }
        }
    }
}
