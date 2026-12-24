import Domain
import Foundation
import Testing
import Wire
@testable import Stores

private let project = "/Users/mingo/dev/zoes"

private func draft(_ place: NewSessionDraft.Place, _ change: (inout NewSessionDraft) -> Void = { _ in }) -> NewSessionDraft {
    var d = NewSessionDraft(project: project, place: place)
    change(&d)
    return d
}

@Suite("New session")
struct NewSessionTests {
    @Test("an existing worktree or Local starts the agent there, with only the choices made")
    func existing() {
        let plan = draft(.tree("/w")) { $0.prompt = "  fix it \n"; $0.model = ""; $0.account = "acc-work" }.plan(taken: [], localId: "l", localName: "Local 1", neverAsks: false)
        #expect(plan.local == nil && plan.worktree == nil)
        #expect(plan.spec == LaunchSpec(project: project, checkout: .worktree("/w"), provider: .claude, access: .edits, plan: false,
                                        prompt: "fix it", account: "acc-work", chat: true))
        #expect(draft(.local("review")).plan(taken: [], localId: "l", localName: "x", neverAsks: false).spec.checkout == .local("review"))
    }

    @Test("another machine keeps the prompt and the project's name, and nothing that names a place on the old one")
    func movesMachine() {
        var d = draft(.tree("/w")) { $0.prompt = "fix it"; $0.base = "origin/dev"; $0.name = "t"; $0.account = "work" }
        let there = [Project(path: "/srv/api", name: "api", worktrees: []), Project(path: "/srv/zoes", name: "zoes", worktrees: [])]
        d.move(from: "zoes", to: there)
        #expect(d.prompt == "fix it" && d.project == "/srv/zoes" && d.place == .newWorktree)
        #expect(d.base == nil && d.name.isEmpty && d.account == nil)
        d.move(from: "gone", to: [])
        #expect(d.project.isEmpty)
    }

    @Test("another machine keeps a model only when it has it too")
    func movesModel() {
        var d = draft(.newWorktree) { $0.model = "sol"; $0.options = ["fast": "true"] }
        d.move(from: nil, to: [], listed: [AgentModel(value: "sol")])
        #expect(d.model == "sol" && d.options == ["fast": "true"])
        d.move(from: nil, to: [])
        #expect(d.model == nil && d.options.isEmpty)
        d.model = "opus"
        d.move(from: nil, to: [])
        #expect(d.model == "opus")
    }

    @Test("a model or effort the new machine's agent doesn't offer goes back to its default")
    func keepsSupported() {
        var d = draft(.newWorktree) { $0.model = "opus"; $0.effort = "max" }
        d.keepSupported(ProviderInfo(id: "claude", available: true, efforts: ["low", "high"], plan: true))
        #expect(d.model == "opus" && d.effort == nil)
        d.effort = "high"
        d.keepSupported(ProviderInfo(id: "claude", available: true, efforts: ["low", "high"], plan: true))
        #expect(d.effort == "high")
        d.keepSupported(nil, listed: [AgentModel(value: "opus")])
        #expect(d.model == "opus")
        d.keepSupported(nil, listed: [AgentModel(value: "sonnet")])
        #expect(d.model == nil)
    }

    @Test("another model keeps only the effort and settings it takes, and a start sends them")
    func anotherModelKeepsWhatItTakes() {
        let fast = ModelSetting(id: "fast", name: "Fast", default: "false", choices: [.init(value: "false", name: "Off"), .init(value: "true", name: "On")])
        let listed = [AgentModel(value: "sol", efforts: ["low", "ultra"], settings: [fast]), AgentModel(value: "luna", efforts: ["low"])]
        var d = draft(.newWorktree) { $0.model = "sol"; $0.effort = "ultra"; $0.options = ["fast": "true"] }
        d.keepSupported(nil, listed: listed)
        #expect(d.effort == "ultra" && d.options == ["fast": "true"])
        #expect(d.plan(taken: [], localId: "l", localName: "L", neverAsks: false).spec.options == ["fast": "true"])
        d.model = "luna"
        d.keepSupported(nil, listed: listed)
        #expect(d.effort == nil && d.options.isEmpty)
    }

    @Test("a new Local is made first under the id the agent then starts in")
    func newLocal() {
        let plan = draft(.newLocal).plan(taken: [], localId: "local-1f", localName: "Local 2", neverAsks: false)
        #expect(plan.local == .init(localId: "local-1f", project: project, name: "Local 2"))
        #expect(plan.spec.checkout == .local("local-1f"))
    }

    @Test("a new worktree off the default base goes in agent.create, named from the prompt when no name is typed")
    func newWorktree() {
        let named = draft(.newWorktree) { $0.prompt = "add dark mode" }.plan(taken: [], localId: "", localName: "", neverAsks: false)
        guard case .new(let new) = named.spec.checkout else { Issue.record("not a new worktree"); return }
        #expect(new.autoName == true && new.name?.isEmpty == false)
        #expect(named.worktree == nil)
        let typed = draft(.newWorktree) { $0.prompt = "x"; $0.name = "dark-mode" }.plan(taken: [], localId: "", localName: "", neverAsks: false)
        #expect(typed.spec.checkout == .new(NewWorktree(name: "dark-mode")))
    }

    @Test("a worktree from a base, a branch or a PR is made with worktree.create first, since a phone can't ask agent.create for one")
    func twoSteps() {
        let base = draft(.newWorktree) { $0.base = "origin/dev"; $0.name = "t" }.plan(taken: [], localId: "", localName: "", neverAsks: false)
        #expect(base.worktree == .init(requestId: "", project: project, name: "t", base: "origin/dev"))
        let branch = draft(.newWorktree) { $0.source = .branch("origin/fix/login") }.plan(taken: [], localId: "", localName: "", neverAsks: false)
        #expect(branch.worktree == .init(requestId: "", project: project, name: "", branch: "fix/login"))
        let pr = draft(.newWorktree) { $0.source = .pr("https://github.com/o/r/pull/118") }.plan(taken: [], localId: "", localName: "", neverAsks: false)
        #expect(pr.worktree?.pr == 118)
        let alone = draft(.newWorktree) { $0.name = "t" }.worktreeCreate(taken: [], setup: false)
        #expect(alone == .init(requestId: "", project: project, name: "t", setup: false), "a worktree made on its own may skip setup")
    }

    @Test("a draft says what stops it: a taken name, no branch, an unreadable PR")
    func problems() {
        #expect(draft(.newWorktree) { $0.name = "main" }.problem(taken: ["main"]) == WorktreeName.takenProblem)
        #expect(draft(.newWorktree) { $0.source = .branch("") }.problem(taken: []) == "Pick a branch")
        #expect(draft(.newWorktree) { $0.source = .pr("soon") }.problem(taken: []) != nil)
        #expect(draft(.tree("/w")) { $0.access = .full }.problem(taken: []) == nil)
        #expect(draft(.tree("/w")).problem(taken: []) == nil)
    }

    @Test("a draft starts on the Mac's own default, else Edits")
    func access() {
        #expect(NewSessionDraft.defaultAccess() == .edits)
        #expect(NewSessionDraft.defaultAccess(mac: "auto") == .auto)
        #expect(NewSessionDraft.defaultAccess(mac: "settings") == .settings)
        #expect(NewSessionDraft.defaultAccess(mac: "nonsense") == .edits)
    }

    @Test("a draft never starts on Full by itself, even when the Mac's default is Full")
    func neverStartsOnFull() {
        #expect(NewSessionDraft.defaultAccess(mac: "full") == .edits)
    }

    @Test("picking another agent drops the model, effort and account picked for the last")
    func provider() {
        var d = draft(.tree("/w")) { $0.model = "opus"; $0.effort = "max"; $0.account = "a"; $0.access = .ask }
        d.pick(provider: .codex)
        #expect(d.provider == .codex && d.model == nil && d.effort == nil && d.account == nil && d.access == .ask)
        d.effort = "high"
        d.pick(provider: "pi")
        #expect(d.provider == "pi" && d.effort == nil && d.plan(taken: [], localId: "l", localName: "x", neverAsks: false).spec.provider == "pi")
    }

    @Test("an agent that never asks before a tool starts with Full whatever the pill held, and Start asks first as picking Full does")
    func neverAsks() {
        for held in [Access.settings, .ask, .edits, .auto] {
            let d = draft(.tree("/w")) { $0.provider = "pi"; $0.access = held }
            #expect(d.access(neverAsks: true) == .full && d.confirmsStart(neverAsks: true), "\(held.rawValue)")
            #expect(d.plan(taken: [], localId: "l", localName: "x", neverAsks: true).spec.access == .full, "\(held.rawValue)")
        }
        let asks = draft(.tree("/w")) { $0.access = .ask }
        #expect(asks.access(neverAsks: false) == .ask && !asks.confirmsStart(neverAsks: false))
        #expect(asks.plan(taken: [], localId: "l", localName: "x", neverAsks: false).spec.access == .ask)
    }

    @Test("Full picked on purpose was already confirmed, so Start doesn't ask again")
    func fullPickedOnPurposeStartsAtOnce() {
        let d = draft(.tree("/w")) { $0.provider = "omp"; $0.access = .full }
        #expect(!d.confirmsStart(neverAsks: true) && !d.confirmsStart(neverAsks: false))
    }

    @Test("until the Mac lists models, only Claude's are offered by name")
    func models() {
        #expect(NewSessionDraft.models(.claude) == ["opus", "sonnet", "haiku"])
        for provider in AgentName.allCases.map(\.rawValue).filter({ $0 != "claude" }) + ["gemini"] {
            #expect(NewSessionDraft.models(ProviderId(rawValue: provider)).isEmpty, "\(provider)")
        }
    }

    @Test("another project starts a fresh worktree: the last one's base, branch, name and workspace don't carry over")
    func anotherProjectStartsFresh() {
        var draft = NewSessionDraft(project: "/a", place: .tree("/a/w"))
        (draft.source, draft.base, draft.name) = (.branch("fix"), "dev", "mine")
        draft.pick(project: "/b")
        #expect(draft.project == "/b" && draft.place == .newWorktree && draft.source == .new && draft.base == nil && draft.name.isEmpty)
        draft.place = .newLocal
        draft.pick(project: "/a")
        #expect(draft.place == .newLocal)
    }

    @Test("attached images go in the first prompt as paths, after what was typed, or alone")
    func imagesGoInThePrompt() {
        let typed = draft(.tree("/w")) { $0.prompt = "match this" }.plan(taken: [], localId: "", localName: "", neverAsks: false, images: ["/att/a.png", "/att/b.png"])
        #expect(typed.spec.prompt == "match this\n\n# Attached images\n\n- /att/a.png\n- /att/b.png")
        let alone = draft(.newWorktree).plan(taken: [], localId: "", localName: "", neverAsks: false, images: ["/att/a.png"])
        #expect(alone.spec.prompt == "# Attached images\n\n- /att/a.png")
        #expect(draft(.tree("/w")).plan(taken: [], localId: "", localName: "", neverAsks: false).spec.prompt == nil)
    }

    @Test("an image still uploading, or one that failed, holds Start until it lands or goes")
    @MainActor
    func startWaitsOnImages() {
        let images = LaunchImages(files: nil, macName: "Studio")
        #expect(!images.blocksStart)
        images.attach(Data([1]), name: "a.png")
        #expect(images.list.first?.reason == "Not connected to Studio")
        #expect(images.blocksStart)
        let id = images.list[0].id
        images.detach(id)
        #expect(!images.blocksStart)
        let uploading = LaunchImages(files: nil, macName: "Studio", list: [.init(id: "x", name: "b.png")])
        #expect(uploading.blocksStart)
        uploading.landed("x", "/att/b.png")
        #expect(!uploading.blocksStart && uploading.list.paths == ["/att/b.png"])
    }

    @Test("an image that couldn't be read says so until the next one is picked")
    @MainActor
    func unreadableImage() {
        let images = LaunchImages(files: nil, macName: "Studio")
        images.unreadable()
        #expect(images.notice == "Couldn't read that image")
        images.attach(Data([1]), name: "a.png")
        #expect(images.notice == nil)
    }

    @Test("images go to another machine whole, keeping none of the first one's paths")
    @MainActor func imagesMove() {
        let images = LaunchImages(files: nil, macName: "Studio")
        images.attach(Data([1]), name: "a.png")
        images.landed(images.list[0].id, "/studio/a.png")
        let moved = images.moved(to: nil, macName: "Mini")
        #expect(moved.list.map(\.name) == ["a.png"] && moved.list[0].path == nil)
        #expect(images.list[0].path == "/studio/a.png")
    }

    @Test("a failed start set up again still has its images to send another machine")
    @MainActor func failedStartKeepsImages() {
        let images = LaunchImages(files: nil, macName: "Studio")
        images.attach(Data([1]), name: "a.png")
        let creation = Creation(kind: .session, images: images)
        #expect(creation.images?.moved(to: nil, macName: "Mini").list.map(\.name) == ["a.png"])
    }

    @Test("setting a failed start up again goes on in the worktree or Local it made, else keeps the place picked")
    func resumed() {
        let draft = NewSessionDraft(project: "/a", place: .newWorktree)
        #expect(draft.resumed(after: Creation(kind: .session)).place == .newWorktree)
        #expect(draft.resumed(after: Creation(kind: .session, madeTree: "/a/w")).place == .tree("/a/w"))
        #expect(draft.resumed(after: Creation(kind: .session, madeLocal: "l1")).place == .local("l1"))
        #expect(draft.resumed(after: Creation(kind: .session, madeLocal: "l1", madeTree: "/a/w")).place == .tree("/a/w"))
    }
}
