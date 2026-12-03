import Client
import Foundation
import Testing
import Wire
@testable import Stores

private let now = Date(timeIntervalSince1970: 1_800_000_000)

private func machine(
    _ hostId: String, _ route: CloudRoute?, os: String? = nil, seen: TimeInterval? = nil, addresses: [String] = ["127.0.0.1:9"]
) -> CloudMachine {
    CloudMachine(hostId: hostId, name: hostId, publicKey: "pk", addresses: addresses, os: os, lastSeenAt: seen.map { now.addingTimeInterval(-$0) }, route: route)
}

@Suite("How a machine reads")
struct CloudMachineStatusTests {
    @Test("a machine on a live link reads Connected, and how it is reached")
    func connected() {
        #expect(CloudMachineStatus(machine("a", .network), connected: true, now: now).text == "Connected · On your network")
        #expect(CloudMachineStatus(machine("a", .relay), connected: true, now: now).text == "Connected · Zoes relay")
        #expect(CloudMachineStatus(machine("a", .relay), connected: true, now: now).tone == .connected)
    }

    @Test("one without a live link says when the account last saw it, however the api lists it")
    func lastSeen() {
        let idle = CloudMachineStatus(machine("a", .network, seen: 3 * 3600 + 20), connected: false, now: now)
        #expect(idle.text == "Last seen 3h · On your network" && idle.tone == .idle)
        #expect(CloudMachineStatus(machine("a", .relay, seen: 5 * 60), connected: false, now: now).text == "Last seen 5m · Zoes relay")
        #expect(CloudMachineStatus(machine("a", .network, seen: 2 * 86400), connected: false, now: now).text == "Last seen 2d · On your network")
        #expect(CloudMachineStatus(machine("a", .network, seen: 10), connected: false, now: now).text == "Last seen just now · On your network")
        #expect(CloudMachineStatus(machine("a", .network), connected: false, now: now).text == "Not connected · On your network")
    }

    @Test("a machine with no route says to choose one, whatever else is known of it")
    func unset() {
        let status = CloudMachineStatus(machine("a", nil, seen: 60), connected: true, now: now)
        #expect(status.text == "Choose how to reach it" && status.tone == .unset)
    }

    @Test("the card adds the os and, on a live link that knows them, the sessions")
    func detail() {
        let mac = machine("a", .network, os: "macOS 15.1", seen: 3 * 3600)
        #expect(CloudMachineStatus(detail: mac, connected: true, sessions: 3, now: now).text == "Connected · macOS 15.1 · 3 sessions")
        #expect(CloudMachineStatus(detail: mac, connected: true, sessions: 1, now: now).text == "Connected · macOS 15.1 · 1 session")
        #expect(CloudMachineStatus(detail: mac, connected: true, sessions: nil, now: now).text == "Connected · macOS 15.1")
        #expect(CloudMachineStatus(detail: mac, connected: false, sessions: 3, now: now).text == "Last seen 3h · macOS 15.1")
        #expect(CloudMachineStatus(detail: machine("a", nil), connected: false, sessions: nil, now: now).text == "Not connected")
    }
}

@Suite("Both relay slots are held")
struct RelayFullPromptTests {
    private let studio = machine("studio-mini", .relay)
    private let imac = machine("home-imac", .relay)
    private let office = machine("office-mini", .network)
    private let devbox = machine("devbox-2", .relay)

    @Test("when the app knew both slots were held, it asks which machine gives its slot up, and Move waits for the pick")
    func inUse() {
        var prompt = RelayFullPrompt(machine: office, known: ["studio-mini", "home-imac"], holders: [studio, imac])
        #expect(prompt.title == "Both relay slots are in use")
        #expect(prompt.message == "Move the relay from one machine to office-mini, or reach office-mini on your network.")
        #expect(!prompt.canMove)
        prompt.pick("home-imac")
        #expect(prompt.message == "Move the relay from home-imac to office-mini, or reach office-mini on your network.")
        #expect(prompt.movedNote == "home-imac shows Not reached until you choose how to reach it.")
        #expect(prompt.canMove && prompt.from == imac)
        prompt.pick("office-mini")
        #expect(prompt.picked == "home-imac")
    }

    @Test("when a slot looked free but another device took it, the title and body say so, and name the machine it moved")
    func justTaken() {
        let prompt = RelayFullPrompt(machine: office, known: ["home-imac"], holders: [imac, devbox])
        #expect(prompt.title == "Both relay slots were just taken")
        #expect(prompt.message == "Another device on your account just moved devbox-2 to the Zoes relay. office-mini is still on your network.")
        #expect(prompt.holders == [imac, devbox] && !prompt.canMove)
        #expect(prompt.movedNote == "The machine you move it from shows Not reached until you choose how to reach it.")
    }

    @Test("two machines taken at once are both named, and holders that were already known are not")
    func bothTaken() {
        let both = RelayFullPrompt(machine: office, known: [], holders: [imac, devbox])
        #expect(both.message.contains("just moved home-imac and devbox-2 to the Zoes relay"))
        #expect(RelayFullPrompt(machine: office, known: ["home-imac", "devbox-2"], holders: [imac, devbox]).title == "Both relay slots are in use")
    }
}

@Suite("Cloud machines and their routes")
@MainActor
struct AppModelRouteTests {
    @Test("a machine with no route isn't dialled, and one on the relay still is, directly")
    func dialsOnlyChosen() {
        let app = AppModel(cloud: .preview(machines: []))
        app.syncCloud([machine("a", nil), machine("b", .relay), machine("c", .network)])
        defer { app.syncCloud([]) }
        #expect(app.hosts.map(\.id) == ["cloud:b", "cloud:c"])
    }

    @Test("a route chosen for a machine dials it, and one taken away stops dialling it")
    func routeComesAndGoes() {
        let app = AppModel(cloud: .preview(machines: []))
        defer { app.syncCloud([]) }
        app.syncCloud([machine("a", nil)])
        #expect(app.hosts.isEmpty)
        app.syncCloud([machine("a", .network)])
        #expect(app.hosts.map(\.id) == ["cloud:a"])
        app.syncCloud([machine("a", nil)])
        #expect(app.hosts.isEmpty)
    }

    @Test("a machine whose route, os or last seen changed keeps its link")
    func keepsLink() {
        let app = AppModel(cloud: .preview(machines: []))
        defer { app.syncCloud([]) }
        app.syncCloud([machine("a", .network)])
        let host = app.hosts[0]
        app.syncCloud([machine("a", .relay, os: "macOS 15.1", seen: 5)])
        #expect(app.hosts.first === host)
        app.syncCloud([machine("a", .network, os: "macOS 15.2", seen: 50)])
        #expect(app.hosts.first === host)
    }

    @Test("a machine reads Connected from the link this phone holds to it, dialled or QR-paired, and not from the api")
    func liveLink() {
        let vault = MemoryVault([Credentials(host: "100.64.0.1:4517", deviceToken: "t", deviceId: "qr1", macName: "Studio", clientId: "c", hostId: "h1")])
        let app = AppModel(vault: vault, cloud: .preview(machines: []))
        app.add(try! vault.all()[0], start: false)
        let paired = machine("h1", .network, seen: 5)
        let dialled = machine("h2", .relay, os: "macOS 15.1", seen: 5)
        #expect(app.status(of: paired).text == "Last seen just now · On your network")
        app.hosts[0].apply([.connected(HelloOk(serverId: "studio", hostname: "Studio", protocolVersion: 3, hostId: "h1"))])
        #expect(app.status(of: paired).text == "Connected · On your network")

        app.previewLink(of: dialled, events: [.connected(HelloOk(serverId: "mini", hostname: "Mini", protocolVersion: 3, hostId: "h2"))])
        #expect(app.isCloud("cloud:h2"))
        #expect(app.status(of: dialled).text == "Connected · Zoes relay")
        #expect(app.detail(of: dialled).text == "Connected · macOS 15.1")
    }
}

private func listed(_ machines: [CloudMachine], used: Int) -> String {
    let items = machines.map {
        #"{"host_id":"\#($0.hostId)","device_id":"d","name":"\#($0.name)","public_key":"pk","addresses":[],"route":\#($0.route.map { "\"\($0.rawValue)\"" } ?? "null")}"#
    }
    return #"{"machines":[\#(items.joined(separator: ","))],"relay":{"used":\#(used),"limit":2}}"#
}

@Suite("Choosing how a machine is reached", .serialized)
@MainActor
struct CloudChooseTests {
    private func signedIn(_ api: @escaping @Sendable (String, String, String) -> (Int, String)) async -> CloudAccount {
        RouteAPI.start(api)
        let account = CloudAccount(
            api: CloudAPI(base: URL(string: "https://api.example.test")!),
            store: MemoryCloudSession(CloudSession(refreshToken: "r", deviceId: "d", clientId: "c")), session: RouteAPI.session())
        await account.refresh()
        return account
    }

    @Test("a free slot is asked for with PUT, and the list it answers replaces the account's")
    func takesFreeSlot() async {
        let office = machine("office-mini", .network)
        let account = await signedIn { method, path, body in
            switch (method, path) {
            case ("POST", "/token"): (200, #"{"access_token":"a.b.c","expires_in":900}"#)
            case ("GET", "/account"): (200, #"{"login":"lena-okafor","provider":"github","created_at":"2026-12-02T00:00:00Z"}"#)
            case ("PUT", _): (200, #"{"machines":[{"host_id":"office-mini","device_id":"d","name":"office-mini","public_key":"pk","addresses":[],"route":"relay"}],"relay":{"used":1,"limit":2}}"#)
            default: (200, #"{"machines":[{"host_id":"office-mini","device_id":"d","name":"office-mini","public_key":"pk","addresses":[],"route":"network"}],"relay":{"used":0,"limit":2}}"#)
            }
        }
        #expect(account.profile == CloudProfile(login: "lena-okafor", provider: "github"))
        #expect(account.machines.map(\.route) == [.network])
        #expect(await account.choose(.relay, for: office) == .done)
        #expect(RouteAPI.seen.last == #"PUT /machines/office-mini/route {"route":"relay"}"#)
        #expect(account.machines.map(\.route) == [.relay] && account.relay == RelayUsage(used: 1))
        #expect(account.choosing == nil)
    }

    @Test("with both slots known to be held, asking for one answers with the prompt and never calls the api")
    func knowsItIsFull() async {
        let held = [machine("studio-mini", .relay), machine("home-imac", .relay), machine("office-mini", .network)]
        let account = await signedIn { method, path, _ in
            method == "POST" ? (200, #"{"access_token":"a.b.c","expires_in":900}"#) : (200, listed(held, used: 2))
        }
        let before = RouteAPI.seen.count
        guard case .full(let prompt) = await account.choose(.relay, for: held[2]) else {
            Issue.record("no prompt")
            return
        }
        #expect(prompt.title == "Both relay slots are in use" && prompt.holders.map(\.hostId) == ["studio-mini", "home-imac"])
        #expect(RouteAPI.seen.count == before)
    }

    @Test("a 409 when a slot looked free is the other device's doing: fresh list, and the one it took is named")
    func raceLost() async {
        let before = [machine("home-imac", .relay), machine("office-mini", .network), machine("devbox-2", .network)]
        let after = [machine("home-imac", .relay), machine("office-mini", .network), machine("devbox-2", .relay)]
        let account = await signedIn { method, path, _ in
            switch (method, path) {
            case ("POST", "/token"): (200, #"{"access_token":"a.b.c","expires_in":900}"#)
            case ("PUT", _): (409, #"{"error":"relay_full","relay":["home-imac","devbox-2"]}"#)
            default: (200, listed(RouteAPI.seen.contains { $0.hasPrefix("PUT") } ? after : before, used: RouteAPI.seen.contains { $0.hasPrefix("PUT") } ? 2 : 1))
            }
        }
        guard case .full(let prompt) = await account.choose(.relay, for: before[1]) else {
            Issue.record("no prompt")
            return
        }
        #expect(prompt.title == "Both relay slots were just taken")
        #expect(prompt.message == "Another device on your account just moved devbox-2 to the Zoes relay. office-mini is still on your network.")
        #expect(prompt.holders.map(\.hostId) == ["home-imac", "devbox-2"])
        #expect(account.relay.isFull && account.machines.first { $0.hostId == "devbox-2" }?.route == .relay)
    }

    @Test("moving the relay sends the machine to take the slot from, and a refusal leaves the account as it was")
    func moves() async {
        let held = [machine("studio-mini", .relay), machine("home-imac", .relay), machine("office-mini", .network)]
        let account = await signedIn { method, path, body in
            switch (method, path) {
            case ("POST", "/token"): (200, #"{"access_token":"a.b.c","expires_in":900}"#)
            case ("PUT", _) where body.contains(#""from":"home-imac""#):
                (200, listed([held[0], machine("home-imac", nil), machine("office-mini", .relay)], used: 2))
            case ("PUT", _): (500, "")
            default: (200, listed(held, used: 2))
            }
        }
        #expect(await account.choose(.network, for: held[2]) == .failed)
        #expect(account.failure != nil && account.machines.map(\.route) == [.relay, .relay, .network])
        #expect(await account.choose(.relay, for: held[2], from: "home-imac") == .done)
        #expect(RouteAPI.seen.last?.contains(#""from":"home-imac""#) == true)
        #expect(account.machines.map(\.route) == [.relay, nil, .relay])
    }

    @Test("a sign-in page closed before it ends leaves the account signed out, and one that ends signs in")
    func signIn() async {
        let account = CloudAccount(api: CloudAPI(base: URL(string: "https://api.example.test")!), store: MemoryCloudSession(), session: RouteAPI.session())
        struct Closed: Error {}
        await account.signIn(.google, deviceName: "iPhone") { _ in throw Closed() }
        #expect(account.state == .signedOut)
        var asked: URL?
        RouteAPI.start { method, path, _ in
            switch (method, path) {
            case ("POST", "/auth/exchange"): (200, #"{"refresh_token":"r2","device_id":"d2"}"#)
            case ("POST", "/token"): (200, #"{"access_token":"a.b.c","expires_in":900}"#)
            default: (200, #"{"machines":[]}"#)
            }
        }
        await account.signIn(.apple, deviceName: "iPhone") {
            asked = $0
            return URL(string: "zoes://auth?code=c1")!
        }
        #expect(asked?.path() == "/auth/apple" && account.state == .signedIn)
    }
}

final class RouteAPI: URLProtocol, @unchecked Sendable {
    private static let lock = NSLock()
    nonisolated(unsafe) private static var answer: (@Sendable (String, String, String) -> (Int, String))?
    nonisolated(unsafe) private static var requests: [String] = []

    static func start(_ answer: @escaping @Sendable (String, String, String) -> (Int, String)) {
        lock.withLock {
            Self.answer = answer
            requests = []
        }
    }

    static var seen: [String] { lock.withLock { requests } }

    static func session() -> URLSession {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.protocolClasses = [RouteAPI.self]
        return URLSession(configuration: configuration)
    }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let method = request.httpMethod ?? ""
        let path = request.url?.path ?? ""
        let body = String(decoding: request.httpBodyStream.map(Self.read) ?? Data(), as: UTF8.self)
        let answer = Self.lock.withLock {
            Self.requests.append(method == "PUT" ? "\(method) \(path) \(body)" : "\(method) \(path)")
            return Self.answer
        }
        let (status, json) = answer?(method, path, body) ?? (500, "")
        let response = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: nil, headerFields: nil)!
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: Data(json.utf8))
        client?.urlProtocolDidFinishLoading(self)
    }

    override func stopLoading() {}

    private static func read(_ stream: InputStream) -> Data {
        stream.open()
        defer { stream.close() }
        var data = Data()
        var buffer = [UInt8](repeating: 0, count: 1024)
        while stream.hasBytesAvailable {
            let n = stream.read(&buffer, maxLength: buffer.count)
            if n <= 0 { break }
            data.append(buffer, count: n)
        }
        return data
    }
}
