import Foundation

/// The reply to `sim.open`: pocketd's Simulator page, on its loopback address.
public struct SimOpened: Codable, Hashable, Sendable {
    public var url: String
}

/// `sim.show`: an agent started using a device, for a client showing that agent's chat to show the device too. Only a
/// client that says `sim.show.v1` hears it. `hostId` is empty for a device of the machine that sends this.
public struct SimShow: Codable, Hashable, Sendable {
    public var agentId: String
    public var hostId: String
    public var udid: String
}
