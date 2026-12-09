import Foundation

/// A TCP port a process under one of pocketd's terminals listens on.
public struct Port: Codable, Hashable, Sendable {
    public var pid: Int
    public var pgid: Int
    public var port: Int
    public var address: String
    public var terminalId: String
    public var cwd: String
    public var argv: [String]
    /// Unix seconds.
    public var startedAt: Int
}

/// The reply to `ports.list`, and pushed whole when the ports change.
public struct PortList: Codable, Hashable, Sendable {
    public var ports: [Port]
}

public struct PortStopped: Codable, Hashable, Sendable {
    public var pid: Int
}

extension ClientMessage {
    public struct PortStop: Codable, Hashable, Sendable {
        public var pid: Int
        public init(pid: Int) { self.pid = pid }
    }
}
