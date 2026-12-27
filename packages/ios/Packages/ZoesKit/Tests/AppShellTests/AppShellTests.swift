import Client
import Domain
import Foundation
import Stores
import Testing
@testable import AppShell

private let online = MacRef(id: "d1", serverId: "mbp", online: true)
private let offline = MacRef(id: "d2", serverId: "studio", online: false)

@Test("a split needs regular size classes and room for the list and detail")
func workspaceLayout() {
    #expect(RootView.Layout.fitting(width: 466, regular: false) == .phone)
    #expect(RootView.Layout.fitting(width: 951, regular: false) == .phone)
    #expect(RootView.Layout.fitting(width: 699, regular: true) == .phone)
    #expect(RootView.Layout.fitting(width: 700, regular: true) == .pad)
    #expect(RootView.Layout.fitting(width: 951, regular: true) == .pad)
}

@Suite("Navigator")
@MainActor
struct NavigatorTests {
    @Test("the session selection follows a nested chat, but clears for a new session and on return home")
    func selectedSession() {
        let nav = Navigator()
        let first = Route.chat(mac: "mbp", agentId: "a1")
        let second = Route.chat(mac: "mbp", agentId: "a2")
        nav.sessionsPath = [first, second, .file(mac: "mbp", tree: "/p", path: "a.rs")]
        #expect(nav.selectedSession == second)
        nav.push(first)
        #expect(nav.selectedSession == first)
        nav.push(.newSession(mac: "mbp", project: nil))
        #expect(nav.selectedSession == nil)
        nav.setPath([], for: .sessions)
        #expect(nav.selectedSession == nil)
    }

    @Test("a launch stays active underneath Settings while folding")
    func launchUnderSettings() {
        let nav = Navigator()
        let launch = Route.newSession(mac: "mbp", project: nil)
        nav.sessionsPath = [launch]
        nav.tab = .settings
        nav.settingsPath = [.pairing]
        nav.stackSettings()
        #expect(nav.activeLaunch == launch)
        nav.unstackSettings()
        #expect(nav.activeLaunch == launch)
        nav.sessionsPath = []
        #expect(nav.activeLaunch == nil)
    }

    @Test("an agent link on a connected Mac selects it and opens the chat over its sessions")
    func agentLink() {
        let nav = Navigator()
        nav.tab = .settings
        nav.open(.agent(mac: "mbp", agentId: "a1"), macs: [online, offline])
        #expect(nav.tab == .sessions)
        #expect(nav.macId == "d1")
        #expect(nav.sessionsPath == [.chat(mac: "mbp", agentId: "a1")])
        #expect(nav.held == nil)
    }

    @Test("an agent link waits for its Mac to connect, showing the Mac meanwhile")
    func holdsUntilConnected() {
        let nav = Navigator()
        nav.open(.agent(mac: "studio", agentId: "a2"), macs: [online, offline])
        #expect(nav.macId == "d2")
        #expect(nav.sessionsPath.isEmpty)
        #expect(nav.held == .agent(mac: "studio", agentId: "a2"))
        nav.release([online, offline])
        #expect(nav.held != nil)
        nav.release([online, MacRef(id: "d2", serverId: "studio", online: true)])
        #expect(nav.sessionsPath == [.chat(mac: "studio", agentId: "a2")])
        #expect(nav.held == nil)
    }

    @Test("a link to a Mac not known yet is held until it is, then opened")
    func unknownMac() {
        let nav = Navigator()
        nav.open(.mac("later"), macs: [online])
        #expect(nav.held == .mac("later"))
        nav.release([online, MacRef(id: "d9", serverId: "later", online: false)])
        #expect(nav.macId == "d9")
        #expect(nav.held == nil)
    }

    @Test("a held link is dropped once the user goes somewhere else, or dismisses it")
    func heldDropped() {
        let nav = Navigator()
        let link = DeepLink.agent(mac: "studio", agentId: "a2")
        nav.open(link, macs: [online, offline])
        nav.setPath([], for: .sessions)
        #expect(nav.held == link, "a stack set to where it already is isn't a move")
        nav.push(.project(mac: "studio", path: "/p"))
        #expect(nav.held == nil)
        nav.open(link, macs: [online, offline])
        nav.tab = .settings
        #expect(nav.held == nil)
        nav.open(link, macs: [online, offline])
        nav.tree = .worktree(mac: "studio", path: "/p/wt")
        #expect(nav.held == nil)
        nav.open(link, macs: [online, offline])
        nav.select(mac: "d1")
        #expect(nav.held == nil)
        nav.open(link, macs: [online, offline])
        nav.dropHeld()
        #expect(nav.held == nil)
    }

    @Test("a held link stays when the selection falls to another Mac on its own")
    func heldKeptOnFallback() {
        let nav = Navigator()
        nav.open(.mac("later"), macs: [])
        nav.keepSelection([online])
        #expect(nav.macId == "d1")
        #expect(nav.held == .mac("later"))
    }

    @Test("a chat opened from inside the app is pushed over the current screen and keeps the tree")
    func showPushes() {
        let nav = Navigator()
        nav.select(mac: "d1")
        nav.tree = .worktree(mac: "mbp", path: "/p/wt")
        nav.sessionsPath = [.worktree(mac: "mbp", path: "/p/wt")]
        nav.show(.agent(mac: "mbp", agentId: "a1"), macs: [online, offline])
        #expect(nav.sessionsPath == [.worktree(mac: "mbp", path: "/p/wt"), .chat(mac: "mbp", agentId: "a1")])
        #expect(nav.tree == .worktree(mac: "mbp", path: "/p/wt"))
        nav.show(.agent(mac: "mbp", agentId: "a1"), macs: [online, offline])
        #expect(nav.sessionsPath.count == 2, "the chat already on top isn't pushed twice")
    }

    @Test("a chat on another Mac opened from inside the app opens as a link from outside does")
    func showOtherMac() {
        let nav = Navigator()
        nav.select(mac: "d1")
        nav.sessionsPath = [.project(mac: "mbp", path: "/p")]
        nav.show(.agent(mac: "studio", agentId: "a2"), macs: [online, MacRef(id: "d2", serverId: "studio", online: true)])
        #expect(nav.macId == "d2")
        #expect(nav.sessionsPath == [.chat(mac: "studio", agentId: "a2")])
    }

    @Test("New Session is a screen on the stack, and the chat it starts takes its place, so Back skips it", arguments: [
        Route.newSession(mac: "mbp", project: "/p", place: "/p/wt", prompt: "Fix it"), .starting(mac: "mbp", requestId: "r-1"),
    ])
    func newSessionScreen(_ screen: Route) {
        let nav = Navigator()
        nav.select(mac: "d1")
        let old = Route.chat(mac: "mbp", agentId: "a1")
        nav.sessionsPath = [old]
        nav.push(screen)
        #expect(nav.sessionsPath == [old, screen])
        nav.show(.agent(mac: "mbp", agentId: "a2"), macs: [online])
        #expect(nav.sessionsPath == [old, .chat(mac: "mbp", agentId: "a2")])
    }

    @Test("a new session's screen isn't restored, as what was typed on it is gone")
    func newSessionNotRestored() throws {
        let nav = Navigator()
        nav.select(mac: "d1")
        nav.sessionsPath = [.project(mac: "mbp", path: "/p"), .newSession(mac: "mbp", project: "/p"), .starting(mac: "mbp", requestId: "r-1")]
        let back = Navigator()
        back.restore(try #require(nav.encoded()), macs: [online])
        #expect(back.sessionsPath == [.project(mac: "mbp", path: "/p")])
    }

    @Test("opening a chat already on the stack goes back to it rather than pushing it again")
    func pushGoesBack() {
        let nav = Navigator()
        let chat = Route.chat(mac: "mbp", agentId: "a1")
        nav.sessionsPath = [chat, .files(mac: "mbp", tree: "/p", dir: "", chat: "a1"), .file(mac: "mbp", tree: "/p", path: "a.rs", chat: "a1")]
        nav.push(chat)
        #expect(nav.sessionsPath == [chat])
        nav.push(.chat(mac: "mbp", agentId: "a2"))
        #expect(nav.sessionsPath == [chat, .chat(mac: "mbp", agentId: "a2")])
    }

    @Test("leaving a tree being deleted goes back past its screens and what was over them, and stops narrowing to it")
    func leaveTree() {
        let nav = Navigator()
        let tree = Route.worktree(mac: "mbp", path: "/p/wt")
        nav.sessionsPath = [.project(mac: "mbp", path: "/p"), tree, .pullRequest(mac: "mbp", tree: "/p/wt"), .chat(mac: "mbp", agentId: "a1")]
        nav.tree = tree
        nav.leave(tree: "/p/wt")
        #expect(nav.sessionsPath == [.project(mac: "mbp", path: "/p")])
        #expect(nav.tree == nil)

        nav.tree = .local(mac: "mbp", id: "l1")
        nav.sessionsPath = [.pullRequest(mac: "mbp", tree: "/p/wt")]
        nav.leave(tree: "/p/wt")
        #expect(nav.tree == .local(mac: "mbp", id: "l1"))
        #expect(nav.sessionsPath.isEmpty)
    }

    @Test("Show in chat from a sub-agent nested over its chat goes back to the chat")
    func showInChatGoesBack() {
        let nav = Navigator()
        let chat = Route.chat(mac: "mbp", agentId: "a1")
        nav.sessionsPath = [chat, .subAgent(mac: "mbp", agentId: "a1", callId: "c1"), .subAgent(mac: "mbp", agentId: "a1", callId: "c2")]
        nav.push(chat)
        #expect(nav.sessionsPath == [chat])
    }

    @Test("the chats on any stack are the ones whose stores stay")
    func chats() {
        let nav = Navigator()
        nav.sessionsPath = [.project(mac: "mbp", path: "/p"), .chat(mac: "mbp", agentId: "a1")]
        nav.settingsPath = [.chat(mac: "mbp", agentId: "a2")]
        #expect(nav.chats == ["a1", "a2"])
    }

    @Test("the iPhone puts Settings on its one stack, and the iPad takes it back as a section")
    func stackedSettings() {
        let nav = Navigator()
        let chat = Route.chat(mac: "mbp", agentId: "a1")
        nav.tab = .settings
        nav.sessionsPath = [chat]
        nav.settingsPath = [.pairing]
        nav.stackSettings()
        #expect(nav.tab == .sessions && nav.sessionsPath == [chat, .settings, .pairing] && nav.settingsPath.isEmpty)
        nav.unstackSettings()
        #expect(nav.tab == .settings && nav.sessionsPath == [chat] && nav.settingsPath == [.pairing])
    }

    @Test("a sub-agent restored on top of a stack keeps its chat's store")
    func subAgentKeepsItsChat() {
        let nav = Navigator()
        nav.sessionsPath = [.subAgent(mac: "mbp", agentId: "a1", callId: "c1")]
        #expect(nav.chats == ["a1"])
    }

    @Test("a restored chat of a session the Mac no longer lists is dropped with what was over it, once")
    func restoredChats() throws {
        let nav = Navigator()
        nav.select(mac: "d1")
        nav.sessionsPath = [.project(mac: "mbp", path: "/p"), .chat(mac: "mbp", agentId: "gone"), .file(mac: "mbp", tree: "/p", path: "a.rs")]
        let back = Navigator()
        back.restore(try #require(nav.encoded()), macs: [online])
        back.dropClosedChats(listed: ["kept"])
        #expect(back.sessionsPath == [.project(mac: "mbp", path: "/p")])
        back.sessionsPath = [.chat(mac: "mbp", agentId: "new")]
        back.dropClosedChats(listed: [])
        #expect(back.sessionsPath == [.chat(mac: "mbp", agentId: "new")], "only the restored place is checked")
    }

    @Test("a Mac is found by its device id before it has said hello")
    func byDeviceId() {
        let nav = Navigator()
        nav.open(.mac("d2"), macs: [online, MacRef(id: "d2", serverId: nil, online: false)])
        #expect(nav.macId == "d2")
    }

    @Test("a pair link asks for the pairing sheet")
    func pairLink() {
        let nav = Navigator()
        let url = URL(string: "anywhere://pair?v=1&h=1.2.3.4:4517&c=abcdefghijklmnopqrstuv")!
        nav.open(.pair(url), macs: [])
        #expect(nav.pairing?.link == url)
    }

    @Test("switching Macs clears their stacks but keeps Settings'")
    func switching() {
        let nav = Navigator()
        nav.select(mac: "d1")
        nav.sessionsPath = [.chat(mac: "mbp", agentId: "a1")]
        nav.settingsPath = [.settings]
        nav.select(mac: "d1")
        #expect(!nav.sessionsPath.isEmpty, "selecting the same Mac keeps its place")
        nav.select(mac: "d2")
        #expect(nav.sessionsPath.isEmpty)
        #expect(nav.settingsPath == [.settings])
    }

    @Test("switching Macs, or a link to a chat, widens the sessions list from the tree it was narrowed to")
    func tree() {
        let nav = Navigator()
        nav.select(mac: "d1")
        nav.tree = .worktree(mac: "mbp", path: "/p/wt")
        nav.select(mac: "d1")
        #expect(nav.tree == .worktree(mac: "mbp", path: "/p/wt"))
        nav.select(mac: "d2")
        #expect(nav.tree == nil)
        nav.tree = .local(mac: "studio", id: "l1")
        nav.open(.agent(mac: "studio", agentId: "a2"), macs: [online, offline])
        #expect(nav.tree == nil)
    }

    @Test("the selection falls to the first Mac when none is selected or the selected one is forgotten")
    func keepsSelection() {
        let nav = Navigator()
        nav.keepSelection([online, offline])
        #expect(nav.macId == "d1")
        nav.select(mac: "d2")
        nav.keepSelection([online])
        #expect(nav.macId == "d1")
        nav.keepSelection([])
        #expect(nav.macId == nil)
    }

    @Test("the place survives encoding for state restoration, unless its Mac is gone")
    func restoration() throws {
        let nav = Navigator()
        nav.select(mac: "d2")
        nav.tab = .settings
        nav.sessionsPath = [.chat(mac: "studio", agentId: "a1")]
        nav.tree = .worktree(mac: "studio", path: "/p/wt")
        let data = try #require(nav.encoded())

        let back = Navigator()
        back.restore(data, macs: [online, offline])
        #expect(back.saved == nav.saved)

        let gone = Navigator()
        gone.restore(data, macs: [online])
        #expect(gone.macId == "d1")
        #expect(gone.sessionsPath.isEmpty)
        #expect(gone.tree == nil)
        #expect(gone.tab == .settings)
    }

    @Test("picking a worktree opens its newest chat in place of the last one's")
    func aWorktreeOpensItsNewestChat() {
        let nav = Navigator()
        nav.select(place: .worktree(mac: "mbp", path: "/a"), chats: [.chat(mac: "mbp", agentId: "a1"), .chat(mac: "mbp", agentId: "a2")])
        #expect(nav.sessionsPath == [.chat(mac: "mbp", agentId: "a1")])
        nav.select(place: .worktree(mac: "mbp", path: "/b"), chats: [.chat(mac: "mbp", agentId: "b1")])
        #expect(nav.sessionsPath == [.chat(mac: "mbp", agentId: "b1")])
    }

    @Test("a worktree with no sessions clears the chat rather than showing another's")
    func anEmptyWorktreeClearsTheChat() {
        let nav = Navigator()
        nav.select(place: .worktree(mac: "mbp", path: "/a"), chats: [.chat(mac: "mbp", agentId: "a1")])
        nav.select(place: .worktree(mac: "mbp", path: "/b"), chats: [])
        #expect(nav.sessionsPath.isEmpty)
    }

    @Test("going back to a worktree shows what it last showed, unless that chat has closed")
    func aWorktreeKeepsWhatItShowed() {
        let (a, b) = (Route.worktree(mac: "mbp", path: "/a"), Route.worktree(mac: "mbp", path: "/b"))
        let (older, newest) = (Route.chat(mac: "mbp", agentId: "older"), Route.chat(mac: "mbp", agentId: "newest"))
        let nav = Navigator()
        nav.select(place: a, chats: [newest, older])
        nav.setPath([older], for: .sessions)
        nav.select(place: b, chats: [])
        nav.select(place: a, chats: [newest, older])
        #expect(nav.sessionsPath == [older])
        nav.select(place: b, chats: [])
        nav.select(place: a, chats: [newest])
        #expect(nav.sessionsPath == [newest])
    }

    @Test("a worktree's chat that is already open stays when the worktree is picked")
    func anOpenChatStaysWhenItsWorktreeIsPicked() {
        let (first, second) = (Route.chat(mac: "mbp", agentId: "a1"), Route.chat(mac: "mbp", agentId: "a2"))
        let nav = Navigator()
        nav.setPath([second], for: .sessions)
        nav.select(place: .worktree(mac: "mbp", path: "/a"), chats: [first, second])
        #expect(nav.sessionsPath == [second])
    }

    @Test("a worktree keeps what it showed across a switch to another Mac and back")
    func aWorktreeKeepsItsChatAcrossMacs() {
        let a = Route.worktree(mac: "mbp", path: "/a")
        let (older, newest) = (Route.chat(mac: "mbp", agentId: "older"), Route.chat(mac: "mbp", agentId: "newest"))
        let nav = Navigator()
        nav.select(mac: "d1")
        nav.select(place: a, chats: [newest, older])
        nav.setPath([older], for: .sessions)
        nav.select(mac: "d2")
        nav.select(mac: "d1")
        nav.select(place: a, chats: [newest, older])
        #expect(nav.sessionsPath == [older])
    }

    @Test("picking the Mac's own Sessions leaves the chat open")
    func sessionsLeavesTheChatOpen() {
        let nav = Navigator()
        nav.select(place: .worktree(mac: "mbp", path: "/a"), chats: [.chat(mac: "mbp", agentId: "a1")])
        nav.select(place: nil, chats: [])
        #expect(nav.tree == nil)
        #expect(nav.sessionsPath == [.chat(mac: "mbp", agentId: "a1")])
    }
}

@Suite("Held link row")
struct HeldLinkRowTests {
    @Test("a held chat link names its session and its Mac, or just the Mac before the session is known")
    func text() {
        #expect(HeldLinkRow.text(session: "Fix the build", mac: "Studio") == "Opening Fix the build when Studio connects…")
        #expect(HeldLinkRow.text(session: nil, mac: "Studio") == "Opening the session when Studio connects…")
    }
}

@Suite("Mac switcher")
struct MacSwitcherTests {
    @Test("each Mac in the menu shows its Up next count and how its link reads")
    func detail() {
        #expect(MacMenu.detail(upNext: 2, reachability: .online) == "2 up next · Connected")
        #expect(MacMenu.detail(upNext: 0, reachability: .reconnecting) == "Reconnecting…")
    }

    @Test("the Mac is dotted only when a Mac other than the selected one has sessions up next")
    func othersWaiting() {
        #expect(OtherMacs.waiting(["d1": 0, "d2": 3], selected: "d1"))
        #expect(!OtherMacs.waiting(["d1": 4, "d2": 0], selected: "d1"))
        #expect(!OtherMacs.waiting([:], selected: nil))
    }
}

@Suite("Selected Mac")
@MainActor
struct SelectedHostTests {
    @Test("opening a chat on another machine keeps All machines selected through Back and restoration")
    func allMachines() throws {
        let app = AppModel()
        for ref in [online, offline] {
            app.add(Credentials(host: "localhost", deviceToken: "t", deviceId: ref.id, macName: ref.id, clientId: "c", serverId: ref.serverId), start: false)
        }
        let nav = Navigator()
        nav.select(mac: online.id)
        nav.tree = .worktree(mac: "mbp", path: "/p")
        MacMenu.macSwitch(app: app, navigator: nav).selectAll()
        #expect(nav.allMachines && nav.tree == nil)
        #expect(MacMenu.macSwitch(app: app, navigator: nav).macs.map(\.current) == [false, false])
        let chat = Route.chat(mac: "studio", agentId: "a1")
        nav.openFromHome(chat, in: app)
        #expect(nav.allMachines && nav.macId == offline.id && nav.sessionsPath == [chat])
        let restored = Navigator()
        restored.restore(try #require(nav.encoded()), macs: [online, offline])
        #expect(restored.allMachines && restored.macId == offline.id && restored.selectedSession == chat)
        restored.setPath([], for: .sessions)
        #expect(restored.allMachines)
        restored.select(mac: offline.id)
        #expect(!restored.allMachines && restored.macId == offline.id)
    }

    @Test("the navigator's Mac is the host with its device id, and none while nothing is selected")
    func host() {
        let app = AppModel()
        for id in ["d1", "d2"] {
            app.add(Credentials(host: "100.64.0.1:4517", deviceToken: "t", deviceId: id, macName: id, clientId: "c"), start: false)
        }
        let nav = Navigator()
        #expect(nav.homeHost(in: app) == nil)
        nav.select(mac: "d2")
        #expect(nav.homeHost(in: app)?.id == "d2")
    }
}
