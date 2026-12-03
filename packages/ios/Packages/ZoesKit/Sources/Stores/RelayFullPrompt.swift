import Client

/// What the user is asked when `machine` wants the Zoes relay and both slots are held: which holder gives its slot up,
/// or reaching `machine` on the network instead.
public struct RelayFullPrompt: Hashable, Sendable, Identifiable {
    public static let encryption = "End-to-end encrypted. The relay can't read your sessions."

    public let machine: CloudMachine
    public let holders: [CloudMachine]
    /// Holders that weren't holding a slot when the user chose, so another device took them.
    public let justTaken: [CloudMachine]
    public private(set) var picked: String?

    public var id: String { machine.hostId }

    /// `known` is the `hostId`s that held a slot when the user chose, and `holders` the machines holding one now.
    public init(machine: CloudMachine, known: [String], holders: [CloudMachine]) {
        self.machine = machine
        self.holders = holders
        justTaken = holders.filter { !known.contains($0.hostId) }
    }

    public var title: String { justTaken.isEmpty ? "Both relay slots are in use" : "Both relay slots were just taken" }

    public var message: String {
        guard !justTaken.isEmpty else {
            return "Move the relay from \(from?.name ?? "one machine") to \(machine.name), or reach \(machine.name) on your network."
        }
        return "Another device on your account just moved \(justTaken.map(\.name).joined(separator: " and ")) to the Zoes relay. \(machine.name) is still on your network."
    }

    public var from: CloudMachine? { holders.first { $0.hostId == picked } }

    public var movedNote: String { "\(from?.name ?? "The machine you move it from") shows Not reached until you choose how to reach it." }

    public var canMove: Bool { from != nil }

    public mutating func pick(_ hostId: String) {
        picked = holders.contains { $0.hostId == hostId } ? hostId : picked
    }
}
