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
    @Test("a machine on a live link reads Connected, whatever its route")
    func connected() {
        #expect(CloudMachineStatus(machine("a", .network), connected: true, now: now).text == "Connected")
        #expect(CloudMachineStatus(machine("a", nil), connected: true, now: now).text == "Connected")
        #expect(CloudMachineStatus(machine("a", .relay), connected: true, now: now).tone == .connected)
    }

    @Test("one without a live link says when the account last saw it, however the api lists it")
    func lastSeen() {
        let idle = CloudMachineStatus(machine("a", .network, seen: 3 * 3600 + 20), connected: false, now: now)
        #expect(idle.text == "Last seen 3h" && idle.tone == .idle)
        #expect(CloudMachineStatus(machine("a", .relay, seen: 5 * 60), connected: false, now: now).text == "Last seen 5m")
        #expect(CloudMachineStatus(machine("a", .network, seen: 2 * 86400), connected: false, now: now).text == "Last seen 2d")
        #expect(CloudMachineStatus(machine("a", nil, seen: 10), connected: false, now: now).text == "Last seen just now")
        #expect(CloudMachineStatus(machine("a", .network), connected: false, now: now).text == "Not connected")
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

@Suite("Cloud machines and their routes")
@MainActor
struct AppModelRouteTests {
    @Test("every machine on the account is dialled, whatever its route")
    func dialsEvery() {
        let app = AppModel(cloud: .preview(machines: []))
        app.syncCloud([machine("a", nil), machine("b", .relay), machine("c", .network)])
        defer { app.syncCloud([]) }
        #expect(app.hosts.map(\.id) == ["cloud:a", "cloud:b", "cloud:c"])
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
        #expect(app.status(of: paired).text == "Last seen just now")
        app.hosts[0].apply([.connected(HelloOk(serverId: "studio", hostname: "Studio", protocolVersion: 3, hostId: "h1"))])
        #expect(app.status(of: paired).text == "Connected")

        app.previewLink(of: dialled, events: [.connected(HelloOk(serverId: "mini", hostname: "Mini", protocolVersion: 3, hostId: "h2"))])
        #expect(app.isCloud("cloud:h2"))
        #expect(app.status(of: dialled).text == "Connected")
        #expect(app.detail(of: dialled).text == "Connected · macOS 15.1")
    }
}

@Suite("Signing in to the cloud", .serialized)
@MainActor
struct CloudSignInTests {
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
