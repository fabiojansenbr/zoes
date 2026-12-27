import Domain
import Foundation
import Observation

/// The app's top-level sections: sidebar rows on iPad, one stack on iPhone.
public enum Tab: String, Codable, CaseIterable, Hashable, Sendable {
    case sessions
    case settings
}

/// What navigation needs to know of a paired Mac.
public struct MacRef: Hashable, Sendable {
    /// The device id pairing gave; `HostModel.id`.
    public var id: String
    /// Its `hello.ok` serverId, once known: what routes and deep links name it by.
    public var serverId: String?
    public var online: Bool

    public init(id: String, serverId: String?, online: Bool) {
        self.id = id
        self.serverId = serverId
        self.online = online
    }

    func named(_ mac: String) -> Bool { serverId == mac || id == mac }
}

/// A pairing sheet to show, from a pair link or "Pair another Mac".
public struct PairingRequest: Identifiable, Hashable, Sendable {
    public let id = UUID()
    public var link: URL?
    public var knownHost: String?

    public init(link: URL? = nil, knownHost: String? = nil) {
        self.link = link
        self.knownHost = knownHost
    }
}

/// Where the app is: the section, the selected Mac, and a stack of `Route`s per section, so deep links and state
/// restoration can set it. A link to a Mac that isn't connected yet is held until it is, or until the user goes
/// somewhere else.
@MainActor
@Observable
public final class Navigator {
    public var tab = Tab.sessions {
        didSet { if tab != oldValue { held = nil } }
    }
    /// The selected Mac's device id.
    public private(set) var macId: String?
    public private(set) var allMachines = false
    public var sessionsPath: [Route] = []
    public var settingsPath: [Route] = []

    var activeLaunch: Route? { sessionsPath.last(where: \.startsSession) }

    var selectedSession: Route? {
        guard sessionsPath.last?.startsSession != true else { return nil }
        return sessionsPath.last { if case .chat = $0 { true } else { false } }
    }

    /// On iPad, the project, worktree or Local (a `.project`, `.worktree` or `.local` route) the sessions list is narrowed to.
    public var tree: Route? {
        didSet { if tree != oldValue { held = nil } }
    }
    public var pairing: PairingRequest?
    /// A link that arrived before its Mac connected, opened once it does.
    public private(set) var held: DeepLink?
    /// What each place last showed on the iPad, as the desktop's worktrees each keep their own tabs.
    private var shownIn: [Route: [Route]] = [:]
    /// The stacks hold chats state restoration put back, not yet checked against the sessions their Mac lists.
    private var restoredChats = false

    public init() {}

    public func path(_ tab: Tab) -> [Route] {
        switch tab {
        case .sessions: sessionsPath
        case .settings: settingsPath
        }
    }

    /// The user moving through a stack drops a held link.
    public func setPath(_ path: [Route], for tab: Tab) {
        if path != self.path(tab) { held = nil }
        switch tab {
        case .sessions: sessionsPath = path
        case .settings: settingsPath = path
        }
    }

    /// Moves the iPad's sessions to `place`, and the chat with it unless one of its `chats` is already open: back to what
    /// it last showed if that chat is still in `chats`, else to the first of them. Nil, the Mac's own Sessions, leaves the
    /// chat open.
    public func select(place: Route?, chats: [Route]) {
        guard place != tree else { return }
        rememberPlace()
        tree = place
        guard let place, !sessionsPath.contains(where: chats.contains) else { return }
        let kept = shownIn[place] ?? []
        let live = kept.allSatisfy { if case .chat = $0 { chats.contains($0) } else { true } }
        setPath(live && !kept.isEmpty ? kept : Array(chats.prefix(1)), for: .sessions)
    }

    /// The iPhone has no Settings section: its screens go on the one stack, over what was there.
    public func stackSettings() {
        guard tab == .settings else { return }
        let screens = [Route.settings] + settingsPath
        tab = .sessions
        settingsPath = []
        sessionsPath += screens
    }

    /// The iPad shows Settings as a section, so an iPhone's stack holding it opens that.
    public func unstackSettings() {
        guard let at = sessionsPath.firstIndex(of: .settings) else { return }
        settingsPath = Array(sessionsPath[(at + 1)...])
        sessionsPath = Array(sessionsPath[..<at])
        tab = .settings
    }

    private func rememberPlace() {
        if let tree { shownIn[tree] = sessionsPath }
    }

    /// Pushes onto the current section's stack, as a chat's links do. A chat already on the stack is gone back to, and the
    /// chat of a session just started takes the place of the screen it was started on.
    public func push(_ route: Route) {
        let path = path(tab)
        if case .chat = route, let at = path.lastIndex(of: route) {
            setPath(Array(path[...at]), for: tab)
        } else if case .chat = route, path.last?.startsSession == true {
            setPath(path.dropLast() + [route], for: tab)
        } else {
            setPath(path + [route], for: tab)
        }
    }

    /// Leaves the screens of a tree being deleted, with what was opened over them, and on iPad stops narrowing to it.
    public func leave(tree: String) {
        if self.tree?.tree == tree { self.tree = nil }
        if let at = sessionsPath.firstIndex(where: { $0.tree == tree }) { setPath(Array(sessionsPath[..<at]), for: .sessions) }
    }

    /// Opens a link from inside the app, as a new session's chat or an automation run's: a chat on the selected Mac is
    /// pushed over the current screen, so Back returns there and the iPad keeps its tree. Other links open as from outside.
    public func show(_ link: DeepLink, macs: [MacRef]) {
        guard case .agent(let mac, _) = link, tab != .settings, let chat = link.routes.last,
              macs.contains(where: { $0.named(mac) && $0.id == macId })
        else { return open(link, macs: macs) }
        if path(tab).last != chat { push(chat) }
    }

    /// The agent ids of every chat or sub-agent on a stack: the chats whose stores stay.
    public var chats: Set<String> {
        Set((sessionsPath + settingsPath).compactMap { route in
            switch route {
            case .chat(_, let agentId), .subAgent(_, let agentId, _): agentId
            default: nil
            }
        })
    }

    public func dropHeld() { held = nil }

    func selectAllMachines() {
        if let macId { select(mac: macId, allMachines: true) }
    }

    /// Selects a Mac. Routes belong to one Mac, so switching clears the Mac's stacks, and drops a held link as any move does.
    public func select(mac id: String, allMachines: Bool = false) {
        guard self.allMachines != allMachines || id != macId else { return }
        self.allMachines = allMachines
        held = nil
        switchMac(to: id)
    }

    private func switchMac(to id: String) {
        rememberPlace()
        macId = id
        sessionsPath = []
        tree = nil
        restoredChats = false
    }

    /// Keeps the selection on a Mac that exists: the first one when none is selected or the selected one was forgotten.
    public func keepSelection(_ macs: [MacRef]) {
        if let macId, macs.contains(where: { $0.id == macId }) { return }
        // Not the user moving, so a held link stays.
        if let first = macs.first {
            switchMac(to: first.id)
        } else {
            allMachines = false
            macId = nil
            sessionsPath = []
            tree = nil
        }
    }

    /// Opens a link from the scheme, a notification or the Live Activity. A chat waits for its Mac to connect.
    public func open(_ link: DeepLink, macs: [MacRef]) {
        switch link {
        case .pair(let url):
            held = nil
            pairing = PairingRequest(link: url)
        case .mac(let mac):
            guard let ref = macs.first(where: { $0.named(mac) }) else {
                held = link
                return
            }
            held = nil
            tab = .sessions
            select(mac: ref.id)
            sessionsPath = []
            tree = nil
        case .agent(let mac, _):
            guard let ref = macs.first(where: { $0.named(mac) }) else {
                held = link
                return
            }
            tab = .sessions
            select(mac: ref.id, allMachines: allMachines)
            tree = nil
            guard ref.online else {
                held = link
                return
            }
            held = nil
            // The tab's root already shows the Mac's sessions.
            sessionsPath = Array(link.routes.dropFirst())
        }
    }

    /// Opens the held link once its Mac is known and, for a chat, connected.
    public func release(_ macs: [MacRef]) {
        guard let link = held else { return }
        switch link {
        case .mac(let mac) where macs.contains(where: { $0.named(mac) }): open(link, macs: macs)
        case .agent(let mac, _) where macs.contains(where: { $0.named(mac) && $0.online }): open(link, macs: macs)
        default: break
        }
    }

    /// What state restoration keeps.
    public struct Saved: Codable, Hashable, Sendable {
        public var tab: Tab
        public var macId: String?
        public var sessions: [Route]
        public var settings: [Route]
        public var tree: Route?
        public var allMachines: Bool?
    }

    public var saved: Saved {
        // What a new session's screen holds is gone by the next launch.
        Saved(tab: tab, macId: macId, sessions: sessionsPath.filter { !$0.startsSession }, settings: settingsPath, tree: tree, allMachines: allMachines)
    }

    public func restore(_ saved: Saved, macs: [MacRef]) {
        tab = saved.tab
        settingsPath = saved.settings
        allMachines = saved.allMachines ?? false
        guard let id = saved.macId, macs.contains(where: { $0.id == id }) else { return keepSelection(macs) }
        macId = id
        sessionsPath = saved.sessions
        tree = saved.tree
        restoredChats = !chats.isEmpty
    }

    /// Once the restored Mac lists its sessions, drops restored chats of sessions it no longer has, with whatever was
    /// opened over them. Chats opened since are left to show they closed.
    public func dropClosedChats(listed: Set<String>) {
        guard restoredChats else { return }
        restoredChats = false
        let closed = sessionsPath.firstIndex { route in
            if case .chat(_, let agentId) = route { !listed.contains(agentId) } else { false }
        }
        if let closed { setPath(Array(sessionsPath[..<closed]), for: .sessions) }
    }

    public func encoded() -> Data? { try? JSONEncoder().encode(saved) }

    public func restore(_ data: Data, macs: [MacRef]) {
        guard let saved = try? JSONDecoder().decode(Saved.self, from: data) else { return keepSelection(macs) }
        restore(saved, macs: macs)
    }
}
