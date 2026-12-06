import Client
import Domain
import Fixtures
import Foundation
import SwiftUI
@testable import Stores
import Testing
import Wire
@testable import FeatureSessions

private let utc = TimeZone(secondsFromGMT: 0)!

@Suite("Session text")
struct SessionTextTests {
    @Test("a session's second line is what failed, else what it is doing, else a status its glyph alone can't tell apart, else its model")
    func detail() {
        let needs = Sample.agents.first { $0.id == "a-needs" }!
        #expect(SessionText.detail(needs, .needsYou) == "Approve Bash: rm -rf build")
        let compacting = Sample.agents.first { $0.id == "a-compacting" }!
        #expect(SessionText.detail(compacting, .working) == "Compacting…")
        var failed = Sample.agents.first { $0.id == "a-failed" }!
        #expect(SessionText.detail(failed, .failed) == "Failed")
        failed.error = "API Error: 529 overloaded"
        #expect(SessionText.detail(failed, .failed) == "API Error: 529 overloaded")
        let working = Sample.agents.first { $0.id == "a-working" }!
        #expect(SessionText.detail(working, .working) == "Opus 5.5")
        let idle = Sample.agents.first { $0.id == "a-chat" }!
        #expect(SessionText.detail(idle, .idle) == "Sonnet 5")
        #expect(SessionText.detail(idle, .idle, model: false) == nil, "a row that names its model on its own line")
        #expect(SessionText.detail(needs, .needsYou, model: false) == "Approve Bash: rm -rf build")
    }

    @Test("pocketd's steps read as what is happening, and an unknown one as itself")
    func steps() {
        #expect(SessionText.step("worktree") == "Creating git worktree")
        #expect(SessionText.step("setup") == "Setting up")
        #expect(SessionText.step("agent") == "Starting agent")
        #expect(SessionText.step("warmup") == "Warmup")
    }

    @Test("an account shows the fuller of its usage windows")
    func account() {
        #expect(SessionText.account(Sample.accounts[0]) == "Work · 42%")
        #expect(SessionText.account(Sample.accounts[2]) == "Not signed in")
    }
}

@Suite("Places")
struct PlacesTests {
    @Test("a session starts in a new Worktree or Local as on the desktop, each as the Mac allows")
    func options() {
        #expect(Places.options(canManage: true, canSpawn: true).map(\.label) == ["Worktree", "Local"])
        #expect(Places.options(canManage: false, canSpawn: true).map(\.place) == [.newWorktree])
        #expect(Places.options(canManage: false, canSpawn: false).isEmpty)
    }

    @Test("a session asked for from a workspace's row names that workspace, only in its own project")
    func existing() {
        let project = Sample.projects[0]
        let calm = "/Users/mingo/.worktrees/zoes/calm-otter"
        #expect(Places.existing(.tree(calm), project: project, locals: [], names: Sample.worktreeNames)?.label == "Phone terminal")
        #expect(Places.existing(.tree(project.path), project: project, locals: [], names: [:])?.label == "Local")
        #expect(Places.existing(.local("review"), project: project, locals: Sample.locals, names: [:])?.label == "Review")
        #expect(Places.existing(.tree(calm), project: Sample.projects[1], locals: [], names: [:]) == nil)
        #expect(Places.existing(.newWorktree, project: project, locals: [], names: [:]) == nil)
    }

    @Test("a new worktree starts from main as pocketd picks it, or from the checkout's branch before branches are listed")
    func defaultBase() {
        let project = Sample.projects[0]
        #expect(Places.defaultBase(project: project, branches: Sample.branches) == "main")
        #expect(Places.defaultBase(project: project, branches: nil) == project.worktrees.first(where: \.isMain)?.branch)
        #expect(Places.defaultBase(project: Project(path: "/p", name: "p", worktrees: []), branches: nil) == nil)
    }

    @Test("a new worktree can't take a branch's name, local or on origin, or a worktree's folder")
    func taken() {
        let taken = Places.taken(project: Sample.projects[0], branches: Sample.branches)
        #expect(taken.isSuperset(of: ["main", "fix/login", "feature/push", "calm-otter", "fix-login"]))
    }
}

@Suite("Row actions")
struct RowActionsTests {
    @Test("the confirm before a forced delete counts the commits the branch alone holds")
    func lost() {
        #expect(RowActions.lostTitle(1, branch: "fix-login") == "Delete fix-login and its 1 unpushed commit?")
        #expect(RowActions.lostTitle(3, branch: "fix-login") == "Delete fix-login and its 3 unpushed commits?")
        #expect(RowActions.lostMessage(1) == "That commit is on no other branch, remote or tag, so it will be lost.")
        #expect(RowActions.lostMessage(3) == "Those 3 commits are on no other branch, remote or tag, so they will be lost.")
    }

    @Test("a pull to refresh that failed says why, but not while offline or once cancelled")
    func refreshNote() {
        #expect(HomeView.refreshNote(DaemonError.timedOut, mac: "Studio", online: true) == "Couldn't refresh · Studio didn't answer in time")
        #expect(HomeView.refreshNote(DaemonError.offline, mac: "Studio", online: false) == nil)
        #expect(HomeView.refreshNote(DaemonError.cancelled, mac: "Studio", online: true) == nil)
        #expect(HomeView.refreshNote(CancellationError(), mac: "Studio", online: true) == nil)
        #expect(HomeView.refreshNote(nil, mac: "Studio", online: true) == nil)
    }
}

@Suite("Automation text")
struct AutomationTextTests {
    @Test("a schedule reads as days at a time, or as an interval")
    func when() {
        let days = { (d: [Int]) in AutomationText.when(.days(d, time: "09:00")) }
        #expect(days([0, 1, 2, 3, 4, 5, 6]) == "Every day at 09:00")
        #expect(days([5, 4, 3, 2, 1]) == "Weekdays at 09:00")
        #expect(days([6, 0]) == "Weekends at 09:00")
        #expect(days([5]) == "Fridays at 09:00")
        #expect(days([0, 5, 1]) == "Mon, Fri, Sun at 09:00")
        #expect([30, 60, 120, 1440, 2880, 90].map { AutomationText.when(.interval(everyMin: $0)) }
            == ["Every 30 minutes", "Every hour", "Every 2 hours", "Every day", "Every 2 days", "Every 90 minutes"])
        #expect(AutomationText.when(.webhook) == "On a webhook")
    }

    @Test("the next run shows only while an automation is on")
    func trigger() {
        let on = Sample.automations.automations[0]
        #expect(AutomationText.trigger(on, now: Sample.now, timeZone: utc) == "Weekdays at 09:00 · next Sun 09:00")
        let off = Sample.automations.automations[1]
        #expect(AutomationText.trigger(off, now: Sample.now, timeZone: utc) == "Every 12 hours")
    }

    @Test("the last run says what needs a look, or how it ended and how long ago")
    func last() {
        let runs = Sample.automations.runs
        #expect(AutomationText.last(runs[0], now: Sample.now) == "Running")
        #expect(AutomationText.last(runs[1], now: Sample.now) == "Succeeded · yesterday")
        let failed = Run(id: "r", automationId: "a", status: .failed, trigger: "schedule", startedAt: Sample.now - 3 * 3_600_000)
        #expect(AutomationText.last(failed, now: Sample.now) == "Failed · 3h ago")
    }

    @Test("a run's age reads in minutes, hours, yesterday, then days")
    func ago() {
        let minute = 60_000
        let ages = [0, 5 * minute, 6 * 60 * minute, 30 * 60 * minute, 72 * 60 * minute].map { AutomationText.ago(1_000_000_000 - $0, now: 1_000_000_000) }
        #expect(ages == ["just now", "5m ago", "6h ago", "yesterday", "3d ago"])
    }

    @Test("a good run shows the seal, one that needs a look its status, a skipped one nothing")
    func mark() {
        let mark = { (status: RunStatus) in AutomationText.mark(Run(id: "r", automationId: "a", status: status, trigger: "schedule", startedAt: 0)) }
        #expect(mark(.succeeded) == .seal)
        #expect(mark(.failed) == .status(.failed))
        #expect(mark(.running) == .status(.working))
        #expect(mark(.waiting) == .status(.needsYou))
        #expect(mark(.skipped) == nil)
    }
}

@Suite("Workspaces")
struct WorkspacesTests {
    @Test("a project's avatar takes the first letters of its first two words, or of its one word")
    func initials() {
        #expect(Workspaces.initials("glow-me") == "GM")
        #expect(Workspaces.initials("regulations_api_ingestion") == "RA")
        #expect(Workspaces.initials("employer backend") == "EB")
        #expect(Workspaces.initials("zoes") == "ZO")
        #expect(Workspaces.initials("") == "?")
    }

    @Test("a roll-up reads as a count and the status those sessions have, in the domain's words; idle ones say nothing")
    func rollUp() {
        #expect(Workspaces.label(.working, count: 2) == "2 working")
        #expect(Workspaces.label(.needsYou, count: 1) == "1 needs you")
        #expect(Workspaces.label(.failed, count: 1) == "1 failed")
        #expect(Workspaces.label(.done, count: 2) == "2 done")
        #expect(Workspaces.label(.idle, count: 3) == nil)
    }

    @Test("one failed and two done read as 1 failed, with the whole breakdown for VoiceOver")
    func breakdown() {
        let statuses: [Status] = [.done, .failed, .done, .idle]
        let roll = Sidebar.rollUp(statuses)!
        #expect(Workspaces.label(roll.status, count: roll.count) == "1 failed")
        #expect(Workspaces.breakdown(statuses) == "1 failed, 2 done")
    }

    @Test("working lists the sessions working now, the last to move first")
    func working() {
        let cards = [
            Sidebar.Card(id: "run-old", title: "", status: .working, createdAt: 0, updatedAt: 10),
            Sidebar.Card(id: "wait", title: "", status: .needsYou, createdAt: 0, updatedAt: 5),
            Sidebar.Card(id: "run-new", title: "", status: .working, createdAt: 0, updatedAt: 20),
        ]
        #expect(Workspaces.working(cards) == ["run-new", "run-old"])
    }

    @Test("a project's line counts its worktrees and Locals")
    func projectLine() {
        #expect(Workspaces.line(worktrees: 2, locals: 1) == "2 worktrees · 1 Local")
        #expect(Workspaces.line(worktrees: 1, locals: 0) == "1 worktree")
        #expect(Workspaces.line(worktrees: 0, locals: 2) == "2 Locals")
        #expect(Workspaces.line(worktrees: 0, locals: 0) == "No worktrees")
    }

    @Test("a project's corner dot shows the most urgent session that wants a look, and none for work alone")
    func alert() {
        #expect(Workspaces.alert([.done, .failed, .needsYou]) == .needsYou)
        #expect(Workspaces.alert([.done, .failed]) == .failed)
        #expect(Workspaces.alert([.working, .done]) == .done)
        #expect(Workspaces.alert([.working, .idle]) == nil)
    }

    @Test("the home header says how the Mac is reached and how many sessions it holds")
    func headerStatus() {
        #expect(HomeHeader.status(.online, sessions: 1) == "Connected over Tailscale · 1 session")
        #expect(HomeHeader.status(.reconnecting, sessions: 40) == "\(Reachability.reconnecting.label) · 40 sessions")
    }

    @Test("a worktree's header names its branch against its base, and the bare branch before git answers")
    func branchLine() {
        let head = GitHead(Sample.gitStatus(files: 1))
        #expect(TreeHeader.branchLine(branch: nil, head: head) == nil)
        #expect(TreeHeader.branchLine(branch: "fix", head: nil) == "fix")
        #expect(TreeHeader.branchLine(branch: "fix", head: head) == "fix from main · 4 ahead")
    }

    @Test("the first load waits while the banner says reconnecting, and says why once it says it can't reach the Mac")
    func firstLoad() {
        #expect(FirstLoad.waits(.connecting))
        #expect(FirstLoad.waits(.reconnecting))
        #expect(!FirstLoad.waits(.unreachable))
    }

    @Test("a tree with no pull request says what one would hold, and nothing when it holds nothing or git hasn't answered")
    func unopened() {
        var head = GitHead(Sample.gitStatus(files: 1))
        #expect(TreeLinks.unopened(head) == "4 ahead of main")
        head.upstream = nil
        #expect(TreeLinks.unopened(head) == "Not pushed yet")
        head.ahead = 0
        #expect(TreeLinks.unopened(head) == nil)
        #expect(TreeLinks.unopened(nil) == nil)
    }
}

@Suite("Home")
@MainActor
struct HomeTests {
    let host = HostModel.offline(hello: Sample.hello, messages: Sample.snapshot)

    @Test("Recent lists what isn't in Up next or working, the last to move first, up to its limit")
    func recent() {
        let cards = [
            Sidebar.Card(id: "old", title: "", status: .idle, createdAt: 0, updatedAt: 1),
            Sidebar.Card(id: "new", title: "", status: .idle, createdAt: 0, updatedAt: 3),
            Sidebar.Card(id: "run", title: "", status: .working, createdAt: 0, updatedAt: 4),
            Sidebar.Card(id: "ask", title: "", status: .needsYou, createdAt: 0, updatedAt: 5),
        ]
        #expect(Workspaces.recent(cards, skipping: ["ask"]) == ["new", "old"])
        #expect(Workspaces.recent(cards, skipping: ["ask"], limit: 1) == ["new"])
    }

    @Test("a session's meta line names its project and branch, or the name its worktree was given, Threads for one in no project, after the pin")
    func meta() throws {
        let places = SessionPlaces(host.homeList())
        let failed = try #require(Sample.agents.first { $0.id == "a-failed" })
        #expect(places.meta("a-failed", pinned: false) == [.project("zoes"), .branch(failed.branch ?? "")])
        #expect(places.meta("a-working", pinned: false) == [.project("zoes"), .branch("Phone terminal")])
        #expect(places.meta("a-failed", pinned: true).first == .icon(.pin))
        var threads = places
        threads.threads = ["t"]
        #expect(threads.meta("t", pinned: false) == [.icon(.sessions), .text("Threads")])
        #expect(places.meta("unknown", pinned: false).isEmpty)
    }

    @Test("an ask answered in place shows what it would act on: the command, path, query or task")
    func subject() {
        #expect(SessionText.subject(Sample.permission) == "rm -rf build")
        #expect(SessionText.subject(Sample.question) == "Which colour?")
    }

    @Test("a project's card lists each worktree and Local with its sessions under it, the project's own checkout last")
    func items() throws {
        let section = try #require(host.homeList().sections.first)
        let items = ProjectScope.items(section.trees)
        let own = try #require(section.trees.first { $0.kind == .own })
        let lastTree = items.last { if case .tree = $0 { true } else { false } }
        #expect(lastTree == .tree(own))
        #expect(items.count == section.trees.count + section.trees.reduce(0) { $0 + $1.sessions.count })
    }

    @Test("a row's id ignores a status change, so the row isn't recreated")
    func itemIds() throws {
        let section = try #require(host.homeList().sections.first)
        var changed = section.trees
        for i in changed.indices { changed[i].rollUp = HomeList.RollUp(status: .failed, count: 9) }
        let before = ProjectScope.items(section.trees)
        let after = ProjectScope.items(changed)
        #expect(before.map(\.id) == after.map(\.id))
        #expect(Set(before.map(\.id)).count == before.count)
    }

    @Test("a tree's line names it, with its branch where the two differ")
    func treeName() {
        let tree = HomeList.Tree(id: "/p", kind: .own, label: "Local 1", place: "main", sessions: [])
        #expect(TreeLine.name(tree) == "Local 1 · main")
        #expect(TreeLine.name(HomeList.Tree(id: "/w", kind: .worktree, label: "fix/x", place: "fix/x", sessions: [])) == "fix/x")
    }
}

@Suite("Up next text")
struct UpNextTextTests {
    @Test("a Needs you row shows the ask it waits on, a Failed row what failed, else what the session is doing")
    func look() {
        let needs = Sample.agents.first { $0.id == "a-needs" }!
        #expect(SessionText.look(needs, .needsYou, requests: [Sample.permission]) == "Wants to run rm -rf build")
        #expect(SessionText.look(needs, .needsYou, requests: [Sample.question]) == "Which colour?")
        #expect(SessionText.look(needs, .needsYou, requests: []) == "Approve Bash: rm -rf build")
        var failed = Sample.agents.first { $0.id == "a-failed" }!
        #expect(SessionText.look(failed, .failed, requests: []) == "Failed")
        failed.activity = "Running tests"
        #expect(SessionText.look(failed, .failed, requests: []) == "Running tests")
        failed.error = "API Error: 529 overloaded"
        #expect(SessionText.look(failed, .failed, requests: []) == "API Error: 529 overloaded")
        let working = Sample.agents.first { $0.id == "a-working" }!
        #expect(SessionText.look(working, .working, requests: []) == "Opus 5.5")
    }

    @Test("a row leads with what the session asks or what failed, and otherwise its title")
    func headline() {
        let needs = Sample.agents.first { $0.id == "a-needs" }!
        #expect(SessionText.headline(needs, .needsYou, requests: [Sample.permission]) == "Wants to run rm -rf build")
        #expect(SessionText.headline(needs, .needsYou, requests: []) == SessionText.title(needs))
        var failed = Sample.agents.first { $0.id == "a-failed" }!
        #expect(SessionText.headline(failed, .failed, requests: []) == SessionText.title(failed))
        failed.error = "API Error: 529 overloaded"
        #expect(SessionText.headline(failed, .failed, requests: []) == "API Error: 529 overloaded")
        #expect(SessionText.headline(failed, .working, requests: []) == SessionText.title(failed))
    }

    @Test("a finished session says how it ended, and one still going doesn't")
    func outcome() {
        #expect(SessionText.outcome(.failed) == "Failed")
        #expect(SessionText.outcome(.done) == "Finished")
        #expect(SessionText.outcome(.working) == nil)
        #expect(SessionText.outcome(.needsYou) == nil)
    }

    @Test("only a plain yes or no, short enough to read whole, is answered on its row")
    func answersInPlace() {
        #expect(SessionText.answersInPlace(Sample.permission))
        #expect(!SessionText.answersInPlace(Sample.question))
        let long = PermissionRequest(requestId: "r", agentId: "a", toolName: "Bash", detail: .shell(command: String(repeating: "x", count: 300), description: "long"))
        #expect(!SessionText.answersInPlace(long))
    }

    @Test("a launch says where it starts: the new branch and its base, a worktree's folder, or the project's Local")
    func launchWhere() {
        func plan(_ checkout: Checkout, worktree: ClientMessage.WorktreeCreate? = nil) -> LaunchPlan {
            var p = LaunchPlan(spec: LaunchSpec(project: "/p/app", checkout: checkout, provider: .claude, access: .edits, plan: false))
            p.worktree = worktree
            return p
        }
        #expect(SessionText.launchWhere(plan(.worktree("/p/app"), worktree: .init(requestId: "", project: "/p/app", name: "fix-it", base: "main")), project: "app") == "fix-it from main")
        #expect(SessionText.launchWhere(plan(.worktree("/p/app"), worktree: .init(requestId: "", project: "/p/app", name: "", pr: 42)), project: "app") == "PR #42")
        #expect(SessionText.launchWhere(plan(.new(.init(name: "otter"))), project: "app") == "otter")
        #expect(SessionText.launchWhere(plan(.new(.init(name: ""))), project: "app") == "New worktree")
        #expect(SessionText.launchWhere(plan(.worktree("/p/app.worktrees/calm-otter")), project: "app") == "calm-otter")
        #expect(SessionText.launchWhere(plan(.local("l1")), project: "app") == "app · Local")
        #expect(SessionText.launchWhere(plan(.local("l1")), project: nil) == "Local")
    }

    @Test("the steps still to come are those after the last one reported")
    func stepsLeft() {
        #expect(SessionText.stepsLeft(after: "copy") == ["setup", "agent"])
        #expect(SessionText.stepsLeft(after: "agent") == [])
        #expect(SessionText.stepsLeft(after: nil) == [])
    }

    @Test("a pull request reads as its number, Draft, and its checks, and its badge takes the colour of what it waits on")
    func pullRequest() {
        let item = PrItem(tree: "/t", number: 42, title: "", state: "OPEN", draft: false, gate: .checksFailed, checks: .init(passed: 3, failed: 1, pending: 0))
        #expect(SessionText.pullRequest(item) == "#42 · 1 failed · 3 passed")
        #expect(PrBadge.tone(item) == .failed)
        var draft = item
        draft.draft = true
        #expect(SessionText.pullRequest(draft) == "#42 · Draft · 1 failed · 3 passed")
        #expect(PrBadge.tone(draft) == .neutral)
        var running = item
        (running.checks, running.gate) = (.init(passed: 1, failed: 0, pending: 2), .checksRunning)
        #expect(PrBadge.tone(running) == .working)
    }
}

@Suite("Starting a session")
struct StartingTests {
    @Test("a start's row says its step, waits for the Mac when the link dropped, and names the agent it starts")
    func steps() {
        #expect(SessionText.creating(step: nil, waiting: false, provider: "claude") == "Asking your machine…")
        #expect(SessionText.creating(step: "worktree", waiting: false, provider: "claude") == "Creating git worktree…")
        #expect(SessionText.creating(step: "agent", waiting: false, provider: "claude") == "Starting Claude…")
        #expect(SessionText.creating(step: "agent", waiting: false, provider: "opencode") == "Starting OpenCode…")
        #expect(SessionText.creating(step: "agent", waiting: false, provider: "omp") == "Starting omp…")
        #expect(SessionText.creating(step: "agent", waiting: false, provider: "gemini") == "Starting Gemini…")
        #expect(SessionText.creating(step: "agent", waiting: true, provider: "claude") == "Waiting for your machine…")
    }

    @Test("Start says why it waits on the Mac: offline first, then agents still loading")
    func waiting() {
        #expect(NewSessionView.waiting(online: false, providers: false, failed: false, mac: "Studio") == "Studio isn't connected. Start turns on when it's back.")
        #expect(NewSessionView.waiting(online: true, providers: false, failed: false, mac: "Studio") == "Loading agents from Studio…")
        #expect(NewSessionView.waiting(online: true, providers: false, failed: true, mac: "Studio") == nil)
        #expect(NewSessionView.waiting(online: true, providers: true, failed: false, mac: "Studio") == nil)
    }

    @Test("a start is titled by its prompt's first line and listed in the worktree or Local it runs in")
    func row() {
        #expect(NewSessionView.title("  Fix the login\nand the tests") == "Fix the login")
        #expect(NewSessionView.title("") == "")
        #expect(NewSessionView.key(.worktree("/w"), makesWorktree: false) == "/w")
        #expect(NewSessionView.key(.local("local-1"), makesWorktree: false) == "local-1")
        #expect(NewSessionView.key(.worktree("/p"), makesWorktree: true) == nil)
        #expect(NewSessionView.key(.new(NewWorktree(name: "x")), makesWorktree: false) == nil)
    }

    @Test("a route's place is a Local when one has that id, else a worktree")
    func place() {
        #expect(Places.place(key: "review", locals: Sample.locals) == .local("review"))
        #expect(Places.place(key: "/w/calm-otter", locals: Sample.locals) == .tree("/w/calm-otter"))
    }
}

@Suite("Tree links")
struct TreeLinksTests {
    @Test("Changes counts the changed files, and says No changes at none")
    func changes() {
        #expect(TreeLinks.changes(nil) == nil)
        #expect(TreeLinks.changes(0) == "No changes")
        #expect(TreeLinks.changes(1) == "1 file")
        #expect(TreeLinks.changes(1_200) == "1200 files")
    }

    @Test("the pull request tile names the PR, offers to create one once gh is ready, and hides without a GitHub remote or on a Mac that can't read GitHub")
    func pullRequest() {
        let item = PrItem(tree: "/t", number: 7, title: "", state: "OPEN", draft: false, gate: .ready, checks: .init(passed: 2, failed: 0, pending: 0))
        #expect(TreeLinks.pullRequest(item, gh: .ready, problem: nil, readsGitHub: true) == "Pull request")
        #expect(TreeLinks.pullRequest(nil, gh: .ready, problem: nil, readsGitHub: true) == "Create pull request")
        #expect(TreeLinks.pullRequest(nil, gh: .signedOut, problem: nil, readsGitHub: true) == "Pull request")
        #expect(TreeLinks.pullRequest(item, gh: .ready, problem: .noRemote, readsGitHub: true) == nil)
        #expect(TreeLinks.pullRequest(nil, gh: nil, problem: nil, readsGitHub: false) == nil)
    }
}

@Suite("A place's chats")
@MainActor
struct PlaceChatsTests {
    let host = HostModel.offline(hello: Sample.hello, messages: Sample.snapshot)

    @Test("a worktree's chats are the sessions it lists")
    func worktree() {
        let chats = host.chats(in: .worktree(mac: host.mac, path: "/Users/mingo/.worktrees/zoes/fix-login"))
        #expect(chats.count == 2)
    }

    @Test("a project's chats are those of its main checkout")
    func project() throws {
        let path = Sample.projects[0].path
        let own = try #require(host.homeList().sections.first { $0.id == path }?.trees.first { $0.kind == .own })
        #expect(host.chats(in: .project(mac: host.mac, path: path)) == own.sessions.map { .chat(mac: host.mac, agentId: $0) })
    }

    @Test("a place the Mac doesn't list has no chats")
    func unknown() {
        #expect(host.chats(in: .worktree(mac: host.mac, path: "/nowhere")).isEmpty)
    }
}

@Suite("A swiped row")
struct SwipeRestingTests {
    @Test("a row dragged past half of the band stays open")
    func opens() {
        #expect(Swipe.resting(rest: 0, translation: -60, width: 104) == -104)
    }

    @Test("a row dragged less than half of the band shuts")
    func shuts() {
        #expect(Swipe.resting(rest: 0, translation: -40, width: 104) == 0)
    }

    @Test("dragging an open row back past half shuts it")
    func dragsBack() {
        #expect(Swipe.resting(rest: -104, translation: 60, width: 104) == 0)
        #expect(Swipe.resting(rest: -104, translation: 20, width: 104) == -104)
    }

    @Test("a row dragged from the leading edge doesn't open")
    func oneSided() {
        #expect(Swipe.resting(rest: 0, translation: 200, width: 104) == 0)
        #expect(Swipe.resting(rest: 0, translation: 20, velocity: 3000, width: 104) == 0)
        #expect(Swipe.stretch(200, width: 104) == 0)
    }

    @Test("a short flick opens the band")
    func flicks() {
        #expect(Swipe.resting(rest: 0, translation: -20, velocity: -800, width: 104) == -104)
        #expect(Swipe.resting(rest: 0, translation: -20, velocity: 0, width: 104) == 0)
    }

    @Test("flicking an open row back shuts it")
    func flickShuts() {
        #expect(Swipe.resting(rest: -104, translation: 20, velocity: 3000, width: 104) == 0)
    }

    @Test("a row flicked shut stops at shut, without overshooting")
    func shutsWithoutOvershoot() {
        let spring = Spring(duration: Swipe.settleDuration, bounce: Swipe.bounce(to: 0))
        let pace = Swipe.pace(from: -20, to: 0, velocity: 1500)
        #expect((0...300).allSatisfy { spring.value(target: 1.0, initialVelocity: pace, time: Double($0) / 1000) <= 1 })
    }

    @Test("let go past the band, the row springs back at its own speed, not the finger's")
    func stretchedSpeed() {
        #expect(Swipe.give(-80, width: 104) == 1)
        #expect(Swipe.give(-300, width: 104) < 0.2)
        #expect(Swipe.give(200, width: 104) == 0)
    }

    @Test("past the band the row follows the finger less and less")
    func stretches() {
        #expect(Swipe.stretch(-80, width: 104) == -80)
        let past = Swipe.stretch(-204, width: 104)
        #expect(past < -104 && past > -204)
        #expect(past - Swipe.stretch(-304, width: 104) < -104 - past)
    }
}

@MainActor
@Suite("A session row's More menu")
struct SessionMoreTests {
    @Test("copies the path, and offers Stop only while an agent that can stop works")
    func stopWhileWorking() throws {
        let host = HomeSample.host()
        let working = try #require(host.sessions.session("pay"))
        let idle = try #require(host.sessions.session("backoff"))
        #expect(SessionActions.more(working, canStop: true, action: .constant(nil)).map(\.title) == ["Copy Path", "Stop Agent"])
        #expect(SessionActions.more(working, canStop: false, action: .constant(nil)).map(\.title) == ["Copy Path"])
        #expect(SessionActions.more(idle, canStop: true, action: .constant(nil)).map(\.title) == ["Copy Path"])
    }
}

@Suite("A new session's project")
@MainActor
struct NewSessionProjectTests {
    @Test("a new session from All still starts in the first project")
    func firstProject() {
        let host = HostModel.offline(hello: Sample.hello, messages: Sample.snapshot)
        let view = NewSessionView(host: host, mac: host.mac, project: .first, place: nil)
        #expect(view.draft.project == host.workspace.projects.first?.path)
    }
}
