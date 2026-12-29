import Client
import Foundation
import Observation
import Wire

/// The app's one model: every paired Mac.
@MainActor
@Observable
public final class AppModel {
    public private(set) var hosts: [HostModel] = []
    /// The device id of the Mac pairing saved last, for the shell to switch to.
    public private(set) var lastPaired: String?
    /// Where pairing saves each Mac; nil keeps nothing.
    @ObservationIgnored public let vault: (any CredentialVault)?
    /// What the vault holds, so a host is saved again only when its record changes.
    @ObservationIgnored private var saved: [String: Credentials] = [:]
    @ObservationIgnored public let cloud: CloudAccount?
    @ObservationIgnored private var cloudHosts: [String: CloudMachine] = [:]

    /// The names this phone gave machines, by hostId, else device id.
    private var names: [String: String]
    @ObservationIgnored private let defaults: UserDefaults?
    private static let namesKey = "machines.names"

    /// `defaults` keeps the names given to machines; nil keeps none.
    public init(vault: (any CredentialVault)? = nil, cloud: CloudAccount? = nil, defaults: UserDefaults? = nil) {
        self.defaults = defaults
        names = defaults?.dictionary(forKey: Self.namesKey) as? [String: String] ?? [:]
        self.vault = vault
        self.cloud = cloud
        cloud?.onMachines = { [weak self] in self?.syncCloud($0) }
    }

    /// Every saved Mac, connecting; a Mac that revoked this phone waits for a new code instead.
    public static func restore(from vault: any CredentialVault, cloud: CloudAccount? = nil, defaults: UserDefaults? = nil) -> AppModel {
        let app = AppModel(vault: vault, cloud: cloud, defaults: defaults)
        if let cloud { Task { await cloud.refresh() } }
        for credentials in (try? vault.all()) ?? [] {
            app.saved[credentials.deviceId] = credentials
            let host = app.add(credentials, start: !credentials.isRevoked)
            if credentials.isRevoked { host.apply([.closed(.revoked)]) }
        }
        return app
    }

    /// Adds a Mac and starts connecting to it; a Mac already added is returned as is.
    @discardableResult
    public func add(_ credentials: Credentials, start: Bool = true) -> HostModel {
        if let host = hosts.first(where: { $0.id == credentials.deviceId }) { return host }
        return add(HostModel(credentials: credentials), start: start)
    }

    /// Adds a Mac built elsewhere, with its own connection settings or clock; a Mac already added is returned as is.
    @discardableResult
    public func add(_ host: HostModel, start: Bool = true) -> HostModel {
        add(host, at: hosts.count, start: start)
    }

    private func add(_ host: HostModel, at index: Int, start: Bool) -> HostModel {
        if let known = hosts.first(where: { $0.id == host.id }) { return known }
        hosts.insert(host, at: min(index, hosts.count))
        showName(host)
        watch(host)
        if start { host.start() }
        return host
    }

    /// The Mac with this `hello.ok` serverId, as deep links name it, or the device id a Mac is known by before its first hello.
    public func host(mac serverId: String) -> HostModel? {
        hosts.first { ($0.hello?.serverId ?? $0.credentials.serverId) == serverId } ?? hosts.first { $0.id == serverId }
    }

    /// Stops using a Mac and deletes what this phone kept for it. A connected Mac is asked to stop pushing first; alerts
    /// from one that isn't can no longer be opened, and the app drops them.
    public func forget(_ deviceId: String) {
        guard !isCloud(deviceId) else { return }
        if let host = hosts.first(where: { $0.id == deviceId }) {
            if let machine = cloud?.machines.first(where: { $0.hostId == hostId(host) }) {
                rename(machine, to: givenName(host) ?? "")
            } else {
                rename(host, to: "")
            }
        }
        remove(deviceId)
        if let cloud { syncCloud(cloud.machines) }
    }

    private func remove(_ deviceId: String) {
        guard !isCloud(deviceId) else { return }
        if let at = hosts.firstIndex(where: { $0.id == deviceId }) {
            let host = hosts.remove(at: at)
            host.push.center.forget(mac: host.mac)
            let connection = host.connection
            Task {
                _ = try? await connection.request(.pushUnregister, timeout: .seconds(5))
                await connection.stop()
            }
        }
        saved[deviceId] = nil
        try? vault?.remove(deviceId: deviceId)
    }

    /// Dials a Mac whose link ended (after an update) with a fresh connection.
    public func restart(_ deviceId: String) {
        guard let at = hosts.firstIndex(where: { $0.id == deviceId }) else { return }
        if cloudHosts[deviceId] != nil {
            hosts.remove(at: at).stop()
            cloudHosts[deviceId] = nil
            return syncCloud(cloud?.machines ?? [])
        }
        let credentials = saved[deviceId] ?? hosts[at].credentials
        guard !credentials.isRevoked else { return }
        hosts[at].stop()
        let host = HostModel(credentials: credentials)
        hosts[at] = host
        showName(host)
        watch(host)
        host.start()
    }

    /// Saves a Mac `pair.ok` admitted this phone to, replacing any earlier record of the same Mac in its place in the
    /// list, and connects to it.
    @discardableResult
    public func paired(_ ok: PairOk, link: PairingLink, hostId: String? = nil, addedFrom: String? = nil, select: Bool = true) -> HostModel {
        let place = hosts.firstIndex { $0.credentials.host == link.host }
        let earlier = place.map { hosts[$0] }
        let credentials = Credentials(
            host: link.host, deviceToken: ok.token, deviceId: ok.deviceId, macName: link.name,
            clientId: earlier?.credentials.clientId ?? Credentials.newClientId(), serverId: earlier.flatMap { saved[$0.id]?.serverId },
            hostId: hostId, addedFrom: addedFrom ?? earlier.flatMap { saved[$0.id]?.addedFrom })
        if let earlier {
            if let name = names.removeValue(forKey: earlier.id) {
                names[ok.deviceId] = name
                defaults?.set(names, forKey: Self.namesKey)
            }
            remove(earlier.id)
        }
        save(credentials)
        if select { lastPaired = credentials.deviceId }
        return add(HostModel(credentials: credentials), at: place ?? hosts.count, start: true)
    }

    /// Pairs with the Mac a link names: trades its code for a token, saves it, and connects.
    @discardableResult
    public func pair(_ link: PairingLink, phoneName: String) async throws(PairingFailure) -> HostModel {
        let ok = try await Pairer.pair(host: link.host, code: link.code, phoneName: phoneName)
        return paired(ok, link: link)
    }

    /// Pairs with a machine another Mac is connected to, leaving the shell on the Mac it shows.
    func pair(_ link: PairingLink, machine: Machine, on host: HostModel, phoneName: String) async throws(PairingFailure) {
        let ok = try await Pairer.pair(host: link.host, code: link.code, phoneName: phoneName)
        paired(ok, link: PairingLink(host: link.host, code: link.code, name: machine.name), hostId: machine.hostId, addedFrom: origin(of: machine, on: host), select: false)
    }

    /// The machines `host` is connected to that this phone isn't paired with. One that's offline has no hostId to tell by, so where it was added from does, or its name.
    public func unpaired(on host: HostModel) -> [Machine] {
        let ids = Set(hosts.compactMap(hostId))
        let names = Set(hosts.map(\.ownName))
        let added = Set(hosts.compactMap { (saved[$0.id] ?? $0.credentials).addedFrom })
        return host.machines.filter { machine in
            machine.hostId.map { !ids.contains($0) } ?? (!names.contains(machine.name) && !added.contains(origin(of: machine, on: host)))
        }
    }

    private func origin(of machine: Machine, on host: HostModel) -> String { "\(hostId(host) ?? host.id)/\(machine.id)" }

    private func hostId(_ host: HostModel) -> String? { host.hello?.hostId ?? saved[host.id]?.hostId ?? host.credentials.hostId }

    /// Keeps the record in step with what the Mac said: its serverId and name once it says hello, and no token once it
    /// revokes this phone (the host stays, so pairing again needs only a new code).
    func noticed(_ host: HostModel) {
        guard cloudHosts[host.id] == nil else { return }
        var record = saved[host.id] ?? host.credentials
        let named = host.hello?.hostId.map { $0 != record.hostId } ?? false
        if host.link == .ended(.revoked) {
            record.deviceToken = ""
        } else if let hello = host.hello {
            record.serverId = hello.serverId
            record.macName = hello.hostname
            record.hostId = hello.hostId ?? record.hostId
            record.lan = hello.lan
            record.pin = hello.pin
        }
        save(record)
        if let name = names[host.id], hostId(host) != nil { rename(host, to: name) }
        showName(host)
        if named, let cloud { syncCloud(cloud.machines) }
    }

    func syncCloud(_ machines: [CloudMachine]) {
        let paired = Set(hosts.filter { cloudHosts[$0.id] == nil }.compactMap(hostId))
        let shown = Dictionary(CloudMachine.unpaired(machines, paired: paired).map { (Self.cloudId($0.hostId), $0) }, uniquingKeysWith: { a, _ in a })
        for (id, dialing) in cloudHosts where shown[id]?.target != dialing.target {
            cloudHosts[id] = nil
            guard let at = hosts.firstIndex(where: { $0.id == id }) else { continue }
            let host = hosts.remove(at: at)
            host.stop()
            // A machine a QR-paired Mac now stands for shares that Mac's badge entry, so only one that left the account forgets it.
            if !machines.contains(where: { $0.hostId == dialing.hostId }) { host.push.center.forget(mac: host.mac) }
        }
        guard let cloud, let clientId = cloud.clientId else { return }
        for machine in CloudMachine.unpaired(machines, paired: paired) where cloudHosts[Self.cloudId(machine.hostId)] == nil {
            let id = Self.cloudId(machine.hostId)
            let credentials = Credentials(
                host: machine.addresses.first ?? "", deviceToken: "", deviceId: id, macName: machine.name, clientId: clientId, hostId: machine.hostId)
            let config = DaemonConnection.Config(host: credentials.host, token: nil, clientId: clientId, direct: cloud.direct(machine))
            cloudHosts[id] = machine
            add(HostModel(credentials: credentials, connection: DaemonConnection(config: config)))
        }
    }

    /// An empty name brings back the machine's own.
    public func rename(_ host: HostModel, to name: String) {
        rename(nameKeys(host), to: name, own: host.ownName)
    }

    public func rename(_ machine: CloudMachine, to name: String) {
        rename([machine.hostId] + (link(of: machine).map(nameKeys) ?? []), to: name, own: machine.name)
    }

    public func name(of machine: CloudMachine) -> String {
        names[machine.hostId] ?? link(of: machine).flatMap(givenName) ?? machine.name
    }

    private func rename(_ keys: [String], to name: String, own: String) {
        let name = name.trimmingCharacters(in: .whitespacesAndNewlines)
        for key in keys { names[key] = nil }
        if !name.isEmpty, name != own { names[keys[0]] = name }
        defaults?.set(names, forKey: Self.namesKey)
        for host in hosts { showName(host) }
    }

    private func nameKeys(_ host: HostModel) -> [String] {
        [hostId(host), host.id].compactMap(\.self)
    }

    private func givenName(_ host: HostModel) -> String? {
        nameKeys(host).lazy.compactMap { self.names[$0] }.first
    }

    private func showName(_ host: HostModel) {
        host.give(name: givenName(host))
    }

    static func cloudId(_ hostId: String) -> String { "cloud:\(hostId)" }

    public func isCloud(_ id: String) -> Bool { cloudHosts[id] != nil }

    /// An account machine's link that never dials, holding what `events` say: for the gallery.
    public func previewLink(of machine: CloudMachine, events: [ConnectionEvent]) {
        let id = Self.cloudId(machine.hostId)
        let credentials = Credentials(host: "127.0.0.1:9", deviceToken: "", deviceId: id, macName: machine.name, clientId: "preview", hostId: machine.hostId)
        cloudHosts[id] = machine
        add(credentials, start: false).apply(events)
    }

    /// The live link to an account machine: the one this phone dials for it, or the Mac it paired with by QR code.
    public func link(of machine: CloudMachine) -> HostModel? {
        hosts.first { $0.id == Self.cloudId(machine.hostId) }
            ?? hosts.first { cloudHosts[$0.id] == nil && hostId($0) == machine.hostId }
    }

    public func status(of machine: CloudMachine, now: Date = Date()) -> CloudMachineStatus {
        CloudMachineStatus(machine, connected: link(of: machine)?.reachability(at: now) == .online, now: now)
    }

    public func detail(of machine: CloudMachine, now: Date = Date()) -> CloudMachineStatus {
        let host = link(of: machine)
        let connected = host?.reachability(at: now) == .online
        return CloudMachineStatus(detail: machine, connected: connected, sessions: host.flatMap { $0.agentsListed ? $0.sessions.sessions.count : nil }, now: now)
    }

    public var awaitsCloud: Bool { cloud?.awaitingList ?? false }

    public var needsPairing: Bool { hosts.isEmpty && cloud?.state != .signedIn }

    private func save(_ credentials: Credentials) {
        guard saved[credentials.deviceId] != credentials else { return }
        saved[credentials.deviceId] = credentials
        try? vault?.save(credentials)
    }

    private func watch(_ host: HostModel) {
        withObservationTracking {
            _ = host.link
            _ = host.hello
        } onChange: { [weak self, weak host] in
            Task { @MainActor in
                guard let self, let host, self.hosts.contains(where: { $0 === host }) else { return }
                self.noticed(host)
                self.watch(host)
            }
        }
    }
}
