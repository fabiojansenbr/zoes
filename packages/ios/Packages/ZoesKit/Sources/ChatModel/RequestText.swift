import Domain
import Wire

/// A permission request in words: what its card and its sheet say.
public struct RequestText: Hashable, Sendable {
    public let title: String
    /// Follows "Claude wants to".
    public let wants: String
    /// The exact command, path or input it's about.
    public let subject: String
    public var diff: FileDiff?

    public init(_ request: PermissionRequest) {
        let name = request.toolName
        var said = ""
        switch request.detail {
        case .shell(_, let d), .other(_, _, let d): said = (d ?? "").trimmingWhitespace()
        default: break
        }
        switch kind(name, request.detail) {
        case .shell(let command): (title, wants, subject) = (said.isEmpty ? "Run a command" : said, "run this command", command)
        case .read(let path): (title, wants, subject) = ("Read \(FileText.baseName(path))", "read this file", path)
        case .edit(let path, let diff):
            (title, wants, subject) = ("Edit \(FileText.baseName(path))", "edit this file", path)
            self.diff = diff
        case .write(let path, let diff):
            (title, wants, subject) = ("Write \(FileText.baseName(path))", "write this file", path)
            self.diff = diff
        case .search(let query): (title, wants, subject) = ("Search", "search for this", query)
        case .fetch(let url): (title, wants, subject) = ("Open a web page", "open this page", url)
        case .agent(let agent): (title, wants, subject) = ("Start a sub-agent", "start this sub-agent", agent.description)
        case .other(let input, _): (title, wants, subject) = (said.isEmpty ? "Use \(name)" : said, "use \(name)", input.isEmpty ? name : input)
        case .question, .page: (title, wants, subject) = ("Use \(name)", "use \(name)", name)
        }
    }
}
