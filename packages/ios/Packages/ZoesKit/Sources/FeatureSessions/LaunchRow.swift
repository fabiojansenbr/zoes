import Domain
import Foundation
import Stores
import Wire

/// A line of a launch's steps: what it says, a note pocketd sent with it, and where it stands.
struct LaunchRow: Hashable {
    enum Mark: Hashable { case done, running, failed, later }

    let label: String
    var note: String?
    let mark: Mark
    var took: TimeInterval?

    /// Done ones, the running one, and those still to come in pocketd's order.
    nonisolated static func rows(_ creation: Creation?) -> [LaunchRow] {
        let steps = creation?.steps ?? []
        let failed = creation?.error != nil
        let waiting = creation?.waiting == true
        var rows: [LaunchRow] = []
        let reason = creation?.error.map { $0.detail.flatMap { $0.isEmpty ? nil : $0 } ?? $0.message }
        if steps.isEmpty && !waiting { rows.append(LaunchRow(label: "Asking your machine", note: reason, mark: failed ? .failed : .running)) }
        for (i, step) in steps.enumerated() {
            let mark: Mark = i < steps.count - 1 || creation?.done == true ? .done : failed ? .failed : waiting ? .done : .running
            let note = mark == .failed ? reason : step.note
            rows.append(LaunchRow(label: SessionText.step(step.step), note: note, mark: mark, took: creation?.took(i)))
        }
        if let creation, waiting { rows.append(LaunchRow(label: SessionText.creating(creation), mark: .running)) }
        return rows + SessionText.stepsLeft(after: steps.last?.step, order: order(creation)).map { LaunchRow(label: SessionText.step($0), mark: .later) }
    }

    /// The steps pocketd sends, as the desktop lists them (`Create::new`): a new worktree's, less copy or setup when off;
    /// only Preparing and Starting agent in an existing worktree or Local, or tried again in the worktree it made.
    nonisolated static func order(_ creation: Creation?) -> [String] {
        if creation?.agentOnly == true { return ["prepare", "agent"] }
        guard let plan = creation?.plan, plan.worktree == nil else { return SessionText.launchSteps }
        guard case .new(let new) = plan.spec.checkout else { return ["prepare", "agent"] }
        return SessionText.launchSteps.filter { !($0 == "copy" && new.copy == false || $0 == "setup" && new.setup == false) }
    }
}
