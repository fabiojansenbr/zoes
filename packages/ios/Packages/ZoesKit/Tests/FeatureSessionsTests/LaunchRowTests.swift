import Foundation
import Testing
import Wire
@testable import FeatureSessions
@testable import Stores

@Suite("Launch rows")
struct LaunchRowTests {
    private func creation(_ steps: [String], done: Bool = false, failed: Bool = false, waiting: Bool = false) -> Creation {
        var c = Creation(kind: .session, steps: steps.map { .init(step: $0) }, error: failed ? ServerError(message: "No") : nil, done: done)
        c.waiting = waiting
        return c
    }

    @Test("a launch lists its steps done, the one running, and those pocketd has still to do")
    func rows() {
        let marks = LaunchRow.rows(creation(["prepare", "verify", "fetch"])).map(\.mark)
        #expect(marks == [.done, .done, .running, .later, .later, .later, .later])
        #expect(LaunchRow.rows(creation(["prepare", "verify"], failed: true)).map(\.mark).prefix(2) == [.done, .failed])
        #expect(LaunchRow.rows(nil).map(\.label) == ["Asking your machine"])
    }

    @Test("a failed launch gives its reason on the step that failed, or on the first row when no step ran")
    func failureReason() {
        var failed = creation(["prepare", "verify"], failed: true)
        failed.error = ServerError(message: "Couldn't create the worktree", detail: "fatal: already checked out")
        #expect(LaunchRow.rows(failed).map(\.note).prefix(2) == [nil, "fatal: already checked out"])
        var early = creation([], failed: true)
        early.error = ServerError(message: "Mac unreachable", detail: "")
        let first = LaunchRow.rows(early).first
        #expect(first?.mark == .failed && first?.note == "Mac unreachable")
    }

    @Test("Home lists the sessions on their way in the project it shows, oldest first, until they start")
    func starting() {
        func start(_ project: String, at: Double, done: Bool = false) -> Creation {
            let plan = LaunchPlan(spec: LaunchSpec(project: project, checkout: .worktree(project), provider: .claude, access: .edits, plan: false))
            return Creation(kind: .session, done: done, plan: plan, started: Date(timeIntervalSince1970: at))
        }
        let creations = [
            "a": start("/p", at: 3), "b": start("/q", at: 2), "c": start("/p", at: 1), "d": start("/p", at: 0, done: true), "tree": Creation(kind: .worktree),
        ]
        #expect(HomeView.starting(creations, in: .all).map(\.id) == ["c", "b", "a"])
        #expect(HomeView.starting(creations, in: .project("/p")).map(\.id) == ["c", "a"])
        #expect(HomeView.starting(creations, in: .threads).isEmpty)
    }

    @Test("a start's bar names the branch of the checkout it runs in, or the worktree it makes")
    func launchPlace() {
        let project = Project(path: "/p", name: "Ferry", worktrees: [Worktree(name: "p", path: "/p", branch: "main", isMain: true)])
        func place(_ checkout: Checkout) -> String {
            SessionText.launchPlace(LaunchPlan(spec: LaunchSpec(project: "/p", checkout: checkout, provider: .claude, access: .edits, plan: false)), project: project)
        }
        #expect(place(.worktree("/p")) == "main")
        #expect(place(.new(.init(name: "otter", base: "main"))) == "otter")
        #expect(place(.local("l1")) == "Ferry · Local")
    }

    @Test("a launch into an existing place lists only Preparing and Starting agent, and a new worktree drops copy or setup when off")
    func order() {
        let into = LaunchPlan(spec: LaunchSpec(project: "/p", checkout: .worktree("/p"), provider: .claude, access: .edits, plan: false))
        let new = LaunchPlan(spec: LaunchSpec(project: "/p", checkout: .new(.init(name: "otter", setup: false)), provider: .claude, access: .edits, plan: false))
        #expect(LaunchRow.order(Creation(kind: .session, plan: into)) == ["prepare", "agent"])
        #expect(LaunchRow.order(Creation(kind: .session, plan: new)) == ["prepare", "verify", "fetch", "worktree", "copy", "agent"])
        #expect(LaunchRow.rows(Creation(kind: .session, steps: [.init(step: "prepare")], plan: into)).map(\.label) == ["Preparing", "Starting agent"])
        var made = Creation(kind: .session, steps: [.init(step: "prepare")], madeTree: "/p.worktrees/otter", plan: new)
        #expect(LaunchRow.rows(made).count == 6, "making its worktree on the first run, it lists them all")
        made.again()
        made.reach("prepare", note: nil)
        #expect(LaunchRow.rows(made).map(\.label) == ["Preparing", "Starting agent"], "trying again in the worktree it made runs only the agent's steps")
    }

    @Test("a done step reads how long it took, up to when the next began; the running one has no time yet")
    func took() {
        let t0 = Date(timeIntervalSince1970: 1_000)
        let c = Creation(kind: .session, steps: [.init(step: "prepare", at: t0), .init(step: "verify", at: t0 + 0.5), .init(step: "fetch", at: t0 + 2.75)])
        #expect(c.took(0) == 0.5)
        #expect(c.took(1) == 2.25)
        #expect(c.took(2) == nil)
        #expect(LaunchRow.rows(c).prefix(3).map(\.took) == [0.5, 2.25, nil])
    }
}
