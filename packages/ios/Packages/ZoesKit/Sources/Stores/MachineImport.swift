import Client
import Foundation
import Observation
import Wire

/// Pairing this phone with the machines a Mac is connected to, by codes that Mac gets for it.
@MainActor
@Observable
public final class MachineImport: Identifiable {
    public enum Outcome: Hashable, Sendable {
        case adding
        case added
        case noTailscale
        case unreachable
        case failed(String)
    }

    public let host: HostModel
    public private(set) var outcomes: [String: Outcome] = [:]
    @ObservationIgnored private let app: AppModel
    @ObservationIgnored private let phoneName: String

    public init(app: AppModel, host: HostModel, phoneName: String) {
        self.app = app
        self.host = host
        self.phoneName = phoneName
    }

    public func add(_ machines: [Machine]) async {
        let starting = machines.filter { outcomes[$0.id] != .adding && outcomes[$0.id] != .added }
        for machine in starting { outcomes[machine.id] = .adding }
        await withTaskGroup { group in
            for machine in starting { group.addTask { await self.add(machine) } }
        }
    }

    private func add(_ machine: Machine) async {
        outcomes[machine.id] = await pair(machine)
    }

    private func pair(_ machine: Machine) async -> Outcome {
        do {
            let reply = try await host.connection.request(.machineOffer(.init(machineId: machine.id)), timeout: .seconds(20))
            guard case .pairOffer(let offer) = reply, let link = PairingLink.parse(offer.url) else { return .failed("Couldn’t add it") }
            try await app.pair(link, machine: machine, on: host, phoneName: phoneName)
            return .added
        } catch PairingFailure.unreachable {
            return .unreachable
        } catch PairingFailure.updateMac {
            return .failed("Update Zoes there first")
        } catch DaemonError.server(let error) where error.code == .tailnetOff {
            return .noTailscale
        } catch {
            return .failed(ErrorText.describe(error, mac: host.name) ?? "Couldn’t add it")
        }
    }

    public func status(of machine: Machine) -> MachineStatus { MachineStatus(machine, outcomes[machine.id]) }

    /// Outcomes nothing was asked for: for the gallery.
    public func preview(_ outcomes: [String: Outcome]) { self.outcomes = outcomes }
}

extension HostModel {
    /// Machines no Mac named: for the gallery.
    public func preview(machines: [Machine]) { self.machines = machines }
}

/// What a machine's row says, and what to do when it can't be added.
public struct MachineStatus: Hashable, Sendable {
    public let text: String
    public let help: String?
    /// Another try could add it.
    public let addable: Bool

    public init(_ machine: Machine, _ outcome: MachineImport.Outcome? = nil) {
        let (name, count) = (machine.name, machine.projects)
        switch outcome {
        case .adding?:
            (text, help, addable) = ("Adding…", nil, false)
        case .added?:
            (text, help, addable) = ("Paired", nil, false)
        case .unreachable?:
            (text, help, addable) = ("Can’t reach it", "Check that Tailscale is running on both \(name) and this device, with the same account.", true)
        case .failed(let message)?:
            (text, help, addable) = (message, nil, true)
        case nil where !machine.online:
            (text, help, addable) = ("Offline", nil, false)
        case .noTailscale?,
            nil where !machine.tailnet:
            (text, help, addable) = ("Needs Tailscale", "Install Tailscale on \(name) and sign in to the same account as this device. Then add it here.", false)
        case nil:
            (text, help, addable) = (count == 0 ? "Ready to add" : "\(count) project\(count == 1 ? "" : "s")", nil, true)
        }
    }
}
