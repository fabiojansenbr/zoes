import Client
import Foundation
import Testing
import Wire
@testable import Stores

private func machine(_ hostId: String, _ name: String) -> CloudMachine {
    CloudMachine(hostId: hostId, name: name, publicKey: "pk", addresses: ["127.0.0.1:9"])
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
