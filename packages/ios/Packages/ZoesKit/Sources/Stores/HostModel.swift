import ChatModel
import Client
import Foundation
import Observation
import Wire

/// Where a Mac's connection stands, for banners and the Macs list.
public enum LinkState: Hashable, Sendable {
    case connecting
    case online
    /// Dropped; redialing after `seconds`.
    case retrying(seconds: Double)
    /// Ended for good: revoked, a side to update, or stopped.
    case ended(CloseOutcome)
}

/// One paired Mac: its connection and the stores its messages feed.
@MainActor
@Observable
public final class HostModel: Identifiable {
    public nonisolated let id: String
    public let credentials: Credentials
    @ObservationIgnored public let connection: DaemonConnection
    public private(set) var link = LinkState.connecting
    public private(set) var hello: HelloOk?
    private var givenName: String?
    /// Tailscale and keep-awake on the Mac, from hello.ok and each `host.changed`.
    public private(set) var hostState: HostState?
    /// The machines the Mac is connected to, as of the last `loadMachines`.
    public internal(set) var machines: [Machine] = []
    /// When the link last left online, or when it first dialed; nil while online.
    public private(set) var offlineSince: Date?
    /// A dial the user asked for is in flight.
    public private(set) var retrying = false
    @ObservationIgnored private var retryStarted = ContinuousClock.now

    public let sessions: SessionsStore
    public let workspace: WorkspaceStore
    public let terminals: TerminalStore
    public let git: GitStore
    public let github: GitHubStore
    public let files: FilesStore
    public let push: PushStore
    /// One per chat on a stack, keyed by agent id; a chat's store goes once its session closes, or once it is among
    /// the oldest of the chats whose screens were popped past `retainedChats`.
    @ObservationIgnored public private(set) var chats: [String: ChatStore] = [:]
    static let retainedChats = 6
    /// Agents whose chat screen is gone but whose store is kept, oldest release first.
    @ObservationIgnored private var released: [String] = []
    /// The Mac has sent its session list since this host was made, so a session it lacks is gone.
    public private(set) var agentsListed = false

    @ObservationIgnored private var listener: Task<Void, Never>?
    /// The app is in front, as the scene last said; a new hello makes pocketd think so until it hears otherwise.
    @ObservationIgnored private var active = true
    @ObservationIgnored private var leftAt: ContinuousClock.Instant?
    @ObservationIgnored private let now: @MainActor () -> Date

    public init(credentials: Credentials, connection: DaemonConnection? = nil, now: @escaping @MainActor () -> Date = { Date() }) {
        id = credentials.deviceId
        self.now = now
        offlineSince = now()
        self.credentials = credentials
        let connection = connection ?? DaemonConnection(
            config: .init(
                host: credentials.host, token: credentials.deviceToken, clientId: credentials.clientId,
                lan: LanRoute(addresses: credentials.lan, pin: credentials.pin)))
        self.connection = connection
        sessions = SessionsStore(connection: connection)
        workspace = WorkspaceStore(connection: connection)
        terminals = TerminalStore(connection: connection)
        git = GitStore(connection: connection, macName: credentials.macName)
        github = GitHubStore(connection: connection, macName: credentials.macName)
        files = FilesStore(connection: connection, macName: credentials.macName)
        push = PushStore(connection: connection)
        workspace.onStart = { [weak self] creation in
            guard let self else { return }
            for chat in chats.values { chat.started(prompt: creation.plan?.spec.prompt) }
        }
    }

    /// A Mac that is never dialled, holding what `hello` and `messages` say: for the gallery and previews. With
    /// `droppedFor`, its link went that many seconds ago.
    public static func offline(hello: HelloOk, messages: [ServerMessage], droppedFor: TimeInterval? = nil) -> HostModel {
        let credentials = Credentials(host: "127.0.0.1:9", deviceToken: "", deviceId: hello.serverId, macName: hello.hostname, clientId: "offline",
                                      serverId: hello.serverId)
        let dropped = droppedFor.map { Date().addingTimeInterval(-$0) }
        let host = dropped.map { at in HostModel(credentials: credentials, now: { at }) } ?? HostModel(credentials: credentials)
        host.apply([.connected(hello)] + messages.map(ConnectionEvent.message))
        if dropped != nil { host.apply([.closed(.retrying(seconds: 1))]) }
        return host
    }

    /// What the Mac calls itself once it has said hello, else what pairing saved.
    public var ownName: String { hello?.hostname ?? credentials.macName }

    public var name: String { givenName ?? ownName }

    private var namedHello: HelloOk? {
        guard var hello else { return nil }
        hello.hostname = name
        return hello
    }

    func give(name: String?) {
        guard name != givenName else { return }
        givenName = name
        (git.macName, github.macName, files.macName) = (self.name, self.name, self.name)
        for chat in chats.values { chat.macName = self.name }
        workspace.hello?.hostname = self.name
        push.hello?.hostname = self.name
    }

    /// Starts the connection; its events reach the stores in batches of up to 16 ms.
    public func start() {
        guard listener == nil else { return }
        let connection = connection
        let coalescer = Coalescer<ConnectionEvent> { [weak self] batch in self?.apply(batch) }
        listener = Task {
            for await event in connection.events { await coalescer.add(event) }
            await coalescer.finish()
        }
        Task { await connection.start() }
    }

    /// In the background the phone stops being Seen at once, so pocketd pushes what ends meanwhile; in front it redials
    /// now, or checks a link that looks up is still there; after a long background it dials afresh.
    public func scene(active: Bool) {
        self.active = active
        let connection = connection
        var away = Duration.zero
        if active {
            if let leftAt { away = .now - leftAt }
            leftAt = nil
        } else if leftAt == nil {
            leftAt = .now
        }
        // A link that stayed up says hello again to no one, so the chat on screen tells pocketd it's viewed once more.
        let view = sceneView(front: hello?.has(Caps.front) ?? false)
        Task {
            if active { await connection.foregrounded(after: away) }
            if let view { _ = try? await connection.send(.agentView(view)) }
        }
    }

    public func retry() {
        if case .ended = link { return }
        guard !retrying, link != .online else { return }
        retrying = true
        retryStarted = .now
        Task { [connection] in await connection.reconnectNow() }
    }

    /// Stops only the dial the user asked for; the link goes on retrying by itself.
    public func cancelRetry() {
        guard retrying else { return }
        retrying = false
        Task { [connection] in await connection.cancelDial() }
    }

    /// A Mac that refuses at once would drop the retry before it's seen, as if the tap did nothing.
    private func retryFailed() {
        guard retrying else { return }
        let started = retryStarted
        Task { [weak self] in
            try? await Task.sleep(until: started + .milliseconds(700))
            if let self, retryStarted == started { retrying = false }
        }
    }

    /// What `agent.view` tells pocketd of the scene now: on a scene change, and after each hello.
    func sceneView(front: Bool) -> ClientMessage.AgentView? {
        Self.sceneView(active: active, viewing: chats.values.filter(\.viewing).map(\.agentId), front: front)
    }

    /// What `agent.view` tells pocketd when the app comes to the front or leaves it. Without `front.v1`, no ids is how
    /// pocketd hears the app went to the background, so in front an empty view isn't sent.
    nonisolated static func sceneView(active: Bool, viewing: [String], front: Bool) -> ClientMessage.AgentView? {
        if front { return .init(agentIds: active ? viewing : [], front: active) }
        guard active else { return .init(agentIds: []) }
        return viewing.isEmpty ? nil : .init(agentIds: viewing)
    }

    public func stop() {
        Task { [connection] in await connection.stop() }
    }

    /// The chat store of an agent, made on first open.
    public func chat(_ agentId: String) -> ChatStore {
        if let chat = chats[agentId] { return chat }
        let chat = ChatStore(agentId: agentId, connection: connection, files: files, defaults: .standard, draftScope: id)
        chat.seed(sessions.session(agentId)?.summary, requests: sessions.session(agentId)?.requests ?? [], hello: namedHello)
        chats[agentId] = chat
        return chat
    }

    /// Which session takes what a screen on `tree` hands to a chat; `opener` is the agent whose chat opened it.
    public func chatTarget(_ tree: String, opener: String?) -> ChatTarget {
        let trees = workspace.projects.flatMap { $0.worktrees.map(\.path) }
        return ChatTarget(ChatSession.on(tree, trees: trees, sessions.sessions.values.map(\.summary)), opener: opener)
    }

    public func closeChat(_ agentId: String) {
        drop(agentId)
    }

    /// Keeps the chat stores of agents in `open`, the chats left on a stack, and of the last few released, so
    /// reopening one shows what it held at once.
    public func keepChats(_ open: Set<String>) {
        released.removeAll { open.contains($0) || chats[$0] == nil }
        for agentId in chats.keys.sorted() where !open.contains(agentId) && !released.contains(agentId) { released.append(agentId) }
        for agentId in released.dropLast(Self.retainedChats) { chats[agentId] = nil }
        released = Array(released.suffix(Self.retainedChats))
    }

    private func drop(_ agentId: String) {
        chats[agentId] = nil
        released.removeAll { $0 == agentId }
    }

    private var stores: [any HostStore] {
        [sessions, workspace, terminals, git, github, files, push] + Array(chats.values)
    }

    /// Hands a batch of events to the stores, in order.
    public func apply(_ batch: [ConnectionEvent]) {
        for event in batch {
            switch event {
            case .connected(let ok):
                hello = ok
                hostState = ok.host
                link = .online
                retrying = false
                offlineSince = nil
                if let namedHello { for store in stores { store.connected(namedHello) } }
                if let view = sceneView(front: ok.has(Caps.front)) { Task { [connection] in _ = try? await connection.send(.agentView(view)) } }
            case .message(let message):
                route(message)
            case .terminal(let frame):
                _ = terminals.apply(frame)
            case .closed(let outcome):
                retryFailed()
                switch outcome {
                case .retrying(let seconds): link = .retrying(seconds: seconds)
                default: link = .ended(outcome)
                }
                if offlineSince == nil { offlineSince = now() }
                for store in stores { store.disconnected() }
            }
        }
    }

    /// Every store sees every message and takes what it owns; a chat sees only its own agent's.
    @discardableResult
    func route(_ message: ServerMessage) -> Bool {
        var taken = false
        if case .hostChanged(let changed) = message, changed.host != hostState {
            hostState = changed.host
            taken = true
        }
        for store in [sessions, workspace, terminals, git, github, files, push] as [any HostStore] {
            taken = store.apply(message) || taken
        }
        if let agentId = message.agentId {
            if let chat = chats[agentId] { taken = chat.apply(message) || taken }
        } else {
            for chat in chats.values { taken = chat.apply(message) || taken }
        }
        // After the chat has seen its session close, so it can say so.
        switch message {
        case .agentList:
            agentsListed = true
            for agentId in chats.keys where sessions.session(agentId) == nil { drop(agentId) }
        case .agentUpdate(let update) where update.agent.status == .closed:
            drop(update.agent.id)
        default:
            break
        }
        return taken
    }
}

extension ServerMessage {
    /// The one agent a message is about, when it is about one.
    public var agentId: String? {
        switch self {
        case .agentUpdate(let m): m.agent.id
        case .agentCommands(let m): m.agentId
        case .agentMcp(let m): m.agentId
        case .agentBtw(let m): m.agentId
        case .agentStream(let m): m.agentId
        case .agentTimeline(let m): m.agentId
        case .permissionRequest(let m): m.request.agentId
        case .namingFailed(let m): m.agentId
        case .checkpointList(let m): m.agentId
        case .checkpointUpdate(let m): m.agentId
        default: nil
        }
    }
}

extension HostModel {
    /// This phone may answer a session's asks.
    public var canApprove: Bool { Composer.canApprove(hello?.scopes ?? []) }

    /// Leaves the last list when the Mac can't say, or this phone may not start sessions there.
    public func loadMachines() async {
        guard let hello, hello.has(Caps.machines), hello.scopes?.contains(.spawn) == true,
            case .machineList(let list)? = try? await connection.request(.machineList)
        else { return }
        machines = list.machines
    }

    /// The Mac's iOS Simulator page; nil when the phone reaches the Mac off the tailnet, where the page can't load.
    public func simulatorPage(dark: Bool) async throws -> URL? {
        guard case .simOpened(let page) = try await connection.request(.simOpen) else { return nil }
        return DaemonEndpoint.simPage(page.url, host: credentials.host, dark: dark)
    }

    /// Answers an ask from outside its chat; the session's list updates when pocketd says it's resolved.
    public func answer(_ request: PermissionRequest, _ decision: Decision) async throws {
        _ = try await connection.send(.permissionResolve(.init(requestId: request.requestId, decision: decision)))
    }
}
