/// A session's Software house role, the name a client shows for it, and the Team it works for.
public struct Bot: Codable, Hashable, Sendable {
    public var role: String
    public var name: String
    public var team: String?

    public init(role: String, name: String, team: String? = nil) {
        self.role = role
        self.name = name
        self.team = team
    }
}

/// A Software house working for one project. `pm` and `terminalId` are its PM's current session, nil while the first one starts.
public struct Team: Codable, Hashable, Sendable, Identifiable {
    public var id: String
    public var project: String
    public var kind: String
    public var pm: String?
    public var terminalId: String?
    public var createdAt: Int

    public init(id: String, project: String, kind: String, pm: String? = nil, terminalId: String? = nil, createdAt: Int) {
        self.id = id
        self.project = project
        self.kind = kind
        self.pm = pm
        self.terminalId = terminalId
        self.createdAt = createdAt
    }
}

/// Every Team in creation order, sent whole on hello and on each change.
public struct TeamList: Codable, Hashable, Sendable {
    public var teams: [Team]
    public init(teams: [Team]) { self.teams = teams }
}

extension ClientMessage {
    /// A create without a project makes a Scratch for the Team. `access` is its PM's, auto when nil.
    public struct TeamCreate: Codable, Hashable, Sendable {
        public var teamId: String
        public var project: String?
        public var access: String?
        public init(teamId: String, project: String? = nil, access: String? = nil) {
            self.teamId = teamId
            self.project = project
            self.access = access
        }
    }

    public struct TeamReset: Codable, Hashable, Sendable {
        public var teamId: String
        public var access: String?
        public init(teamId: String, access: String? = nil) {
            self.teamId = teamId
            self.access = access
        }
    }

    public struct TeamRef: Codable, Hashable, Sendable {
        public var teamId: String
        public init(teamId: String) { self.teamId = teamId }
    }
}
