import Client
import Foundation
import Testing
import Wire
@testable import Stores

@Suite("Names given to machines")
@MainActor
struct MachineNameTests {
    private func defaults() throws -> (UserDefaults, String) {
        let suite = "machine-names-\(UUID().uuidString)"
        return (try #require(UserDefaults(suiteName: suite)), suite)
    }

    private func paired(_ id: String, hostId: String? = nil) -> Credentials {
        Credentials(host: "100.64.0.1:4517", deviceToken: "t", deviceId: id, macName: "mingos-MacBook-Pro.local", clientId: "c", hostId: hostId)
    }

    private func hello(hostId: String?) -> HelloOk {
        HelloOk(serverId: "mbp", hostname: "mingos-MacBook-Pro.local", protocolVersion: 3, hostId: hostId)
    }

    @Test("a name given to a machine holds over the one its hello says, reaches its stores, and is there after a restart")
    func kept() throws {
        let (defaults, suite) = try defaults()
        defer { defaults.removePersistentDomain(forName: suite) }
        let vault = MemoryVault([paired("d1")])
        let app = AppModel(vault: vault, defaults: defaults)
        let host = app.add(paired("d1"), start: false)
        host.apply([.connected(hello(hostId: "h1"))])
        app.rename(host, to: "  Work laptop ")
        #expect(host.name == "Work laptop" && host.ownName == "mingos-MacBook-Pro.local")
        #expect(host.git.macName == "Work laptop" && host.files.macName == "Work laptop" && host.workspace.hello?.hostname == "Work laptop")
        host.apply([.connected(hello(hostId: "h1"))])
        #expect(host.name == "Work laptop" && host.github.macName == "Work laptop")
        app.noticed(host)
        #expect(try vault.all().first?.macName == "mingos-MacBook-Pro.local")

        let again = AppModel(defaults: defaults).add(paired("d1", hostId: "h1"), start: false)
        #expect(again.name == "Work laptop")
    }

    @Test("a name given before the machine's hostId was known holds once a hello brings it")
    func beforeHostId() throws {
        let app = AppModel()
        let host = app.add(paired("d1"), start: false)
        app.rename(host, to: "Work laptop")
        host.apply([.connected(hello(hostId: "h1"))])
        app.noticed(host)
        #expect(host.name == "Work laptop")
        app.rename(host, to: "Laptop")
        #expect(host.name == "Laptop")
    }

    @Test("an empty name, or the machine's own, brings its own name back, and so does forgetting it")
    func cleared() {
        let app = AppModel()
        let host = app.add(paired("d1"), start: false)
        for name in ["", "  ", host.ownName] {
            app.rename(host, to: "Work laptop")
            app.rename(host, to: name)
            #expect(host.name == host.ownName)
        }
        app.rename(host, to: "Work laptop")
        app.forget("d1")
        #expect(app.add(paired("d1"), start: false).name == "mingos-MacBook-Pro.local")
    }

    @Test("the account's machine and the Mac paired by code share one name, whichever is renamed")
    func shared() {
        let app = AppModel(cloud: .preview(machines: []))
        let machine = CloudMachine(hostId: "h1", name: "mingo's MacBook Pro", publicKey: "pk", addresses: [], route: .network)
        let host = app.add(paired("d1", hostId: "h1"), start: false)
        #expect(app.name(of: machine) == "mingo's MacBook Pro")
        app.rename(machine, to: "Work laptop")
        #expect(host.name == "Work laptop" && app.name(of: machine) == "Work laptop")
        app.rename(host, to: "Laptop")
        #expect(app.name(of: machine) == "Laptop")
    }

    @Test("forgetting the Mac paired by code leaves the account's machine its name")
    func forgottenPairing() {
        let machine = CloudMachine(hostId: "h1", name: "mingo's MacBook Pro", publicKey: "pk", addresses: [], route: .network)
        let app = AppModel(cloud: .preview(machines: [machine]))
        let host = app.add(paired("d1"), start: false)
        app.rename(host, to: "Work laptop")
        host.apply([.connected(hello(hostId: "h1"))])
        app.forget("d1")
        #expect(app.name(of: machine) == "Work laptop")
    }

    @Test("a name given before the hostId was known is there when the Mac is paired again")
    func pairedAgain() throws {
        let (defaults, suite) = try defaults()
        defer { defaults.removePersistentDomain(forName: suite) }
        let app = AppModel(defaults: defaults)
        let host = app.add(paired("d1"), start: false)
        app.rename(host, to: "Work laptop")
        host.apply([.connected(hello(hostId: "h1"))])
        app.noticed(host)
        #expect(AppModel(defaults: defaults).add(paired("d2", hostId: "h1"), start: false).name == "Work laptop")
    }

    @Test("a Mac too old to say its hostId keeps its name when it is paired again")
    func pairedAgainWithoutHostId() throws {
        let (defaults, suite) = try defaults()
        defer { defaults.removePersistentDomain(forName: suite) }
        let app = AppModel(defaults: defaults)
        app.rename(app.add(paired("d1"), start: false), to: "Work laptop")
        let host = app.paired(PairOk(deviceId: "d2", token: "t"), link: PairingLink(host: "100.64.0.1:4517", code: "c", name: "Mac"))
        host.stop()
        #expect(host.name == "Work laptop")
        #expect(AppModel(defaults: defaults).add(paired("d2"), start: false).name == "Work laptop")
    }

    @Test("two Macs with one hostname keep their own names")
    func sameHostname() {
        let app = AppModel()
        let (one, two) = (app.add(paired("d1"), start: false), app.add(paired("d2"), start: false))
        for host in [one, two] { host.apply([.connected(hello(hostId: nil))]) }
        app.rename(one, to: "Work laptop")
        app.noticed(two)
        #expect(two.name == "mingos-MacBook-Pro.local")
        app.rename(two, to: "Home laptop")
        #expect(one.name == "Work laptop")
    }

    @Test("a renamed Mac is still known as paired in another machine's list, which names it by its own name")
    func stillPaired() {
        let app = AppModel()
        let host = app.add(paired("d1"), start: false)
        let other = app.add(Credentials(host: "100.64.0.2:4517", deviceToken: "t", deviceId: "d2", macName: "mini", clientId: "c"), start: false)
        other.machines = [Machine(id: "mbp", name: "mingos-MacBook-Pro.local", online: false, tailnet: false, projects: 0)]
        app.rename(host, to: "Work laptop")
        #expect(app.unpaired(on: other).isEmpty)
    }
}
