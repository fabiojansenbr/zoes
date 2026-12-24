/// A machine the Mac is connected to, which this phone could pair with itself.
public struct Machine: Codable, Hashable, Sendable, Identifiable {
    public var id: String
    public var name: String
    /// Its `hello.ok` hostId; nil while it's offline.
    public var hostId: String?
    public var online: Bool
    /// It runs Tailscale, which the phone reaches it over.
    public var tailnet: Bool
    public var projects: Int

    public init(id: String, name: String, hostId: String? = nil, online: Bool, tailnet: Bool, projects: Int) {
        self.id = id
        self.name = name
        self.hostId = hostId
        self.online = online
        self.tailnet = tailnet
        self.projects = projects
    }
}

public struct MachineList: Codable, Hashable, Sendable {
    public var machines: [Machine]
    public init(machines: [Machine]) { self.machines = machines }
}

extension ClientMessage {
    /// Answered by `pair.offer`.
    public struct MachineOffer: Codable, Hashable, Sendable {
        public var machineId: String
        public init(machineId: String) { self.machineId = machineId }
    }
}
