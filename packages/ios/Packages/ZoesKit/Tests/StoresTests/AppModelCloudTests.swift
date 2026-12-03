import Client
import Foundation
import Testing
import Wire
@testable import Stores

private func machine(_ hostId: String, _ name: String) -> CloudMachine {
    CloudMachine(hostId: hostId, name: name, publicKey: "pk", addresses: ["127.0.0.1:9"], route: .network)
}

@Suite("Cloud machines among the Macs")
@MainActor
struct AppModelCloudTests {
    @Test("each machine of the account becomes a Mac keyed by its hostId, and none is saved with the paired Macs")
    func adds() async throws {
        let vault = MemoryVault()
        let app = AppModel(vault: vault, cloud: .preview(machines: []))
        app.syncCloud([machine("h1", "Studio"), machine("h2", "Mini")])
        defer { app.syncCloud([]) }
        #expect(app.hosts.map(\.id) == ["cloud:h1", "cloud:h2"])
        #expect(app.hosts.map(\.name) == ["Studio", "Mini"])
        app.hosts[0].apply([.connected(HelloOk(serverId: "studio", hostname: "Studio", protocolVersion: 3, hostId: "h1"))])
        try await Task.sleep(for: .milliseconds(50))
        #expect(try vault.all().isEmpty)
    }

    @Test("a machine a QR-paired Mac already is shows once, as that Mac, whether its hostId was saved or a hello names it")
    func dedupes() async throws {
        let vault = MemoryVault([
            Credentials(host: "100.64.0.1:4517", deviceToken: "t", deviceId: "qr1", macName: "Studio", clientId: "c", hostId: "h1"),
            Credentials(host: "100.64.0.2:4517", deviceToken: "t", deviceId: "qr2", macName: "Mini", clientId: "c"),
        ])
        let app = AppModel(vault: vault, cloud: .preview(machines: []))
        for credentials in try vault.all() { app.add(credentials, start: false) }
        app.syncCloud([machine("h1", "Studio"), machine("h2", "Mini")])
        defer {
            app.syncCloud([])
            app.forget("qr1")
            app.forget("qr2")
        }
        #expect(app.hosts.map(\.id) == ["qr1", "qr2", "cloud:h2"])

        app.hosts[1].apply([.connected(HelloOk(serverId: "mini", hostname: "Mini", protocolVersion: 3, hostId: "h2"))])
        app.noticed(app.hosts[1])
        #expect(app.hosts.map(\.id) == ["qr1", "qr2"])
        #expect(try vault.all().first { $0.deviceId == "qr2" }?.hostId == "h2")
    }

    @Test("a machine the account no longer lists goes, and signing out takes them all")
    func drops() {
        let app = AppModel(cloud: .preview(machines: []))
        app.syncCloud([machine("h1", "Studio"), machine("h2", "Mini")])
        app.syncCloud([machine("h2", "Mini")])
        #expect(app.hosts.map(\.id) == ["cloud:h2"])
        app.syncCloud([])
        #expect(app.hosts.isEmpty)
    }

    @Test("a signed-out account adds no machine")
    func signedOut() {
        let app = AppModel(cloud: .preview(machines: nil))
        app.syncCloud([machine("h1", "Studio")])
        #expect(app.hosts.isEmpty)
    }
}

@Suite("Cloud machines that change")
@MainActor
struct AppModelCloudChangeTests {
    @Test("a machine whose addresses changed is dialed afresh, and one that didn't keeps its host")
    func redials() {
        let app = AppModel(cloud: .preview(machines: []))
        app.syncCloud([machine("h1", "Studio"), machine("h2", "Mini")])
        defer { app.syncCloud([]) }
        let (studio, mini) = (app.hosts[0], app.hosts[1])
        var moved = machine("h1", "Studio")
        moved.addresses = ["127.0.0.1:10"]
        app.syncCloud([moved, machine("h2", "Mini")])
        #expect(app.hosts.map(\.id).sorted() == ["cloud:h1", "cloud:h2"])
        #expect(app.hosts.first { $0.id == "cloud:h1" } !== studio)
        #expect(app.hosts.first { $0.id == "cloud:h1" }?.credentials.host == "127.0.0.1:10")
        #expect(app.hosts.first { $0.id == "cloud:h2" } === mini)
    }
}

@Suite("Leaving the cloud's machines")
@MainActor
struct AppModelCloudLeaveTests {
    @Test("a cloud machine can't be forgotten: it stays until the account drops it")
    func forgetKeepsCloudMachines() {
        let app = AppModel(cloud: .preview(machines: []))
        app.syncCloud([machine("h1", "Studio")])
        defer { app.syncCloud([]) }
        #expect(app.isCloud("cloud:h1"))
        app.forget("cloud:h1")
        #expect(app.hosts.map(\.id) == ["cloud:h1"])
    }

    @Test("signing out stays signed in, with an error, while the Keychain still holds the token")
    func signOutKeepsWhatCouldNotBeCleared() async {
        let store = UnclearableSession(CloudSession(refreshToken: "r", deviceId: "d", clientId: "c"))
        let account = CloudAccount(api: CloudAPI(base: URL(string: "http://127.0.0.1:9")!), store: store)
        await account.signOut()
        #expect(account.state == .signedIn)
        #expect(account.failure != nil)
        #expect(store.load() != nil)
    }
}

private struct UnclearableSession: CloudSessionStore {
    let session: CloudSession
    init(_ session: CloudSession) { self.session = session }
    func load() -> CloudSession? { session }
    func save(_ session: CloudSession) throws {}
    func clear() throws { throw CocoaError(.fileWriteNoPermission) }
}

@Suite("Cloud account races and empty states", .serialized)
@MainActor
struct AppModelCloudStateTests {
    @Test("forgetting the QR pairing of a cloud machine brings back its cloud entry")
    func forgetRestoresCloudEntry() {
        let vault = MemoryVault([Credentials(host: "100.64.0.1:4517", deviceToken: "t", deviceId: "qr1", macName: "Studio", clientId: "c", hostId: "h1")])
        let app = AppModel(vault: vault, cloud: .preview(machines: [machine("h1", "Studio")]))
        app.add(try! vault.all()[0], start: false)
        app.syncCloud([machine("h1", "Studio")])
        defer { app.syncCloud([]) }
        #expect(app.hosts.map(\.id) == ["qr1"])
        app.forget("qr1")
        #expect(app.hosts.map(\.id) == ["cloud:h1"])
    }

    @Test("signed in to an account with no machine, the app leaves onboarding for its shell, where Settings can sign out")
    func signedInSkipsOnboarding() {
        #expect(AppModel().needsPairing)
        #expect(AppModel(cloud: .preview(machines: nil)).needsPairing)
        #expect(!AppModel(cloud: .preview(machines: [])).needsPairing)
    }

    @Test("a cold launch signed in waits for the account's first list before restoring navigation, and stops waiting if it fails")
    func coldLaunchWaitsForTheList() async throws {
        SlowMachines.delay = .milliseconds(300)
        let session = CloudSession(refreshToken: "r", deviceId: "d", clientId: "c")
        let account = CloudAccount(
            api: CloudAPI(base: URL(string: "https://api.example.test")!), store: MemoryCloudSession(session), session: SlowMachines.session())
        let app = AppModel.restore(from: MemoryVault(), cloud: account)
        defer { app.syncCloud([]) }
        #expect(app.awaitsCloud)
        #expect(app.hosts.isEmpty)
        for _ in 0..<40 where app.awaitsCloud { try await Task.sleep(for: .milliseconds(50)) }
        #expect(!app.awaitsCloud)
        #expect(app.hosts.map(\.id) == ["cloud:h1"])

        let unreachable = AppModel.restore(
            from: MemoryVault(), cloud: CloudAccount(api: CloudAPI(base: URL(string: "http://127.0.0.1:9")!), store: MemoryCloudSession(session)))
        for _ in 0..<40 where unreachable.awaitsCloud { try await Task.sleep(for: .milliseconds(50)) }
        #expect(!unreachable.awaitsCloud)
        #expect(!AppModel(cloud: .preview(machines: nil)).awaitsCloud)
        #expect(!AppModel(cloud: .preview(machines: [])).awaitsCloud)
    }

    @Test("a machine list that arrives after signing out is dropped")
    func lateRefreshAfterSignOut() async throws {
        SlowMachines.delay = .milliseconds(400)
        let account = CloudAccount(
            api: CloudAPI(base: URL(string: "https://api.example.test")!),
            store: MemoryCloudSession(CloudSession(refreshToken: "r", deviceId: "d", clientId: "c")), session: SlowMachines.session())
        let refreshing = Task { await account.refresh() }
        try await Task.sleep(for: .milliseconds(100))
        await account.signOut()
        await refreshing.value
        #expect(account.state == .signedOut)
        #expect(account.machines.isEmpty)
    }
}

final class SlowMachines: URLProtocol, @unchecked Sendable {
    nonisolated(unsafe) static var delay: Duration = .zero

    static func session() -> URLSession {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.protocolClasses = [SlowMachines.self]
        return URLSession(configuration: configuration)
    }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let (status, body, wait): (Int, String, Duration) =
            switch (request.httpMethod ?? "", request.url?.path ?? "") {
            case ("POST", "/token"): (200, #"{"access_token":"a.b.c","token_type":"Bearer","expires_in":900}"#, .zero)
            case ("GET", "/machines"):
                (200, #"{"machines":[{"host_id":"h1","device_id":"m1","name":"Studio","public_key":"pk","addresses":["127.0.0.1:9"],"route":"network"}]}"#, Self.delay)
            default: (204, "", .zero)
            }
        let respond: @Sendable () -> Void = { [self] in
            let response = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: nil, headerFields: nil)!
            client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
            client?.urlProtocol(self, didLoad: Data(body.utf8))
            client?.urlProtocolDidFinishLoading(self)
        }
        DispatchQueue.global().asyncAfter(deadline: .now() + Double(wait.components.attoseconds) / 1e18 + Double(wait.components.seconds), execute: respond)
    }

    override func stopLoading() {}
}

@Suite("Cloud accounts that change underneath", .serialized)
@MainActor
struct AppModelCloudSwitchTests {
    @Test("of two machine lists fetched at once, the one asked for last wins, whichever lands last")
    func newestListWins() async throws {
        TwoLists.reset()
        let account = CloudAccount(
            api: CloudAPI(base: URL(string: "https://api.example.test")!),
            store: MemoryCloudSession(CloudSession(refreshToken: "r", deviceId: "d", clientId: "c")), session: TwoLists.session())
        let older = Task { await account.refresh() }
        try await Task.sleep(for: .milliseconds(100))
        await account.refresh()
        await older.value
        #expect(account.machines.first?.addresses == ["127.0.0.2:9"])
    }

    @Test("a machine token refused after switching accounts leaves the new account signed in")
    func lateRefusalAfterSwitch() async throws {
        let store = MemoryCloudSession(CloudSession(refreshToken: "r1", deviceId: "d1", clientId: "c"))
        let account = CloudAccount(api: CloudAPI(base: URL(string: "https://api.example.test")!), store: store, session: AccountSwitch.session())
        let direct = account.direct(machine("h1", "Studio"))
        let minting = Task { try? await direct.token() }
        try await Task.sleep(for: .milliseconds(100))
        await account.signOut()
        _ = account.begin(.github, deviceName: "iPhone")
        await account.finish(URL(string: "zoes://auth?code=c2")!)
        _ = await minting.value
        #expect(account.state == .signedIn)
        #expect(store.load()?.deviceId == "d2")
    }

    @Test("a cloud Mac that leaves the account takes its part of the badge, and one only dialed afresh keeps it")
    func badgeLeavesWithTheMac() {
        let app = AppModel(cloud: .preview(machines: []))
        app.syncCloud([machine("h1", "Studio"), machine("h2", "Mini")])
        let (studio, mini) = (app.hosts[0].mac, app.hosts[1].mac)
        let center = PushCenter.shared
        defer {
            app.syncCloud([])
            center.forget(mac: studio)
            center.forget(mac: mini)
        }
        center.badge(mac: studio, count: 2)
        center.badge(mac: mini, count: 3)
        var moved = machine("h2", "Mini")
        moved.addresses = ["127.0.0.1:10"]
        app.syncCloud([moved])
        let counts = center.defaults.dictionary(forKey: "badges") as? [String: Int] ?? [:]
        #expect(counts[studio] == nil)
        #expect(counts[mini] == 3)
    }
}

final class AccountSwitch: URLProtocol, @unchecked Sendable {
    static func session() -> URLSession {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.protocolClasses = [AccountSwitch.self]
        return URLSession(configuration: configuration)
    }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let body = String(decoding: request.httpBodyStream.map(Self.read) ?? Data(), as: UTF8.self)
        let (status, json, wait): (Int, String, Double) =
            switch (request.httpMethod ?? "", request.url?.path ?? "") {
            case ("POST", "/token") where body.contains(#""audience":"h1""#): (401, #"{"error":"invalid_grant"}"#, 0.4)
            case ("POST", "/token"): (200, #"{"access_token":"a.b.c","token_type":"Bearer","expires_in":900}"#, 0)
            case ("POST", "/auth/exchange"): (200, #"{"refresh_token":"r2","device_id":"d2"}"#, 0)
            case ("GET", "/machines"): (200, #"{"machines":[]}"#, 0)
            default: (204, "", 0)
            }
        let respond: @Sendable () -> Void = { [self] in
            let response = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: nil, headerFields: nil)!
            client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
            client?.urlProtocol(self, didLoad: Data(json.utf8))
            client?.urlProtocolDidFinishLoading(self)
        }
        DispatchQueue.global().asyncAfter(deadline: .now() + wait, execute: respond)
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

/// The first `/machines` answers late with the old address, every later one at once with the new.
final class TwoLists: URLProtocol, @unchecked Sendable {
    private static let lock = NSLock()
    nonisolated(unsafe) private static var listed = 0

    static func reset() { lock.withLock { listed = 0 } }

    static func session() -> URLSession {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.protocolClasses = [TwoLists.self]
        return URLSession(configuration: configuration)
    }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let (json, wait): (String, Double)
        if request.url?.path == "/machines" {
            let first = Self.lock.withLock {
                Self.listed += 1
                return Self.listed == 1
            }
            let address = first ? "127.0.0.1:9" : "127.0.0.2:9"
            json = #"{"machines":[{"host_id":"h1","device_id":"m1","name":"Studio","public_key":"pk","addresses":["\#(address)"],"route":"network"}]}"#
            wait = first ? 0.4 : 0
        } else {
            (json, wait) = (#"{"access_token":"a.b.c","token_type":"Bearer","expires_in":900}"#, 0)
        }
        let respond: @Sendable () -> Void = { [self] in
            let response = HTTPURLResponse(url: request.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!
            client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
            client?.urlProtocol(self, didLoad: Data(json.utf8))
            client?.urlProtocolDidFinishLoading(self)
        }
        DispatchQueue.global().asyncAfter(deadline: .now() + wait, execute: respond)
    }

    override func stopLoading() {}
}

@Suite("Sign-in and sign-out that overlap", .serialized)
@MainActor
struct CloudAccountOverlapTests {
    @Test("a second sign-out while one is in flight can't sign out the account signed in after the first")
    func overlappingSignOuts() async throws {
        SignInOut.reset(exchangeDelay: 0)
        let store = MemoryCloudSession(CloudSession(refreshToken: "r1", deviceId: "d1", clientId: "c"))
        let account = CloudAccount(api: CloudAPI(base: URL(string: "https://api.example.test")!), store: store, session: SignInOut.session())
        let first = Task { await account.signOut() }
        try await Task.sleep(for: .milliseconds(50))
        #expect(account.signingOut)
        let second = Task { await account.signOut() }
        await first.value
        #expect(account.state == .signedOut)
        #expect(!account.signingOut)
        _ = account.begin(.github, deviceName: "iPhone")
        await account.finish(URL(string: "zoes://auth?code=c2")!)
        await second.value
        #expect(account.state == .signedIn)
        #expect(store.load()?.deviceId == "d2")
    }

    @Test("a sign-in whose exchange lands after another sign-in began is dropped")
    func staleExchange() async throws {
        SignInOut.reset(exchangeDelay: 0.3)
        let store = MemoryCloudSession()
        let account = CloudAccount(api: CloudAPI(base: URL(string: "https://api.example.test")!), store: store, session: SignInOut.session())
        _ = account.begin(.github, deviceName: "iPhone")
        let first = Task { await account.finish(URL(string: "zoes://auth?code=c1")!) }
        try await Task.sleep(for: .milliseconds(100))
        _ = account.begin(.google, deviceName: "iPhone")
        await first.value
        #expect(account.state == .signingIn)
        #expect(store.load() == nil)
    }
}

/// Each DELETE answers later than the one before; each exchange signs in a new device after `exchangeDelay`.
final class SignInOut: URLProtocol, @unchecked Sendable {
    private static let lock = NSLock()
    nonisolated(unsafe) private static var revokes = 0
    nonisolated(unsafe) private static var exchanges = 0
    nonisolated(unsafe) private static var exchangeDelay: Double = 0

    static func reset(exchangeDelay: Double) {
        lock.withLock {
            revokes = 0
            exchanges = 0
            Self.exchangeDelay = exchangeDelay
        }
    }

    static func session() -> URLSession {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.protocolClasses = [SignInOut.self]
        return URLSession(configuration: configuration)
    }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let (status, json, wait): (Int, String, Double) = Self.lock.withLock {
            switch (request.httpMethod ?? "", request.url?.path ?? "") {
            case ("POST", "/token"): return (200, #"{"access_token":"a.b.c","token_type":"Bearer","expires_in":900}"#, 0)
            case ("POST", "/auth/exchange"):
                Self.exchanges += 1
                return (200, #"{"refresh_token":"r","device_id":"d\#(Self.exchanges + 1)"}"#, Self.exchangeDelay)
            case ("DELETE", _):
                Self.revokes += 1
                return (204, "", 0.2 * Double(Self.revokes * Self.revokes))
            default: return (200, #"{"machines":[]}"#, 0)
            }
        }
        let respond: @Sendable () -> Void = { [self] in
            let response = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: nil, headerFields: nil)!
            client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
            client?.urlProtocol(self, didLoad: Data(json.utf8))
            client?.urlProtocolDidFinishLoading(self)
        }
        DispatchQueue.global().asyncAfter(deadline: .now() + wait, execute: respond)
    }

    override func stopLoading() {}
}
