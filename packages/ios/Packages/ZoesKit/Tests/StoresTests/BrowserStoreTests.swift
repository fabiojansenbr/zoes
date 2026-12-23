import Client
import Fixtures
import Foundation
import Loopback
import Testing
import Wire
@testable import Stores

/// Runs the page's commands as the tab's screen would, answering what it's told to.
@MainActor
private final class Page: BrowserDriver {
    var ran: [String] = []
    var answer: Result<JSONValue, BrowserRefusal> = .success(.object(["ok": .bool(true)]))
    /// Holds each command until let go, to cancel it partway.
    var hold: CheckedContinuation<Void, Never>?
    var holding = false

    func run(_ tool: String, _ args: JSONValue) async -> Result<JSONValue, BrowserRefusal> {
        ran.append(tool)
        if holding { await withCheckedContinuation { hold = $0 } }
        if Task.isCancelled { return .failure(BrowserRefusal("Browser request canceled")) }
        return answer
    }
}

@MainActor
private final class Phone {
    var replies: [(id: String, reply: ClientMessage.BrowserResult.Reply)] = []
    var onScreen: Set<String> = ["a1"]
    var clock = Date(timeIntervalSince1970: 1_000)
    lazy var store = BrowserStore(
        reply: { [unowned self] in replies.append(($0, $1)) }, shows: { [unowned self] in onScreen.contains($0) }, now: { [unowned self] in clock },
        showWithin: .milliseconds(200))

    func send(_ id: String, _ tool: String, _ args: JSONValue = .object([:]), agent: String = "a1") {
        store.handle(id: id, BrowserRequest(agentId: agent, tool: tool, args: args, deadline: 2_000_000))
    }

    func answered(_ id: String) async -> ClientMessage.BrowserResult.Reply? {
        for _ in 0..<400 {
            if let reply = replies.first(where: { $0.id == id }) { return reply.reply }
            try? await Task.sleep(for: .milliseconds(5))
        }
        return nil
    }
}

private let google: JSONValue = .object(["url": .string("https://www.google.com/")])

@Suite("Agent browser on the phone")
@MainActor
struct BrowserStoreTests {
    @Test("an open makes the chat's tab, which runs it once its screen is up, and the next command goes to the same page")
    func opens() async {
        let phone = Phone()
        phone.send("r1", "browser_open", google)
        for _ in 0..<100 where phone.store.tab("a1") == nil { try? await Task.sleep(for: .milliseconds(2)) }
        let tab = try! #require(phone.store.tab("a1"))
        #expect(tab.url.absoluteString == "https://www.google.com/")
        let page = Page()
        phone.store.attach(page, to: tab)
        #expect(await phone.answered("r1") == .value(.object(["ok": .bool(true)])))
        phone.send("r2", "browser_snapshot")
        #expect(await phone.answered("r2") != nil)
        #expect(page.ran == ["browser_open", "browser_snapshot"])
    }

    @Test("a chat that isn't on screen, or a page on the phone itself, opens nothing")
    func refusesOffScreen() async {
        let phone = Phone()
        phone.onScreen = []
        phone.send("r1", "browser_open", google)
        #expect(await phone.answered("r1")?.error == BrowserStore.notShown)
        #expect(phone.store.tab("a1") == nil)
        phone.onScreen = ["a1"]
        for url in ["http://localhost:5173/", "http://127.0.0.1:3000", "http://[::1]/"] {
            phone.send(url, "browser_open", .object(["url": .string(url)]))
            #expect(await phone.answered(url)?.error == BrowserStore.loopback, "\(url)")
        }
        phone.send("file", "browser_open", .object(["url": .string("file:///etc/hosts")]))
        #expect(await phone.answered("file")?.error == "Only HTTP(S) without credentials is supported")
        #expect(phone.store.tab("a1") == nil)
    }

    @Test("a command before any open, a recording and private input are refused in words the agent can act on")
    func refusesWhatThePhoneCantDo() async {
        let phone = Phone()
        phone.send("r1", "browser_snapshot")
        // pocketd forgets which app had the tab on exactly these words.
        #expect(await phone.answered("r1")?.error == "Use browser_open first")
        phone.send("r2", "browser_record", .object(["action": .string("start")]))
        #expect(await phone.answered("r2")?.error?.contains("Recording isn't available") == true)
        phone.send("r3", "request_secret")
        #expect(await phone.answered("r3")?.error?.contains("type it on the page") == true)
    }

    @Test("a screen that never comes up closes the tab and says so")
    func screenNeverShows() async {
        let phone = Phone()
        phone.send("r1", "browser_open", google)
        let reply = await phone.answered("r1")
        #expect(reply?.error?.contains("couldn't show the browser") == true)
        #expect(phone.store.tab("a1") == nil)
    }

    @Test("stop closes the tab, and the user closing it ends the command under way")
    func stopsAndCloses() async {
        let phone = Phone()
        phone.send("r1", "browser_open", google)
        for _ in 0..<100 where phone.store.tab("a1") == nil { try? await Task.sleep(for: .milliseconds(2)) }
        let page = Page()
        phone.store.attach(page, to: phone.store.tab("a1")!)
        _ = await phone.answered("r1")
        phone.send("r2", "browser_stop")
        #expect(await phone.answered("r2") == .value(.object(["stopped": .bool(true)])))
        #expect(phone.store.tab("a1") == nil)

        phone.send("r3", "browser_open", google)
        for _ in 0..<100 where phone.store.tab("a1") == nil { try? await Task.sleep(for: .milliseconds(2)) }
        let tab = phone.store.tab("a1")!
        page.holding = true
        phone.store.attach(page, to: tab)
        for _ in 0..<100 where page.hold == nil { try? await Task.sleep(for: .milliseconds(2)) }
        phone.store.close(tab)
        page.hold?.resume()
        #expect(await phone.answered("r3")?.error == "Browser request canceled")
        #expect(phone.store.tab("a1") == nil)
    }

    @Test("a cancel stops the command with its id, which still gets its one answer, and one command runs at a time")
    func cancels() async {
        let phone = Phone()
        phone.send("r1", "browser_open", google)
        for _ in 0..<100 where phone.store.tab("a1") == nil { try? await Task.sleep(for: .milliseconds(2)) }
        let page = Page()
        phone.store.attach(page, to: phone.store.tab("a1")!)
        _ = await phone.answered("r1")
        page.holding = true
        phone.send("r2", "browser_act", .object(["action": .string("click"), "ref": .string("x-1")]))
        for _ in 0..<100 where page.hold == nil { try? await Task.sleep(for: .milliseconds(2)) }
        phone.send("r3", "browser_snapshot")
        #expect(await phone.answered("r3")?.error == "Wait for this chat's browser request to finish")
        phone.send("other", "browser_cancel")
        phone.send("r2", "browser_cancel")
        page.hold?.resume()
        #expect(await phone.answered("r2")?.error == "Browser request canceled")
        #expect(phone.replies.filter { $0.id == "r2" }.count == 1)
        #expect(phone.store.tab("a1") != nil)
    }

    @Test("a request past its deadline is refused")
    func expires() async {
        let phone = Phone()
        phone.clock = Date(timeIntervalSince1970: 3_000)
        phone.send("r1", "browser_open", google)
        #expect(await phone.answered("r1")?.error == "Browser request expired")
    }

    @Test("pocketd's request reaches the phone's browser and its answer goes back under the request's id")
    func overTheSocket() async throws {
        let open = ServerFrame(id: "QZ7", .browserRequest(BrowserRequest(agentId: "a1", tool: "browser_open", args: google, deadline: Int64.max / 2)))
        let server = try await TestServer { peer, frame in
            guard case .hello = frame.message else { return }
            peer.send(ServerFrame(id: frame.id, .helloOk(Sample.hello)))
            peer.send(open)
        }
        defer { server.stop() }
        let connection = DaemonConnection(config: .init(host: server.host, token: "t", clientId: "c"))
        let h = HostModel(credentials: Credentials(host: server.host, deviceToken: "t", deviceId: "d1", macName: "Mac", clientId: "c"), connection: connection)
        h.start()
        defer { h.stop() }
        for _ in 0..<200 where h.link != .online { try await Task.sleep(for: .milliseconds(5)) }
        let hello = server.received.compactMap { if case .hello(let m) = $0.message { m } else { nil } }.first
        #expect(hello?.caps?.contains(Caps.browser) == true)
        let results = { server.received.compactMap { frame in if case .browserResult(let r) = frame.message { (frame.id, r) } else { nil } } }
        for _ in 0..<400 where results().isEmpty { try await Task.sleep(for: .milliseconds(5)) }
        // The chat isn't open on this phone, so its tab can't show.
        #expect(results().map(\.0) == ["QZ7"])
        #expect(results().first?.1.result.error == BrowserStore.notShown)
    }
}

@Suite("Who steers the phone's tab")
@MainActor
struct BrowserSteerTests {
    private func at(_ url: String) -> BrowserSteer {
        let s = BrowserSteer()
        s.start()
        s.open(URL(string: url)!)
        #expect(s.allows(URL(string: url)!))
        s.arrive(URL(string: url)!)
        return s
    }

    @Test("a link leads to any website, and only web pages without credentials open")
    func links() {
        let s = at("https://www.google.com/search?q=zoes.dev")
        for url in ["https://zoes.dev/", "http://example.org", "https://example.org:8443/"] {
            #expect(s.allows(URL(string: url)!), "\(url)")
        }
        for url in ["file:///tmp/a", "javascript:alert(1)", "https://foo@example.org", "about:blank", "tel:123"] {
            #expect(!s.allows(URL(string: url)!), "\(url)")
        }
    }

    @Test("a website can't lead the tab to a local server, but the user's own touch can")
    func localServers() {
        let s = at("https://example.org")
        for url in ["http://localhost:3000", "http://127.0.0.1", "http://192.168.0.1", "http://[::1]/", "http://router/", "http://mac.local:8080"] {
            #expect(!s.allows(URL(string: url)!), "\(url)")
        }
        #expect(s.blocked()?.contains("a local address this tab hasn't opened") == true)
        #expect(s.blocked() == nil)
        s.touch()
        #expect(s.allows(URL(string: "http://192.168.0.1")!))
        let opened = at("http://192.168.1.20:5173/")
        #expect(opened.allows(URL(string: "http://192.168.1.20:5173/login")!))
    }

    @Test("what the user does holds the agent back until it looks, and handing the page back counts as doing something")
    func user() {
        var clock = ContinuousClock.now
        let s = BrowserSteer { clock }
        s.start()
        s.heard()
        #expect(s.unseen && s.userBusy)
        clock += .seconds(3)
        #expect(!s.userBusy)
        s.see(s.acts)
        #expect(!s.unseen)
        s.take(true)
        #expect(s.taken)
        s.take(false)
        #expect(!s.taken && s.unseen)
        s.stop()
        s.heard()
        #expect(!s.unseen)
    }

    @Test("local addresses are told apart by name, and the phone's own by loopback")
    func addresses() {
        for url in ["http://10.0.0.2", "http://172.20.1.1", "http://100.100.1.1", "http://[fd00::1]/", "http://box.ts.net", "http://printer.lan"] {
            #expect(BrowserAddress.isLocal(URL(string: url)!), "\(url)")
        }
        for url in ["https://www.google.com", "http://8.8.8.8", "http://172.32.0.1"] {
            #expect(!BrowserAddress.isLocal(URL(string: url)!), "\(url)")
        }
        #expect(BrowserAddress.isLoopback(URL(string: "http://app.localhost:3000")!))
        #expect(!BrowserAddress.isLoopback(URL(string: "http://192.168.1.20:3000")!))
        #expect(BrowserAddress.origin(URL(string: "HTTPS://Example.org:443/a")!) == "https://example.org")
    }
}
