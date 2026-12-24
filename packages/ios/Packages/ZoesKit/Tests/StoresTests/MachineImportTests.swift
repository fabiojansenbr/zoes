import Client
import Fixtures
import Foundation
import Loopback
import Testing
import Wire
@testable import Stores

private let box = Machine(id: "box", name: "build-box", hostId: "h-box", online: true, tailnet: true, projects: 3)
private let nas = Machine(id: "nas", name: "old-nas", hostId: "h-nas", online: true, tailnet: false, projects: 0)

/// The code a Mac's pocketd hands out, 22 characters long.
private let code = "q3xYq3xYq3xYq3xYq3xY_-"

@Suite("Adding the machines a Mac is connected to")
@MainActor
struct MachineImportTests {
    /// A Mac that is connected to `box` and `nas`, and gets codes for `box` at `address` only.
    private func mac(box address: String) async throws -> (TestServer, AppModel, HostModel) {
        let server = try await TestServer { peer, frame in
            switch frame.message {
            case .hello:
                var ok = Sample.hello
                ok.caps = Caps.phone
                ok.scopes = [.observe, .drive, .approve, .spawn]
                ok.hostId = "h-mac"
                peer.send(ServerFrame(id: frame.id, .helloOk(ok)))
            case .machineList: peer.send(ServerFrame(id: frame.id, .machineList(MachineList(machines: [box, nas]))))
            case .machineOffer(let offer) where offer.machineId == "box":
                peer.send(ServerFrame(id: frame.id, .pairOffer(PairOffer(url: "anywhere://pair?v=1&h=\(address)&c=\(code)&n=box.local", code: code, expiresAt: 1))))
            case .machineOffer:
                peer.send(ServerFrame(id: frame.id, .error(ServerError(message: "Tailscale isn't running.", code: .tailnetOff))))
            default: break
            }
        }
        let app = AppModel(vault: MemoryVault())
        let host = app.add(Credentials(host: server.host, deviceToken: "t", deviceId: "d-mac", macName: "Mac", clientId: "c"))
        try await settle { host.link == .online }
        await host.loadMachines()
        return (server, app, host)
    }

    @Test("a machine is paired with directly, under its own token, and leaves the Mac's list while the shell stays on the Mac")
    func adds() async throws {
        let machine = try await TestServer { peer, frame in
            guard case .pair(let pair) = frame.message, pair.code == code else { return }
            peer.send(ServerFrame(id: frame.id, .pairOk(PairOk(deviceId: "d-box", token: "tok"))))
        }
        let (server, app, host) = try await mac(box: machine.host)
        defer { server.stop(); machine.stop(); app.hosts.forEach { app.forget($0.id) } }
        #expect(app.unpaired(on: host) == [box, nas])

        let adding = MachineImport(app: app, host: host, phoneName: "iPhone")
        await adding.add([box, nas])
        #expect(adding.outcomes == ["box": .added, "nas": .noTailscale])
        #expect(app.hosts.map(\.name) == [host.name, "build-box"])
        #expect(app.hosts.last?.credentials.host == machine.host && app.hosts.last?.credentials.deviceToken == "tok")
        #expect(app.unpaired(on: host) == [nas])
        #expect(app.lastPaired == nil)
        var renamed = Sample.hello
        (renamed.hostname, renamed.hostId) = ("renamed.local", "h-box")
        app.hosts.last?.apply([.connected(renamed)])
        app.hosts.last.map(app.noticed)
        host.machines = [Machine(id: "box", name: "build-box", online: false, tailnet: false, projects: 0)]
        #expect(app.hosts.last?.name != "build-box" && app.unpaired(on: host).isEmpty)
    }

    @Test("a machine this phone can't dial says so, and can be tried again")
    func unreachable() async throws {
        let (server, app, host) = try await mac(box: "127.0.0.1:9")
        defer { server.stop(); app.hosts.forEach { app.forget($0.id) } }
        let adding = MachineImport(app: app, host: host, phoneName: "iPhone")
        await adding.add([box])
        #expect(adding.outcomes == ["box": .unreachable])
        #expect(adding.status(of: box).addable && adding.status(of: box).help != nil)
        #expect(app.hosts.map(\.id) == ["d-mac"])
    }

    @Test("an offline machine is known as already paired by its name")
    func offline() {
        let app = AppModel()
        let host = app.add(Credentials(host: "127.0.0.1:9", deviceToken: "t", deviceId: "d1", macName: "Mac", clientId: "c"), start: false)
        app.add(Credentials(host: "127.0.0.1:8", deviceToken: "t", deviceId: "d2", macName: "old-nas", clientId: "c"), start: false)
        host.machines = [
            Machine(id: "nas", name: "old-nas", online: false, tailnet: false, projects: 0),
            Machine(id: "gpu", name: "gpu-server", online: false, tailnet: false, projects: 0),
        ]
        #expect(app.unpaired(on: host).map(\.id) == ["gpu"])
    }

    @Test("a row counts projects, and says why a machine can't be added")
    func statuses() {
        #expect(MachineStatus(box).text == "3 projects" && MachineStatus(box).addable)
        #expect(MachineStatus(nas).text == "Needs Tailscale" && !MachineStatus(nas).addable && MachineStatus(nas).help != nil)
        #expect(MachineStatus(Machine(id: "x", name: "x", online: false, tailnet: false, projects: 0)).text == "Offline")
        #expect(MachineStatus(box, .noTailscale).text == "Needs Tailscale")
    }
}

@MainActor
private func settle(_ done: () -> Bool) async throws {
    for _ in 0..<400 where !done() { try await Task.sleep(for: .milliseconds(5)) }
    #expect(done())
}
