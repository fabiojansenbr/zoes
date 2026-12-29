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
    let turnChanges: (TurnChangesRequest) -> AnyView
    let open: (Route) -> Void

    /// `open` takes the screens the chat links to, such as a file it names; `turnChanges` draws what one turn changed.
    public init(
        host: HostModel, agentId: String, turnChanges: @escaping (TurnChangesRequest) -> AnyView = { _ in AnyView(EmptyView()) },
        open: @escaping (Route) -> Void = { _ in }
    ) {
        self.host = host
        self.agentId = agentId
        self.turnChanges = turnChanges
        self.open = open
    }

    public var body: some View {
        // A Mac paired again is a new host: the chat takes its store, not the dead connection's.
        HostedChat(host: host, agentId: agentId, turnChanges: turnChanges, open: open).id(ObjectIdentifier(host))
    }
}

@MainActor
private struct HostedChat: View {
    let host: HostModel
    let agentId: String
    let turnChanges: (TurnChangesRequest) -> AnyView
    let open: (Route) -> Void
    @State private var store: ChatStore
    @State private var linkedPage: ChatPageLink?
    /// Set once `show` has made the tree's entry, which `body` must not make.
    @State private var changes: TreeChanges?
    @Environment(\.openURL) private var openURL
    @Environment(\.colorScheme) private var colorScheme
    @State private var simulator: SimulatorPage?
    @State private var toast: Toast?
    @State private var viewed: ViewedImage?
    @Namespace private var images

    init(host: HostModel, agentId: String, turnChanges: @escaping (TurnChangesRequest) -> AnyView, open: @escaping (Route) -> Void) {
        self.host = host
        self.agentId = agentId
        self.turnChanges = turnChanges
        self.open = open
        _store = State(initialValue: host.chat(agentId))
    }

    private var mac: String { host.hello?.serverId ?? host.id }

    var body: some View {
        let cwd = store.summary?.cwd
        ChatScreen(
            store: store, machine: host.name, openAgent: { open(.subAgent(mac: mac, agentId: agentId, callId: $0)) },
            openLink: { follow($0, in: store) },
            turnChanges: turnChanges, git: changes ?? cwd.flatMap(host.git.existingChanges), more: cwd.map(more) ?? [])
        .toast($toast)
        .simulator($simulator, toast: $toast) { simulated($0) }
        .environment(\.repoImages, cwd.map(replyImages))
        .environment(\.pageText, cwd.map(pageText))
        .environment(\.imageViewing, ImageViewing(namespace: images) { viewed = $0 })
        .viewing($viewed, in: images)
        #if os(iOS)
            .fullScreenCover(item: $linkedPage) { page in
                LinkedPageScreen(page: page, files: host.files, agentId: agentId)
            }
        #endif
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
            // A tap on the PR's link shouldn't wait on gh. Before hello, `connected` asks for the entry made here.
            _ = host.github.pullRequest(cwd)
            if host.hello?.has(Caps.gh) == true { host.github.ask(cwd) }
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

    /// A reply's images: of files in the session's folder, or anywhere else pocketd lets the reply show.
    private func replyImages(_ cwd: String) -> RepoImages {
        let (files, agentId) = (host.files, self.agentId)
        // Two hosts may hold the same path.
        return RepoImages(scope: mac + "\u{0}" + cwd) { source in
            let source = source.removingPercentEncoding ?? source
            guard let path = FileText.linked(source, from: "", tree: cwd) else { return await files.image(tree: cwd, path: source, agentId: agentId) }
            return await files.image(tree: cwd, path: path)
        }
    }

    /// The page shown in this chat and any project files it uses.
    private func pageText(_ cwd: String) -> @MainActor @Sendable (String) async -> String? {
        let (files, agentId) = (host.files, self.agentId)
        return { path in await files.pageText(tree: cwd, path: path, agentId: agentId, max: PageText.max) }
    }

    private func more(_ cwd: String) -> [ChatMenuItem] {
        var items = [
            ChatMenuItem(title: "Changes", liveHint: { uncommitted(cwd) }, icon: .commit) { open(.changes(mac: mac, tree: cwd, chat: agentId)) },
            ChatMenuItem(title: "Files", icon: .folder) { open(.files(mac: mac, tree: cwd, dir: "", chat: agentId)) },
        ]
        if host.hello?.has(Caps.gh) == true {
            items.append(ChatMenuItem(title: "Pull request", icon: .prOpen) { open(.pullRequest(mac: mac, tree: cwd, chat: agentId)) })
        }
        if host.hello?.has(Caps.sim) == true, !Composer.observeOnly(host.hello?.scopes ?? []) {
            items.append(ChatMenuItem(title: "Simulator", icon: .phone) { openSimulator() })
        }
        return items
    }

    /// "+12 −3", what Changes lists.
    private func uncommitted(_ cwd: String) -> String? {
        guard let totals = host.git.existingChanges(cwd)?.head?.totals else { return nil }
        return ChatTitle.change(files: totals.files, added: totals.added, removed: totals.removed)
    }

    private func openSimulator() {
        Task {
            do {
                guard let url = try await host.simulatorPage(dark: colorScheme == .dark) else {
                    return toast = Toast("The Simulator opens over Tailscale only")
                }
                simulator = SimulatorPage(url: url)
            } catch {
                if let text = ErrorText.describe(error, mac: host.name) { toast = Toast(text) }
            }
        }
    }

    /// A screenshot joins the draft; a prompt goes to the agent, or into the draft when it can't take one now.
    private func simulated(_ post: SimulatorPost) {
        switch post {
        case .shot(let path, let thumbnail):
            store.draft.images.append(.init(id: UUID().uuidString, name: (path as NSString).lastPathComponent, path: path, thumbnail: thumbnail))
        case .ask(let text):
            if !store.send(text: text) { store.draft.text = store.draft.text.isEmpty ? text : store.draft.text + "\n\n" + text }
            simulator = nil
        case .close:
            simulator = nil
        }
    }

    /// HTML opens in Preview on iOS. Other file links and links to a line open in Files.
    private func follow(_ link: MarkdownLink, in store: ChatStore) {
        guard let cwd = store.summary?.cwd else {
            if case .web(let url) = link { openURL(url) }
            return
        }
        switch link {
        case .file(let path, let line):
            #if os(iOS)
                if let page = ChatPageLink(path: path, line: line, tree: cwd) {
                    linkedPage = page
                    return
                }
            #endif
            open(.file(mac: mac, tree: cwd, path: FileText.linked(path, from: "", tree: cwd) ?? path, line: line, chat: agentId))
        case .web(let url):
            guard let pr = PrLink(url.absoluteString), host.hello?.has(Caps.gh) == true else { return openURL(url) }
            Task {
                if await host.github.owns(cwd, pr) {
                    open(.pullRequest(mac: mac, tree: cwd, chat: agentId))
                } else {
                    openURL(url)
                }
            }
        }
    }
}
