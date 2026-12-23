import Foundation
import Observation
import Wire

/// The page an agent opened on this phone, shown over its chat.
public struct BrowserTab: Identifiable, Hashable, Sendable {
    public let id: UUID
    public let agentId: String
    /// The page the agent asked for first.
    public let url: URL
}

/// Why a browser command didn't run, in words the agent reads.
public struct BrowserRefusal: Error, Hashable, Sendable {
    public var message: String
    public init(_ message: String) { self.message = message }
}

/// What runs the agent's commands on the page: the web view the tab's screen made.
@MainActor
public protocol BrowserDriver: AnyObject, Sendable {
    /// Runs one of the tools pocketd names on the page. `browser_open` on a fresh tab starts control there.
    func run(_ tool: String, _ args: JSONValue) async -> Result<JSONValue, BrowserRefusal>
}

/// The agents' tabs on this phone. pocketd sends a chat's browser commands here when the user last sent that chat a
/// message from this phone, or when no desktop is connected; each gets exactly one answer.
@MainActor
@Observable
public final class BrowserStore {
    /// One per chat whose agent opened a page here, keyed by agent id.
    public private(set) var tabs: [String: BrowserTab] = [:]
    @ObservationIgnored private var drivers: [String: any BrowserDriver] = [:]
    @ObservationIgnored private var waiting: [String: [CheckedContinuation<(any BrowserDriver)?, Never>]] = [:]
    @ObservationIgnored private var running: [String: (id: String, task: Task<Void, Never>)] = [:]
    @ObservationIgnored private let reply: @MainActor (String, ClientMessage.BrowserResult.Reply) -> Void
    /// Whether a chat is on screen with the app in front.
    @ObservationIgnored var shows: @MainActor (String) -> Bool
    @ObservationIgnored private let now: @MainActor () -> Date
    @ObservationIgnored private let showWithin: Duration

    static let notShown = "Open this chat in Zoes on the iPhone first. The browser shows only over the chat, with the app in front."
    static let loopback =
        "This browser is on the user's iPhone, where localhost is the phone itself. Open the computer's network address instead (the server must listen on it, not only on 127.0.0.1), or ask the user to open this chat in the Zoes desktop app."

    /// `reply` sends the one answer to a request id; `shows` says a chat is on screen with the app in front.
    public init(
        reply: @escaping @MainActor (String, ClientMessage.BrowserResult.Reply) -> Void, shows: @escaping @MainActor (String) -> Bool = { _ in false },
        now: @escaping @MainActor () -> Date = { Date() }, showWithin: Duration = .seconds(10)
    ) {
        self.reply = reply
        self.shows = shows
        self.now = now
        self.showWithin = showWithin
    }

    public func tab(_ agentId: String) -> BrowserTab? { tabs[agentId] }

    /// The tab's screen is up and runs its commands with `driver`.
    public func attach(_ driver: any BrowserDriver, to tab: BrowserTab) {
        guard tabs[tab.agentId]?.id == tab.id else { return }
        drivers[tab.agentId] = driver
        for waiter in waiting.removeValue(forKey: tab.agentId) ?? [] { waiter.resume(returning: driver) }
    }

    /// The user closed `tab`, or left its chat. A command under way ends; the agent opens a new tab to go on.
    public func close(_ tab: BrowserTab) {
        if tabs[tab.agentId]?.id == tab.id { close(tab.agentId) }
    }

    func close(_ agentId: String) {
        drop(agentId)
        running[agentId]?.task.cancel()
    }

    /// Forgets the chat's tab, from within the command that ends it.
    private func drop(_ agentId: String) {
        tabs[agentId] = nil
        drivers[agentId] = nil
        for waiter in waiting.removeValue(forKey: agentId) ?? [] { waiter.resume(returning: nil) }
    }

    /// A request from pocketd under `id`. `browser_cancel` stops the one with the same id, which still gets its answer.
    public func handle(id: String, _ request: BrowserRequest) {
        let agent = request.agentId
        if request.tool == "browser_cancel" {
            if let current = running[agent], current.id == id { current.task.cancel() }
            return
        }
        if Double(request.deadline) / 1000 < now().timeIntervalSince1970 {
            return reply(id, .error("Browser request expired"))
        }
        if running[agent] != nil {
            return reply(id, .error("Wait for this chat's browser request to finish"))
        }
        let task = Task { [weak self] in
            guard let self else { return }
            let answer = await perform(request)
            if running[agent]?.id == id { running[agent] = nil }
            reply(id, answer)
        }
        running[agent] = (id, task)
    }

    private func perform(_ request: BrowserRequest) async -> ClientMessage.BrowserResult.Reply {
        let (agent, tool, args) = (request.agentId, request.tool, request.args)
        switch tool {
        case "request_secret", "use_secret":
            return .error("Private input isn't available in the iPhone browser. Ask the user to type it on the page, then take a browser_snapshot.")
        case "browser_record":
            return .error("Recording isn't available in the iPhone browser")
        case "browser_stop":
            guard tabs[agent] != nil else { return .error("Use browser_open first") }
            drop(agent)
            return .value(.object(["stopped": .bool(true)]))
        default:
            break
        }
        if tool == "browser_open" {
            guard let url = args["url"]?.string.flatMap(BrowserAddress.page) else { return .error("Only HTTP(S) without credentials is supported") }
            if BrowserAddress.isLoopback(url) { return .error(Self.loopback) }
            if tabs[agent] == nil {
                guard shows(agent) else { return .error(Self.notShown) }
                tabs[agent] = BrowserTab(id: UUID(), agentId: agent, url: url)
            }
        } else if tabs[agent] == nil {
            return .error("Use browser_open first")
        }
        guard shows(agent) else { return .error(Self.notShown) }
        guard let driver = await driver(agent) else {
            if Task.isCancelled { return .error("Browser request canceled") }
            if tabs[agent] != nil { drop(agent) }
            return .error("The iPhone couldn't show the browser. Ask the user to open this chat in Zoes.")
        }
        switch await driver.run(tool, args) {
        case .success(let value): return .value(value)
        case .failure(let refusal): return .error(refusal.message)
        }
    }

    /// The tab's driver, once its screen is up.
    private func driver(_ agent: String) async -> (any BrowserDriver)? {
        if let driver = drivers[agent] { return driver }
        let limit = showWithin
        let timeout = Task { [weak self] in
            try? await Task.sleep(for: limit)
            self?.giveUp(agent)
        }
        defer { timeout.cancel() }
        return await withTaskCancellationHandler {
            await withCheckedContinuation { waiter in
                if let driver = drivers[agent] { return waiter.resume(returning: driver) }
                waiting[agent, default: []].append(waiter)
            }
        } onCancel: {
            Task { @MainActor [weak self] in self?.giveUp(agent) }
        }
    }

    private func giveUp(_ agent: String) {
        for waiter in waiting.removeValue(forKey: agent) ?? [] { waiter.resume(returning: nil) }
    }
}
