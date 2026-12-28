import Foundation
import Wire

/// What this phone last picked on the new session screen, which the next one starts with.
/// The base branch, plan mode and account aren't kept: the first two are for one task, and the account would override the project's own.
public struct LastSetup: Codable, Hashable, Sendable {
    /// The machine a session last started on, or was picked for, by `HostModel.id`.
    public private(set) var machine: String?
    /// By project path.
    private var projects: [String: String] = [:]
    /// Each machine's own, as one may not offer another's model.
    private var agents: [String: Agent] = [:]
    /// For a machine with none of its own.
    private var agent: Agent?
    private var access: Access?
    private var newLocal = false

    private struct Agent: Codable, Hashable {
        var provider: ProviderId
        var model: String?
        var effort: String?
        var options: [String: String]
        var chat: Bool
    }

    static let key = "sessions.lastSetup"

    public init() {}

    public init(from defaults: UserDefaults) {
        self = defaults.data(forKey: Self.key).flatMap { try? JSONDecoder().decode(Self.self, from: $0) } ?? Self()
    }

    public func save(to defaults: UserDefaults) {
        defaults.set(try? JSONEncoder().encode(self), forKey: Self.key)
    }

    public mutating func pick(machine: String) {
        self.machine = machine
    }

    /// `accessPicked`: the draft's access was picked, not the machine's default. Full isn't kept: a phone picks it only on purpose.
    public mutating func keep(_ draft: NewSessionDraft, on machine: String, accessPicked: Bool, canMakeLocal: Bool) {
        self.machine = machine
        if !draft.project.isEmpty { projects[machine] = draft.project }
        agent = Agent(provider: draft.provider, model: draft.model, effort: draft.effort, options: draft.options, chat: draft.chat)
        agents[machine] = agent
        if accessPicked { access = draft.access == .full ? nil : draft.access }
        switch draft.place {
        case .newLocal: newLocal = true
        case .newWorktree where canMakeLocal: newLocal = false
        case .newWorktree, .tree, .local: break
        }
    }

    public func project(on machine: String, in listed: [Project]) -> String? {
        projects[machine].flatMap { path in listed.contains { $0.path == path } ? path : nil }
    }

    /// `draft` with what was picked last; its project and prompt stay. True when that includes the access.
    public func fill(_ draft: inout NewSessionDraft, on machine: String, canMakeLocal: Bool) -> Bool {
        if let agent = agents[machine] ?? agent {
            (draft.provider, draft.model, draft.effort) = (agent.provider, agent.model, agent.effort)
            (draft.options, draft.chat) = (agent.options, agent.chat)
        }
        if newLocal, canMakeLocal, draft.place == .newWorktree { draft.place = .newLocal }
        guard let access else { return false }
        draft.access = access
        return true
    }
}
