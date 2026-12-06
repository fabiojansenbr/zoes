import Client
import Foundation

/// How a machine on the account reads in the lists, from the account's record of it and this phone's own link.
public struct CloudMachineStatus: Hashable, Sendable {
    public enum Tone: Hashable, Sendable {
        case connected
        case idle
    }

    public let tone: Tone
    public let text: String

    /// "Connected" or "Last seen 3h". `connected` is this phone's live link, not the `api`'s word.
    public init(_ machine: CloudMachine, connected: Bool, now: Date) {
        tone = connected ? .connected : .idle
        text = Self.state(machine, connected: connected, now: now)
    }

    /// "Connected · macOS 15.1 · 3 sessions": the machine's card.
    public init(detail machine: CloudMachine, connected: Bool, sessions: Int?, now: Date) {
        tone = connected ? .connected : .idle
        let count = connected ? sessions.map { $0 == 1 ? "1 session" : "\($0) sessions" } : nil
        text = [Self.state(machine, connected: connected, now: now), machine.os, count].compactMap { $0 }.joined(separator: " · ")
    }

    private static func state(_ machine: CloudMachine, connected: Bool, now: Date) -> String {
        if connected { return "Connected" }
        return machine.lastSeenAt.map { "Last seen \(ago(now.timeIntervalSince($0)))" } ?? "Not connected"
    }

    /// "just now", "5m", "3h" or "2d".
    static func ago(_ seconds: TimeInterval) -> String {
        switch seconds {
        case ..<60: "just now"
        case ..<3600: "\(Int(seconds / 60))m"
        case ..<86400: "\(Int(seconds / 3600))h"
        default: "\(Int(seconds / 86400))d"
        }
    }
}
