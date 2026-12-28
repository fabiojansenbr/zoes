import Domain
import Fixtures
import Foundation
import Stores
import Wire

/// Times run back from the start of this minute, where `Elapsed` reads them, so rows read "2m", "3h".
@MainActor
enum HomeSample {
    static let ferry = "/Users/mingo/code/ferry"
    static let walletRetry = "/Users/mingo/.zoes/worktrees/ferry/wallet-retry"
    static let applePay = "/Users/mingo/.zoes/worktrees/ferry/apple-pay"

    static let hello = HelloOk(
        serverId: Sample.mac, hostname: "MacBook Pro", protocolVersion: 3, caps: Caps.phone, protocol: .phone,
        scopes: [.observe, .drive, .approve, .spawn], host: HostState(tailnet: true, keepingAwake: true, terminals: true), version: "0.1.13")

    static func project(_ name: String, trees: [(String, String)] = []) -> Project {
        let root = "/Users/mingo/code/\(name.lowercased())"
        return Project(path: root, name: name, worktrees: [Worktree(name: name.lowercased(), path: root, branch: "main", isMain: true)]
            + trees.map { Worktree(name: $0.0, path: "/Users/mingo/.zoes/worktrees/\(name.lowercased())/\($0.0)", branch: $0.1, isMain: false) },
            repo: "https://github.com/mingo/\(name.lowercased())")
    }

    static let projects: [Project] = [
        project("Ferry", trees: [("wallet-retry", "fix/wallet-retry"), ("apple-pay", "feat/apple-pay"), ("deps", "chore/deps")]),
        project("Atlas", trees: [("map-arcs", "fix/map-arcs"), ("live-activity", "live-activity"), ("offline-tiles", "offline-tiles")]),
        project("Quill", trees: [("drag-reschedule", "drag-reschedule")]),
        project("Lumen", trees: [("settings-swiftdata", "settings-swiftdata")]),
        project("Harbor"),
        project("Orbit"),
    ]

    static func agent(
        _ id: String, _ title: String, _ provider: String, cwd: String, status: AgentStatus, failed: Bool? = nil, minutesAgo: Int,
        pinned: Bool? = nil, activity: String? = nil, chatOnly: Bool? = nil
    ) -> AgentSummary {
        let updated = Int(Date().timeIntervalSince1970 / 60) * 60_000 - minutesAgo * 60_000
        return AgentSummary(
            id: id, terminalId: "t-\(id)", title: title, cwd: cwd, provider: provider, model: nil, effort: "high", access: "edits", status: status,
            failed: failed, attached: true, compacting: nil, pinned: pinned, epoch: 1, maxSeq: 0, providerSessionId: "s-\(id)", createdAt: updated - 600_000,
            updatedAt: updated, project: nil, worktree: nil, mainWorktree: nil, branch: nil, tokensUsed: 0, contextWindow: 1_000_000, origin: "desktop",
            activity: activity, chatOnly: chatOnly, goal: nil)
    }

    static func tree(_ project: String, _ name: String) -> String { "/Users/mingo/.zoes/worktrees/\(project)/\(name)" }

    static let agents: [AgentSummary] = [
        agent("wallet", "Wallet connect retry loop", "claude", cwd: walletRetry, status: .needsYou, minutesAgo: 1, activity: "Permission request"),
        agent("swiftdata", "Migrate settings to SwiftData", "cursor", cwd: tree("lumen", "settings-swiftdata"), status: .needsYou, minutesAgo: 0),
        agent("calendar", "Calendar drag to reschedule", "opencode", cwd: tree("quill", "drag-reschedule"), status: .done, failed: true, minutesAgo: 8),
        agent("arcs", "Flight map arc rendering", "codex", cwd: tree("atlas", "map-arcs"), status: .done, minutesAgo: 12),
        agent("live", "Live Activity for build status", "claude", cwd: tree("atlas", "live-activity"), status: .working, minutesAgo: 3, pinned: true),
        agent("pay", "Apple Pay sheet", "cursor", cwd: applePay, status: .working, minutesAgo: 5, activity: "Editing PaymentSheet.swift"),
        agent("golden", "Golden hour notification", "claude", cwd: ferry, status: .idle, minutesAgo: 2),
        agent("backoff", "Tests for backoff", "codex", cwd: walletRetry, status: .idle, minutesAgo: 4),
        agent("tailscale", "Why does tailscale serve return 502?", "claude", cwd: "/Users/mingo/.zoes/threads/tailscale", status: .idle, minutesAgo: 120,
              chatOnly: true),
        agent("tiles", "Offline map tiles", "antigravity", cwd: tree("atlas", "offline-tiles"), status: .idle, minutesAgo: 180),
        agent("sqlite", "Compare SQLite and Realm for offline", "claude", cwd: "/Users/mingo/.zoes/threads/sqlite", status: .working, minutesAgo: 1,
              chatOnly: true),
        agent("prototype", "Prototype onboarding flow", "claude", cwd: "/Users/mingo/scratch/prototype", status: .idle, minutesAgo: 3 * 1440),
        agent("zsh", "zsh", "codex", cwd: "/Users/mingo/Downloads", status: .idle, minutesAgo: 5 * 1440),
    ]

    static let ask = PermissionRequest(
        requestId: "r-wallet", agentId: "wallet", toolName: "Bash",
        detail: .shell(command: "pnpm add -D @wallet/mock-provider", description: "Add the mock provider"), options: [], feedback: true)

    static let question = PermissionRequest(
        requestId: "r-swiftdata", agentId: "swiftdata", toolName: "AskUserQuestion",
        detail: .other(name: "AskUserQuestion", input: .object(["questions": .array([.object(["question": .string("Keep the old store?")])])]),
                       description: nil))

    static func status(_ tree: String, branch: String, files: Int, added: Int, removed: Int, ahead: Int, pushed: Bool) -> GitStatus {
        GitStatus(
            tree: tree, rev: "r1", branch: branch, upstream: pushed ? "origin/\(branch)" : nil, base: "main", ahead: ahead, behind: 0,
            totals: GitTotals(files: files, added: added, removed: removed, staged: 0), files: [], commits: [])
    }

    static func studio() -> HostModel {
        var hello = hello
        (hello.serverId, hello.hostname) = ("studio", "Studio")
        let agents = [
            agent("studio-receipts", "Email receipts after checkout", "codex", cwd: ferry, status: .working, minutesAgo: 6),
            agent("studio-icons", "Draw the new icon set", "claude", cwd: "/Users/mingo/code/kite", status: .idle, minutesAgo: 30),
        ]
        return HostModel.offline(hello: hello, messages: [
            .agentList(AgentList(agents: agents)), .projectList(ProjectList(projects: [project("Ferry"), project("Kite")])),
        ])
    }

    static func host(empty: Bool = false, droppedFor: TimeInterval? = nil) -> HostModel {
        let messages: [ServerMessage] = empty
            ? [.agentList(AgentList(agents: [])), .projectList(ProjectList(projects: []))]
            : [
                .agentList(AgentList(agents: agents)), .permissionRequest(PermissionAsk(request: ask)), .permissionRequest(PermissionAsk(request: question)),
                .worktreeNames(WorktreeNames(names: [ferry: "Local 1"])), .localList(LocalList(locals: [])), .projectList(ProjectList(projects: projects)),
                .ghStatus(GhStatus(state: .ready)),
            ]
        let host = HostModel.offline(hello: hello, messages: messages, droppedFor: droppedFor)
        guard !empty else { return host }
        host.git.take(status(walletRetry, branch: "fix/wallet-retry", files: 3, added: 45, removed: 2, ahead: 3, pushed: true))
        host.git.take(status(applePay, branch: "feat/apple-pay", files: 7, added: 312, removed: 40, ahead: 5, pushed: false))
        host.github.showList(ferry, GhPrs(items: [
            PrItem(tree: walletRetry, number: 128, title: "Retry wallet connect", state: "OPEN", draft: false, gate: .checksRunning,
                   checks: Checks(passed: 2, failed: 0, pending: 1)),
        ]))
        return host
    }
}
