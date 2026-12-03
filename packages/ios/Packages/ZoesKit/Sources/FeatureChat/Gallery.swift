import ChatModel
import DesignSystem
import Fixtures
import Foundation
import ImageIO
import Stores
import UniformTypeIdentifiers
import SwiftUI
import Wire

/// Chat screens from the fixtures, light and dark: one per transcript scenario, then the composer's states.
public enum ChatGallery {
    static let agentId = "a-gallery"

    @MainActor public static var scenes: [GalleryScene] {
        let transcripts = Sample.chatScenarios.map { scenario in
            Entry(name: "chat-\(scenario.name)", make: { store(Sample.chat(scenario.name)) })
        }
        let composer: [Entry] = [
            Entry(name: "chat-composer-permission", make: { store(Sample.chat("permissions"), requests: [permission]) }),
            Entry(name: "chat-composer-question", make: { store(Sample.chat("every-tool-kind"), requests: [Sample.chatQuestion(agentId: agentId)]) }),
            Entry(name: "chat-composer-observe-only", make: { store(Sample.chat("permissions"), requests: [permission], scopes: [.observe]) }),
            Entry(name: "chat-composer-queue", make: {
                let s = store(Sample.chat("streaming-live"), status: .working)
                for text in ["Then add tests for the error counts", "And update the README"] {
                    s.draft.text = text
                    s.send(queue: true)
                }
                s.draft.text = "Also keep sub-agents as their own rows"
                return s
            }),
            Entry(name: "chat-composer-goal-btw", make: {
                let s = store(Sample.chat("long-markdown"), goal: Goal(objective: "every golden test passes", status: "active", tokensUsed: 16510, tokenBudget: 50000))
                s.ask(btw: "Which crate holds the fold?")
                _ = s.apply(.agentBtw(.init(agentId: agentId, answer: "The fold lives in crates/chat/src/timeline.rs.")))
                return s
            }),
            Entry(name: "chat-composer-pills", make: {
                let goal = Goal(objective: "every golden test passes", status: "active", tokensUsed: 16510, tokenBudget: 50000)
                let s = store(Sample.chat("long-markdown"), goal: goal, chatOnly: true, access: "full")
                s.draft.text = "Keep the lanes stable across refreshes"
                return s
            }),
            Entry(name: "chat-composer-codex", make: { store(Sample.chat("long-markdown"), provider: "codex", model: "gpt-5.5") }),
            Entry(name: "chat-composer-slash", make: {
                let s = store(Sample.chat("empty"))
                s.draft.text = "/"
                return s
            }),
            Entry(name: "chat-open-every-tool-kind", make: { opened(store(Sample.chat("every-tool-kind"))) }),
            Entry(name: "chat-open-subagent-brief-report", make: { opened(store(Sample.chat("subagent-brief-report"))) }),
            Entry(name: "chat-open-errors", make: { opened(store(Sample.chat("errors"))) }),
            Entry(name: "chat-open-background-agents", make: { opened(store(Sample.chat("background-agents"))) }),
            Entry(name: "chat-composer-context-full", make: { store(Sample.chat("code-blocks"), tokens: 184_000, window: 200_000) }),
            Entry(name: "chat-composer-offline", host: { HostModel.offline(hello: Sample.hello, messages: [], droppedFor: 60) }, make: {
                let s = store(Sample.chat("streaming-live"), status: .working)
                s.follow(online: false, mac: "Mingo's MacBook Pro")
                s.draft.text = "Also keep sub-agents as their own rows"
                return s
            }),
            Entry(name: "chat-composer-upload-failed", make: {
                let s = store(Sample.chat("empty"))
                s.draft.images = [.init(id: "a", name: "a.png", path: "/att/a.png")]
                // No Mac takes it in the gallery, so it fails as offline.
                s.attach(Data([1]), name: "b.png")
                s.draft.text = "Why does the graph overlap here?"
                return s
            }),
            Entry(name: "chat-composer-armed", make: {
                let s = store(Sample.chat("empty"))
                s.draft.images = [.init(id: "a", name: "a.png")]
                s.draft.text = "Why does the graph overlap here?"
                s.send()
                return s
            }),
            Entry(name: "chat-composer-closed", make: {
                let s = store(Sample.chat("every-tool-kind"))
                _ = s.apply(.agentList(.init(agents: [])))
                return s
            }),
        ]
        let chats = (transcripts + composer).flatMap { scene in
            [false, true].map { dark in
                let name = dark ? "\(scene.name)-dark" : scene.name
                return GalleryScene(name, dark: dark) {
                    AnyView(NavigationStack {
                        ChatScreen(
                            store: once(name, scene.make), machine: "Mingo's MacBook Pro",
                            host: once(name + "/host") { scene.host?() ?? HostModel.offline(hello: Sample.hello, messages: []) }, openLink: { _ in }, live: false)
                    }
                    .environment(\.frozenNow, Sample.now))
                }
            }
        }
        // iPad split view and Display Zoom leave the bar too narrow for every pill.
        let narrow = [false, true].map { dark in
            GalleryScene(dark ? "chat-composer-pills-narrow-dark" : "chat-composer-pills-narrow", size: CGSize(width: 320, height: 568), dark: dark) {
                let s = store(Sample.chat("long-markdown"), goal: Goal(objective: "every golden test passes", status: "active"), chatOnly: true, access: "full")
                s.draft.text = "Keep the lanes stable across refreshes"
                return AnyView(NavigationStack { ChatScreen(store: s, machine: "Mingo's MacBook Pro", host: HostModel.offline(hello: Sample.hello, messages: []), openLink: { _ in }, live: false) })
            }
        }
        let subAgents = [
            ("chat-subagent-working", "background-agents", "tu-a1"), ("chat-subagent-report", "subagent-brief-report", "tu-t1"),
            ("chat-subagent-gone", "background-agents", "tu-none"),
        ].flatMap { name, chat, call in
            [false, true].map { dark in
                GalleryScene(dark ? "\(name)-dark" : name, dark: dark) {
                    AnyView(NavigationStack {
                        SubAgentScreen(store: once("\(name)-\(dark)") { store(Sample.chat(chat)) }, callId: call, openAgent: { _ in }, openLink: { _ in }, live: false)
                    }
                    .environment(\.frozenNow, Sample.now))
                }
            }
        }
        return design + chats + narrow + subAgents
    }

    static let walletCwd = "/Users/mingo/dev/wallet"

    static let skills = [
        Command(name: "review-pr", description: "Review the open pull request against its issue"),
        Command(name: "write-tests", description: "Add tests for the files changed in this session"),
        Command(name: "release-notes", description: "Draft release notes from merged pull requests"),
        Command(name: "refactor-plan", description: "Plan a refactor before touching code"),
    ]

    @MainActor static var design: [GalleryScene] {
        [
            frame("6.1", height: 960) { running() },
            frame("6.2", height: 942) { settled() },
            frame("6.10", dark: true) { running() },
            frame("6.11", dark: true) { settled() },
            frame("6.3") { wallet(WalletChat.solo, requests: [WalletChat.permission(agentId: agentId)]) },
            frame("6.4") { asking() },
            frame("6.12", dark: true) { asking() },
            frame("6.5", startAt: firstReply) {
                let s = wallet(WalletChat.running(background: 1, helper: true), goal: goal("active"))
                for text in ["Also log the retry count to Sentry", "Then open a PR against main"] {
                    s.draft.text = text
                    s.send(queue: true)
                }
                return s
            },
            frame("6.6", overlay: .background) { wallet(WalletChat.running(background: 3), goal: goal("paused")) },
            frame("6.13", overlay: .goal) { wallet(WalletChat.solo, goal: goal("active")) },
            frame("6.14", height: 924, overlay: .send) {
                let s = wallet(WalletChat.solo)
                s.draft.text = "Also cap the delay at 10s"
                return s
            },
            frame("6.15", overlay: .more) { wallet(WalletChat.solo) },
            frame("6.16", overlay: .context) { wallet(WalletChat.solo) },
            frame("6.7") {
                let s = settled()
                s.suggest.listed(agentId, skills)
                s.draft.text = "/"
                return s
            },
            frame("6.17") {
                let s = settled()
                s.suggest.listed(agentId, skills)
                s.draft.text = "/re"
                return s
            },
            frame("6.18") {
                let s = settled()
                s.draft.text = "/review-pr focus on the retry logic in @connect.ts"
                return s
            },
            frame("6.21") {
                let s = settled()
                s.draft.text = WalletChat.skillPrompt
                return s
            },
            frame("6.22", dark: true) {
                let s = settled()
                s.draft.text = WalletChat.skillPrompt
                return s
            },
            frame("6.19") { wallet(WalletChat.skill) },
            frame("6.20", dark: true) { wallet(WalletChat.skill) },
            frame("6.8", height: 942) {
                let s = settled()
                s.suggest.filesListed(walletCwd, ["src/wallet/connect.ts", "src/wallet/connection-state.ts", "src/ui/wallet/ConnectButton.tsx", "src/wallet/__tests__/connect.test.ts", "src/sync/sync.ts"])
                s.draft.text = "Also check how @conn"
                return s
            },
            frame("6.9", overlay: .attach) { settled() },
            agent("7.1", height: 942, running: true),
            agent("7.3", running: false),
            GalleryScene("d7.2", size: CGSize(width: 393, height: 890)) {
                let s = once("d7.2/team") { wallet(WalletChat.team) }
                let host = once("d7.2/host", walletHost)
                return AnyView(
                    ZStack(alignment: .bottom) {
                        NavigationStack {
                            ChatScreen(store: once("d7.2") { wallet(WalletChat.running) }, machine: "Mingo's MacBook Pro", host: host, openLink: { _ in }, live: false, git: host.git.changes(walletCwd))
                        }
                        Color.black.opacity(0.32)
                        AgentMapSheet(transcript: s.session.transcript, provider: s.provider, title: WalletChat.title) { _ in }
                            .frame(height: 540)
                            .clipShape(UnevenRoundedRectangle(topLeadingRadius: Radius.sheet, topTrailingRadius: Radius.sheet, style: .continuous))
                    }
                    .environment(\.frozenNow, Sample.now))
            },
        ]
    }

    @MainActor static func agent(_ id: String, height: CGFloat = 890, running: Bool) -> GalleryScene {
        GalleryScene("d\(id)", size: CGSize(width: 393, height: height)) {
            AnyView(NavigationStack {
                SubAgentScreen(store: once("d\(id)") { wallet(WalletChat.explorer(running: running)) }, callId: "tu-ag1", openAgent: { _ in }, openLink: { _ in }, live: false)
            }
            .environment(\.frozenNow, Sample.now))
        }
    }

    @MainActor static func firstReply(_ s: ChatStore) -> String? {
        let last = s.session.transcript.turns.count - 1
        return s.session.rows.firstIndex { if case .text(last, _, _) = $0 { true } else { false } }.map { s.session.ids[$0] }
    }

    static func goal(_ status: String) -> Goal {
        Goal(objective: "Get the wallet timeout tests green and open a PR against main.", status: status, tokensUsed: 48_200)
    }

    @MainActor static func asking() -> ChatStore {
        let s = wallet(WalletChat.solo, requests: [WalletChat.question(agentId: agentId)])
        s.wizard { w in
            _ = w.select(0)
            return .stay
        }
        return s
    }

    @MainActor static func running() -> ChatStore {
        let s = wallet(WalletChat.running)
        for (ix, row) in s.session.rows.enumerated() {
            if case .phase(let turn, let blocks) = row, s.session.transcript.turns[turn].blocks[blocks].contains(where: { $0.call?.agent != nil }) {
                s.toggle(s.session.ids[ix], true)
            }
        }
        return s
    }

    @MainActor static func settled() -> ChatStore {
        let s = wallet(WalletChat.done)
        for id in s.session.ids where id.hasSuffix("#fold") { s.toggle(id, false) }
        return s
    }

    @MainActor static func wallet(_ items: [TimelineItem], requests: [PermissionRequest] = [], goal: Goal? = nil) -> ChatStore {
        store(items, requests: requests, goal: goal, tokens: 420_000, chatOnly: true, title: WalletChat.title, branch: WalletChat.branch, cwd: walletCwd)
    }

    @MainActor static func walletHost() -> HostModel {
        let host = HostModel.offline(hello: Sample.hello, messages: [])
        var status = Sample.gitStatus(files: 3, tree: walletCwd)
        status.branch = WalletChat.branch
        status.totals = GitTotals(files: 3, added: 45, removed: 2, staged: 0)
        host.git.take(status)
        return host
    }

    @MainActor static func frame(
        _ id: String, height: CGFloat = 890, dark: Bool = false, overlay: ChatOverlay? = nil,
        startAt: (@MainActor (ChatStore) -> String?)? = nil, make: @escaping @MainActor () -> ChatStore
    ) -> GalleryScene {
        GalleryScene("d\(id)", size: CGSize(width: 393, height: height), dark: dark) {
            let host = once("d\(id)/host", walletHost)
            let more = ["Changes", "Files", "Pull request"].map { ChatMenuItem(title: $0, icon: $0 == "Changes" ? .commit : $0 == "Files" ? .folder : .prOpen) {} }
            let store = once("d\(id)", make)
            return AnyView(NavigationStack {
                ChatScreen(
                    store: store, machine: "Mingo's MacBook Pro", host: host, openLink: { _ in }, live: false, git: host.git.changes(walletCwd), more: more,
                    overlay: overlay, startAt: startAt?(store))
            }
            .environment(\.frozenNow, Sample.now)
            .environment(\.promptImages, attachments))
        }
    }

    static let attachments = Dictionary(uniqueKeysWithValues: ["/att/field.png", "/att/horizon.png"].compactMap { path in attachment(path).map { (path, $0) } })

    private static func attachment(_ path: String) -> Data? {
        let dither =
            path.hasSuffix("horizon.png")
            ? Dither(.horizon, palette: [0xF6E7DCFF, 0xEDB396FF, 0xE08A62FF, 0xB8582FFF], cell: 1, fade: 0...1, seed: 21)
            : Dither(.field, palette: [0xF1F0F7FF, 0xD9D5EEFF, 0xB1AAE3FF, 0x7F70D6FF], cell: 1, fade: 0...1, seed: 5)
        let side = 28
        var pixels = dither.pixels(cols: side, rows: side)
        let out = NSMutableData()
        guard
            let context = CGContext(
                data: &pixels, width: side, height: side, bitsPerComponent: 8, bytesPerRow: side * 4, space: CGColorSpaceCreateDeviceRGB(),
                bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue),
            let image = context.makeImage(), let png = CGImageDestinationCreateWithData(out, UTType.png.identifier as CFString, 1, nil)
        else { return nil }
        CGImageDestinationAddImage(png, image, nil)
        return CGImageDestinationFinalize(png) ? out as Data : nil
    }

    @MainActor private static var made: [String: AnyObject] = [:]

    /// A scene's store or Mac, made once. Made in the scene's body, each redraw would bring a new one, dropping what was
    /// typed, and the body, having read the new one as the fixture set it up, would redraw again as it settles.
    @MainActor static func once<T: AnyObject>(_ key: String, _ make: () -> T) -> T {
        if let made = made[key] as? T { return made }
        let new = make()
        made[key] = new
        return new
    }

    struct Entry {
        let name: String
        /// Connected unless given.
        var host: (@MainActor () -> HostModel)?
        let make: @MainActor () -> ChatStore
    }

    static var permission: PermissionRequest {
        var p = Sample.permission
        p.agentId = agentId
        return p
    }

    /// Every fold, phase and step opened, to show the work they hide.
    @MainActor
    static func opened(_ s: ChatStore) -> ChatStore {
        for id in s.session.ids where id.hasSuffix("#fold") || id.contains("#p") { s.toggle(id, false) }
        for case .phase(let turn, let blocks) in s.session.rows {
            let id = s.session.ids[s.session.rows.firstIndex(of: .phase(turn: turn, blocks: blocks))!]
            for b in blocks { s.toggle("\(id)/\(b)", false) }
        }
        return s
    }

    /// A store holding `items`, as a chat opened on them shows them; working when its last turn is open.
    @MainActor
    static func store(
        _ items: [TimelineItem], status: AgentStatus? = nil, requests: [PermissionRequest] = [], scopes: [Scope]? = nil, goal: Goal? = nil,
        tokens: Int = 48_000, window: Int = 1_000_000, chatOnly: Bool? = nil, access: String = "edits", provider: String = "claude",
        model: String = "claude-opus-5-5", title: String = "Port the commit graph lanes", branch: String = "mobile/chat",
        cwd: String = "/Users/mingo/dev/zoes"
    ) -> ChatStore {
        let open = fold(items).turns.last.map { $0.end == nil } ?? false
        let agent = AgentSummary(
            id: agentId, terminalId: "t-\(agentId)", title: title, cwd: cwd, provider: provider,
            model: model, effort: "high", access: access, status: status ?? (open ? .working : .idle), attached: true, epoch: 1,
            maxSeq: items.last?.seq ?? 0, createdAt: Sample.now - 600_000, updatedAt: Sample.now, branch: branch, tokensUsed: tokens,
            contextWindow: window, chatOnly: chatOnly, goal: goal)
        var hello = Sample.hello
        if let scopes { hello.scopes = scopes }
        let s = ChatStore(agentId: agentId, clock: { Sample.now })
        s.seed(agent, requests: requests, hello: hello)
        _ = s.apply(.agentTimeline(.init(agentId: agentId, epoch: 1, items: items, hasOlder: false, maxSeq: agent.maxSeq)))
        s.flush()
        return s
    }
}
