import Foundation

/// A browser tool call pocketd hands the phone for the chat `agentId`, which the phone shows in its own tab. The frame's
/// id is the request's, which `browser.result` echoes; `browser_cancel` with the same id stops it.
public struct BrowserRequest: Codable, Hashable, Sendable {
    public var agentId: String
    public var tool: String
    public var args: JSONValue
    /// Unix time in milliseconds.
    public var deadline: Int64

    public init(agentId: String, tool: String, args: JSONValue = .object([:]), deadline: Int64) {
        self.agentId = agentId
        self.tool = tool
        self.args = args
        self.deadline = deadline
    }
}

extension ClientMessage {
    /// The one answer to a `browser.request`: what the tool returns, or why it couldn't run.
    public struct BrowserResult: Codable, Hashable, Sendable {
        public var result: Reply

        public init(_ result: Reply) { self.result = result }

        public struct Reply: Codable, Hashable, Sendable {
            public var value: JSONValue?
            public var error: String?

            public static func value(_ value: JSONValue) -> Reply { .init(value: value, error: nil) }
            public static func error(_ message: String) -> Reply { .init(value: nil, error: message) }
        }
    }
}
