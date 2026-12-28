import Client
import DesignSystem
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

    @Test("closing a worktree's or Local's only session says that it goes too")
    func closing() {
        let worktree = HomeList.Tree(id: "/w/otter", kind: .worktree, label: "Fix login", sessions: ["s"], branch: "fix-login")
        let local = HomeList.Tree(id: "review", kind: .local, label: "Review", sessions: ["s"])
        #expect(RowActions.closeTitle("Fix login", with: nil) == "Close Fix login?")
        #expect(RowActions.closeTitle("Fix login", with: worktree) == "Close Fix login and delete its worktree?")
        #expect(RowActions.closeTitle("Fix login", with: local) == "Close Fix login and delete its Local?")
        #expect(RowActions.closeMessage(with: nil) == "The agent and its terminal end.")
        #expect(RowActions.closeMessage(with: worktree) == "It's the only session there. Its terminals close and its folder is removed, with any uncommitted changes.")
        var shared = worktree
        shared.sessions = ["s", "t"]
        #expect(RowActions.closeMessage(with: shared) == "All 2 sessions there share a terminal and close. Its terminals close and its folder is removed, with any uncommitted changes.")
        #expect(RowActions.closeMessage(with: local) == "It's the only session there. Its terminals close. The project's files stay.")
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

    @Test("Recent lists what isn't in Up next or working, the last to move first")
    func recent() {
        let cards = [
            Sidebar.Card(id: "old", title: "", status: .idle, createdAt: 0, updatedAt: 1),
            Sidebar.Card(id: "new", title: "", status: .idle, createdAt: 0, updatedAt: 3),
            Sidebar.Card(id: "run", title: "", status: .working, createdAt: 0, updatedAt: 4),
            Sidebar.Card(id: "ask", title: "", status: .needsYou, createdAt: 0, updatedAt: 5),
        ]
        #expect(Workspaces.recent(cards, skipping: ["ask"]) == ["new", "old"])
    }

    @Test("each session in a project's scope shows in one group, and an empty scope in none")
    func groups() {
        let cards = [
            Sidebar.Card(id: "idle", title: "", status: .idle, createdAt: 0, updatedAt: 1),
            Sidebar.Card(id: "run", title: "", status: .working, createdAt: 0, updatedAt: 2),
            Sidebar.Card(id: "done", title: "", status: .done, createdAt: 0, updatedAt: 3),
            Sidebar.Card(id: "elsewhere", title: "", status: .needsYou, createdAt: 0, updatedAt: 4),
        ]
        let groups = SessionGroups(upNext: ["elsewhere", "done"], cards: cards, ids: ["idle", "run", "done"])
        #expect(groups.upNext == ["done"] && groups.working == ["run"] && groups.recent == ["idle"])
        let empty = SessionGroups(upNext: ["elsewhere"], cards: cards, ids: [])
        #expect(empty.upNext.isEmpty && empty.working.isEmpty && empty.recent.isEmpty)
    }

    @MainActor
    @Test("the project picker counts what each choice would show, first what waits for you")
    func scopeDetails() {
        func detail(_ upNext: [String], _ working: [String] = []) -> String {
            var groups = SessionGroups(upNext: upNext, cards: [], ids: Set(upNext))
            groups.working = working
            return ScopeChoice(scope: .all, name: "All projects", face: .icon(.layers), groups: [groups]).detail
        }
        #expect(detail([]) == "No sessions")
        #expect(detail([], ["run"]) == "1 session")
        #expect(detail(["done"], ["run"]) == "1 up next · 2 sessions")
        let host = HomeSample.host()
        let view = HomeView(host: host, mac: "m")
        let choices = view.scopeChoices(view.sources)
        #expect(choices.map(\.name) == ["All projects"] + host.homeList().sections.map(\.name) + ["Threads"])
        #expect(choices.last?.detail != "No sessions" && choices[0].groups[0].recent.count >= choices[1].groups[0].recent.count)
    }

    @Test("a search needs every word, in any of a session's fields, whatever the case or accent")
    func matches() {
        let fields = ["Réglages to SwiftData", "Lumen", "settings-swiftdata", "Claude Code"]
        #expect(Workspaces.matches("lumen reglages", in: fields) && Workspaces.matches("  ", in: fields))
        #expect(!Workspaces.matches("lumen codex", in: fields))
    }

    @Test("All machines interleaves sessions by status without losing identical ids, and keeps projects with no known repository apart")
    func allMachines() {
        var hello = Sample.hello
        hello.serverId = "studio"
        hello.hostname = "Studio"
        var other = Sample.agents
        for i in other.indices { other[i].updatedAt += 1 }
        let studio = HostModel.offline(hello: hello, messages: [.projectList(.init(projects: Sample.projects)), .agentList(.init(agents: other))])
        let view = HomeView(host: host, mac: host.mac, machines: [host, studio])
        let sources = view.sources
        let choices = view.scopeChoices(sources)
        #expect(choices.first?.detail == "8 up next · 20 sessions")
        #expect(Set(choices.map(\.scope)).count == choices.count)
        let status = HomeSection.build(sources, grouping: .status, scope: .all, query: "")
        #expect(status.map(\.id) == [.upNext, .working, .recent])
        #expect(status.map(\.count) == [8, 6, 6])
        #expect(status[0].rows.prefix(2).map(\.id) == [.chat(mac: host.mac, agentId: "a-needs-old"), .chat(mac: studio.mac, agentId: "a-needs-old")])
        #expect(status[1].rows.prefix(2).map(\.id) == [.chat(mac: studio.mac, agentId: "a-working"), .chat(mac: host.mac, agentId: "a-working")])
        let projects = HomeSection.build(sources, grouping: .project, scope: .all, query: "")
        #expect(projects.map(\.title) == ["zoes", "website", "zoes", "website"])
        #expect(projects.map(\.machine) == [host.name, host.name, studio.name, studio.name])
        let ids = projects.flatMap(\.rows).map(\.id)
        #expect(ids.count == 20 && Set(ids) == Set(status.flatMap(\.rows).map(\.id)))
        let selection = Scope.project(Sample.projects[0].path, machine: studio.id)
        let filtered = HomeSection.build(sources, grouping: .project, scope: selection, query: "commit graph")
        #expect(filtered.flatMap(\.rows).map(\.id) == [.chat(mac: studio.mac, agentId: "a-working")])
    }

    private func machine(_ id: String, _ projects: [(path: String, name: String, repo: String?)]) -> HostModel {
        var hello = Sample.hello
        (hello.serverId, hello.hostname) = (id, id)
        let agents = projects.enumerated().map { i, p in
            HomeSample.agent("\(id)-\(i)", "\(p.name) work", "claude", cwd: p.path, status: .idle, minutesAgo: i)
        }
        return HostModel.offline(hello: hello, messages: [
            .projectList(.init(projects: projects.map { p in
                Project(path: p.path, name: p.name, worktrees: [Worktree(name: p.name, path: p.path, branch: "main", isMain: true)], repo: p.repo)
            })),
            .agentList(.init(agents: agents)),
        ])
    }

    @Test("All machines lists a repository two machines cloned once, in the list and in the project picker")
    func mergedProjects() {
        let one = machine("one", [("/a/zoes", "zoes", "r/zoes"), ("/a/notes", "notes", nil)])
        let two = machine("two", [("/b/api", "api", "r/api"), ("/b/zoes", "zoes", "r/zoes"), ("/b/notes", "notes", nil)])
        let view = HomeView(host: one, mac: one.mac, machines: [one, two])
        let sections = HomeSection.build(view.sources, grouping: .project, scope: .all, query: "")
        #expect(sections.map(\.title) == ["zoes", "notes", "api", "notes"])
        #expect(sections.map(\.machine) == [nil, "one", "two", "two"])
        #expect(sections[0].rows.map(\.id) == [.chat(mac: one.mac, agentId: "one-0"), .chat(mac: two.mac, agentId: "two-1")])
        let choices = view.scopeChoices(view.sources)
        #expect(choices.map(\.name) == ["All projects", "zoes", "notes · one", "api", "notes · two", "Threads"])
        #expect(choices[1].detail == "2 sessions")
        let filtered = HomeSection.build(view.sources, grouping: .status, scope: choices[1].scope, query: "")
        #expect(filtered.flatMap(\.rows).map(\.session.id) == ["one-0", "two-1"])
        let fromTwo = HomeSection.build(view.sources, grouping: .status, scope: .project("/b/zoes", machine: two.id), query: "")
        #expect(fromTwo.flatMap(\.rows).map(\.session.id) == ["one-0", "two-1"], "a pick made before the first machine loaded")
    }

    @Test("two clones on one machine stay two projects, and another machine's clones pair up with them in order")
    func clonesOnOneMachine() {
        let one = machine("one", [("/a/zoes", "zoes", "r/zoes"), ("/a/zoes-2", "zoes-2", "r/zoes")])
        let two = machine("two", [("/b/zoes", "zoes", "r/zoes"), ("/b/zoes-2", "zoes-2", "r/zoes"), ("/b/zoes-3", "zoes-3", "r/zoes")])
        func paths(_ hosts: HostModel...) -> [[String]] {
            HomeProject.merge(HomeView(host: hosts[0], mac: hosts[0].mac, machines: hosts).sources).map { $0.checkouts.map(\.section.id) }
        }
        #expect(paths(one, two) == [["/a/zoes", "/b/zoes"], ["/a/zoes-2", "/b/zoes-2"], ["/b/zoes-3"]])
        #expect(paths(one) == [["/a/zoes"], ["/a/zoes-2"]])
    }

    @Test("a new session in a shared project starts on the current machine, or on another that can start it")
    func startsWhereItCan() {
        let one = machine("one", [("/a/zoes", "zoes", "r/zoes"), ("/a/web", "web", "r/web")])
        let two = machine("two", [("/b/zoes", "zoes", "r/zoes")])
        let projects = HomeProject.merge(HomeView(host: two, mac: two.mac, machines: [one, two]).sources)
        #expect(projects[0].startingPoint(preferring: two) { _ in true }.section.id == "/b/zoes")
        #expect(projects[0].startingPoint(preferring: two) { $0 === one }.section.id == "/a/zoes")
        #expect(projects[0].startingPoint(preferring: two) { _ in false }.section.id == "/b/zoes")
        #expect(projects[1].startingPoint(preferring: two) { _ in true }.section.id == "/a/web")
    }

    @Test("a delegated question stays with the original project when grouped, filtered or searched")
    func delegatedProject() {
        let root = Sample.agents[4]
        var child = Sample.agents[5], question = Sample.agents[0]
        (child.parent, child.relationship) = (root.id, "subagent")
        (question.parent, question.relationship) = (child.id, "subagent")
        let host = HostModel.offline(hello: Sample.hello, messages: [
            .projectList(.init(projects: Sample.projects)), .agentList(.init(agents: [root, child, question])),
        ])
        let sources = HomeView(host: host, mac: host.mac).sources
        let sections = HomeSection.build(sources, grouping: .project, scope: .all, query: "")
        #expect(sections.map(\.title) == ["zoes"])
        #expect(sections.first?.rows.map(\.session.id) == [question.id, root.id])
        let project = Scope.project(Sample.projects[0].path)
        #expect(sources[0].groups(in: project, matching: "zoes").upNext == [question.id])
    }

    @Test("a thread keeps its delegated question after the chat that started the thread closes")
    func delegatedThread() {
        var thread = Sample.agents[4], question = Sample.agents[0]
        (thread.parent, thread.relationship) = ("closed", "subagent")
        (question.parent, question.relationship) = (thread.id, "subagent")
        let host = HostModel.offline(hello: Sample.hello, messages: [.agentList(.init(agents: [thread, question]))])
        let sources = HomeView(host: host, mac: host.mac).sources
        #expect(host.sessions.upNext == [question.id])
        #expect(sources[0].groups(in: .all).upNext == [question.id])
        let threads = HomeSection.build(sources, grouping: .project, scope: .threads, query: "")
        #expect(threads.flatMap(\.rows).map(\.session.id) == [question.id, thread.id])
    }

    @Test("a worktree being deleted does not move its sessions into Threads")
    func hiddenWorktree() {
        let tree = Sample.projects[0].worktrees[1].path
        let sessions = host.sessions.recent.compactMap { host.sessions.session($0)?.listing }
        let built = HomeList.build(projects: Sample.projects, names: [:], locals: [], localOfTerminal: [:], sessions: sessions, terminalCwds: [], hiding: [tree])
        let source = HomeSource(host: host, mac: host.mac, built: built)
        #expect(source.groups(in: .threads).upNext.isEmpty)
        let projects = HomeSection.build([source], grouping: .project, scope: .all, query: "")
        #expect(!projects.contains { $0.id == .threads })
    }

    @Test("grouping by project leaves out empty projects and keeps sessions outside a checkout in Threads")
    func projectGroups() {
        let host = HomeSample.host()
        let sources = HomeView(host: host, mac: host.mac).sources
        let sections = HomeSection.build(sources, grouping: .project, scope: .all, query: "")
        #expect(sections.map(\.title) == ["Ferry", "Atlas", "Quill", "Lumen", "Threads"])
        #expect(sections.first?.rows.map(\.session.id) == ["wallet", "pay", "golden", "backoff"])
        #expect(sections.flatMap(\.rows).count == host.sessions.recent.count)
        let threads = HomeSection.build(sources, grouping: .project, scope: .threads, query: "sqlite")
        #expect(threads.map(\.id) == [.threads])
        #expect(threads.flatMap(\.rows).map(\.session.id) == ["sqlite"])
    }

    @Test("a row's second line says in a few words what a session wants, or what it is doing")
    func wants() {
        let s = Sample.agents[0]
        #expect(SessionText.state(s, .needsYou, requests: [Sample.permission]) == .state("Wants to run a command", Palette.amber))
        #expect(SessionText.state(s, .needsYou, requests: [Sample.chatQuestion(agentId: s.id)]) == .state("2 questions", Palette.amber))
        #expect(SessionText.state(s, .needsYou, requests: []) == .state("Needs you", Palette.amber))
        #expect(SessionText.state(s, .done, requests: []) == .state("Done", Palette.green))
        #expect(SessionText.state(s, .failed, requests: []) == .state("Stopped with an error", Palette.red))
        #expect(SessionText.state(s, .idle, requests: []) == nil)
        var busy = s
        busy.activity = "Reading index.html"
        #expect(SessionText.state(busy, .working, requests: []) == .text("Reading index.html"))
        busy.activity = ""
        #expect(SessionText.state(busy, .working, requests: []) == nil)
    }

    @Test("a row names its project and real branch, not its worktree's title, and leaves the project out in that project's own list")
    func place() throws {
        var places = SessionPlaces(host.homeList())
        let working = try #require(places.places["a-working"])
        let branch = try #require(working.branch)
        #expect(working.name == "Phone terminal" && branch != working.name)
        #expect(places.parts("a-working", .idle, state: nil, inProject: false) == [.project("zoes"), .text(branch)])
        #expect(places.parts("a-working", .idle, state: nil, inProject: true) == [.branch(branch)])
        places.places["here"] = SessionPlace(project: "zoes", projectPath: "/zoes", kind: .own, name: "Local", branch: nil)
        #expect(places.parts("here", .idle, state: nil, inProject: false) == [.project("zoes")])
        #expect(places.parts("here", .idle, state: nil, inProject: true) == [.local("Local")])
        places.threads = ["t"]
        #expect(places.parts("t", .idle, state: nil, inProject: false) == [.thread])
        #expect(places.parts("unknown", .idle, state: nil, inProject: false).isEmpty)
    }

    @Test("what a session asks for takes the whole line, and Done leaves room for where it ran")
    func stateLeads() {
        let places = SessionPlaces(host.homeList())
        let ask = SessionLine.Part.state("Wants to run a command", Palette.amber)
        let done = SessionLine.Part.state("Done", Palette.green)
        #expect(places.parts("a-working", .needsYou, state: ask, inProject: false) == [ask])
        #expect(places.parts("a-working", .done, state: done, inProject: false).prefix(2) == [done, .project("zoes")])
    }

    @Test("an ask answered in place shows what it would act on: the command, path, query or task")
    func subject() {
        #expect(SessionText.subject(Sample.permission) == "rm -rf build")
        #expect(SessionText.subject(Sample.question) == "Which colour?")
    }

    @Test("a tree's second line is its branch where its name doesn't say it, and says when nothing ran there")
    func treeDetail() {
        #expect(TreeLine.detail(HomeList.Tree(id: "/p", kind: .own, label: "Local 1", place: "main", sessions: ["a"])) == "main")
        #expect(TreeLine.detail(HomeList.Tree(id: "/w", kind: .worktree, label: "fix/x", place: "fix/x", sessions: ["a"])) == "Worktree")
        #expect(TreeLine.detail(HomeList.Tree(id: "l", kind: .local, label: "Local 2", sessions: [])) == "Local · No sessions")
    }

    @Test("a tree shows the agent that moved last, then the others that ran there, each once")
    func treeAgents() {
        #expect(TreeLine.agents([("codex", 1), ("claude", 3), ("codex", 2)]) == ["claude", "codex"])
        #expect(TreeLine.agents([]).isEmpty)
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

    @Test("only short reads and searches with a simple yes or no can be answered on a session row")
    func answersInPlace() {
        #expect(!SessionText.answersInPlace(Sample.permission))
        #expect(!SessionText.answersInPlace(Sample.question))
        var request = PermissionRequest(requestId: "r", agentId: "a", toolName: "Bash", detail: .shell(command: "ls", description: nil))
        #expect(!SessionText.answersInPlace(request))
        request.detail = .shell(command: String(repeating: "x", count: 300), description: "long")
        #expect(!SessionText.answersInPlace(request))
        request.detail = .edit(path: "main.swift", diff: nil)
        #expect(!SessionText.answersInPlace(request))
        request.detail = .write(path: "main.swift", diff: nil)
        #expect(!SessionText.answersInPlace(request))
        request.detail = .task(description: "Run tests", model: nil, tokens: nil, phase: nil)
        #expect(!SessionText.answersInPlace(request))
        request.detail = .read(path: "main.swift")
        #expect(SessionText.answersInPlace(request))
        let query = String(repeating: "x", count: 200 - "Wants to search ".count)
        request.detail = .search(query: query + "x", path: nil)
        #expect(!SessionText.answersInPlace(request))
        request.detail = .search(query: query, path: nil)
        #expect(SessionText.answersInPlace(request))
        request.options = [.init(id: "once", label: "Allow once")]
        #expect(!SessionText.answersInPlace(request))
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

@Suite("A new session's project")
@MainActor
struct NewSessionProjectTests {
    @Test("starting in the empty detail keeps the sidebar's project, worktree or Local")
    func fromSidebar() {
        let host = HostModel.offline(hello: Sample.hello, messages: Sample.snapshot)
        let project = Sample.projects[1]
        let tree = project.worktrees[1].path
        let local = Sample.locals[0]
        let mac = host.mac
        #expect(host.newSession(in: nil) == .newSession(mac: mac, project: nil))
        #expect(host.newSession(in: .project(mac: mac, path: project.path)) == .newSession(mac: mac, project: project.path))
        #expect(host.newSession(in: .worktree(mac: mac, path: tree)) == .newSession(mac: mac, project: project.path, place: tree))
        #expect(host.newSession(in: .local(mac: mac, id: local.id)) == .newSession(mac: mac, project: local.project, place: local.id))
    }

    @Test("a fold keeps the launch on this Mac until it leaves the stack")
    func resumeDraft() {
        let launch = SessionLaunch()
        let host = HostModel.offline(hello: Sample.hello, messages: Sample.snapshot)
        let route = Route.newSession(mac: host.mac, project: nil)
        func show(_ host: HostModel) -> LaunchForm {
            let draft = NewSessionDraft(project: "", place: .newWorktree)
            return launch.resume(LaunchForm(host: host, draft: draft, images: nil), for: route)
        }
        let form = show(host)
        form.draft.prompt = "Trace the layout"
        launch.keep(route)
        #expect(show(host).draft.prompt == "Trace the layout")
        #expect(show(host).images === form.images)
        launch.keep(nil)
        #expect(show(host).draft.prompt.isEmpty)
        show(host).draft.prompt = "Try again"
        #expect(show(HostModel.offline(hello: Sample.hello, messages: Sample.snapshot)).draft.prompt.isEmpty)
    }

    @Test("a fold leaves the started agent for its form until the route or window closes", arguments: [false, true])
    func foldingDuringLaunch(closeWindow: Bool) {
        var launch: SessionLaunch? = SessionLaunch()
        let host = HostModel.offline(hello: Sample.hello, messages: Sample.snapshot)
        let workspace = host.workspace
        let route = Route.newSession(mac: host.mac, project: nil)
        let draft = NewSessionDraft(project: "/p", place: .newWorktree)
        let form = LaunchForm(host: host, draft: draft, images: nil)
        _ = launch?.resume(form, for: route)
        let plan = LaunchPlan(spec: .init(project: "/p", checkout: .worktree("/p"), provider: .claude, access: .edits, plan: false))
        workspace.add(plan, requestId: "r", title: "", place: nil)
        form.requestId = "r"
        workspace.watch("r", true)
        _ = workspace.apply(.agentCreating(.init(requestId: "r", terminalId: "t-a-working", cwd: "/p", setup: false)))
        _ = workspace.apply(.agentList(.init(agents: Sample.agents)))
        form.stopWatching(unlessKeptBy: launch)
        #expect(workspace.takeStarted().isEmpty)
        #expect(workspace.creations["r"]?.agentId == "a-working")
        if closeWindow { launch = nil } else { launch?.keep(nil) }
        #expect(workspace.takeStarted().map(\.agentId) == ["a-working"])
    }

    @Test("a new session from All still starts in the first project")
    func firstProject() {
        let host = HostModel.offline(hello: Sample.hello, messages: Sample.snapshot)
        let view = NewSessionView(host: host, project: .first, place: nil)
        #expect(view.draft.project == host.workspace.projects.first?.path)
    }

    @Test("a new session starts with what was picked for the last one, on each machine's own last project")
    func lastSetup() throws {
        let name = "last-setup-\(UUID().uuidString)"
        let defaults = try #require(UserDefaults(suiteName: name))
        defer { defaults.removePersistentDomain(forName: name) }
        let host = HostModel.offline(hello: Sample.hello, messages: Sample.snapshot)
        func open(_ project: StartProject = .first, _ place: NewSessionDraft.Place? = nil, on machine: HostModel? = nil) -> NewSessionView {
            NewSessionView(host: machine ?? host, project: project, place: place, defaults: defaults)
        }
        #expect(open().draft.project == Sample.projects[0].path)

        let first = open()
        first.pick { $0.pick(project: Sample.projects[1].path) }
        first.pick { $0.pick(provider: .codex) }
        first.pick { ($0.model, $0.effort, $0.options, $0.chat, $0.place) = ("gpt", "high", ["fast": "true"], false, .newLocal) }
        first.pick { ($0.base, $0.account, $0.plan, $0.prompt) = ("dev", "work", true, "Fix it") }
        first.pickAccess("ask")

        let next = open().draft
        #expect(next.project == Sample.projects[1].path && next.place == .newLocal)
        #expect(next.provider == .codex && next.model == "gpt" && next.effort == "high" && next.options == ["fast": "true"] && !next.chat)
        #expect(next.access == .ask && open().form.accessPicked)
        #expect(next.base == nil && next.account == nil && !next.plan && next.prompt.isEmpty)

        let tree = open(.path(Sample.projects[0].path), .tree(Sample.projects[0].path)).draft
        #expect(tree.project == Sample.projects[0].path && tree.place == .tree(Sample.projects[0].path) && tree.provider == .codex)

        var hello = Sample.hello
        hello.serverId = "studio"
        let studio = HostModel.offline(hello: hello, messages: Sample.snapshot)
        #expect(open(on: studio).draft.project == Sample.projects[0].path)
        first.pick(host: studio)
        #expect(LastSetup(from: defaults).machine == studio.id)
        #expect(first.draft.access == .ask && first.draft.model == nil)
        first.pick { $0.chat = true }
        #expect(open().draft.project == Sample.projects[1].path)
        #expect(open().draft.model == "gpt" && open(on: studio).draft.model == nil)

        let bare = HostModel.offline(hello: hello, messages: [.projectList(.init(projects: [Sample.projects[0], Sample.projects[2]]))])
        var kept = LastSetup(from: defaults)
        kept.keep(NewSessionDraft(project: Sample.projects[2].path, place: .newWorktree), on: bare.id, accessPicked: false, canMakeLocal: true)
        kept.save(to: defaults)
        let moving = open(.path(Sample.projects[1].path))
        moving.pick(host: bare)
        #expect(moving.draft.project == Sample.projects[2].path)
        moving.pickAccess("edits")
        moving.pick { $0.access = .full }
        moving.pick(host: host)
        #expect(moving.draft.access == .auto && !moving.form.accessPicked)
    }

    @Test("Full access isn't kept for the next session, and a project that is gone gives way to the first")
    func lastSetupLimits() {
        var last = LastSetup(), draft = NewSessionDraft(project: "/gone", place: .newWorktree)
        draft.access = .full
        last.keep(draft, on: "m", accessPicked: true, canMakeLocal: true)
        var next = NewSessionDraft(project: "", place: .newWorktree)
        #expect(!last.fill(&next, on: "m", canMakeLocal: true) && next.access == .auto)
        #expect(last.project(on: "m", in: Sample.projects) == nil)
        draft.place = .newLocal
        last.keep(draft, on: "m", accessPicked: false, canMakeLocal: true)
        #expect(!last.fill(&next, on: "m", canMakeLocal: false) && next.place == .newWorktree)
        last.keep(next, on: "m", accessPicked: false, canMakeLocal: false)
        #expect(!last.fill(&next, on: "m", canMakeLocal: true) && next.place == .newLocal, "a machine that can't make one doesn't forget it")
    }
}
