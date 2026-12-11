import Foundation

/// The reply to `sim.open`: pocketd's Simulator page, on its loopback address.
public struct SimOpened: Codable, Hashable, Sendable {
    public var url: String
}
