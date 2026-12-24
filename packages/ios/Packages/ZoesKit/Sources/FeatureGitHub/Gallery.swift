import DesignSystem
import Fixtures
import Stores
import SwiftUI
import Wire

public enum GitHubGallery {
    @MainActor public static var scenes: [GalleryScene] {
        let tree = Sample.tree
        let now = Sample.now / 1000
        let cleanup = WorktreeCleanup(name: "fix-retry-cap", changes: 0, sessions: 0)
        let wallet = NewPr(branch: "fix/wallet-retry", base: "main", ahead: 8)
        let wcleanup = WorktreeCleanup(name: "fix/wallet-retry", changes: 0, sessions: 0)
        let newPr = NewPr(branch: "fix-retry-cap", base: "origin/main", ahead: 2, commits: [
            CommitRef(sha: "2222222", subject: "Add a test for the cap"), CommitRef(sha: "1111111", subject: "Cap sync retries at five"),
        ])
        let screens: [(String, @MainActor () -> AnyView)] = [
            ("pr-ready", { pr(.init(tree: tree, pr: Sample.readyPullRequest), cleanup: cleanup) }),
            ("pr-draft", { pr(.init(tree: tree, pr: Sample.draftPullRequest)) }),
            ("pr-conflicts", { pr(.init(tree: tree, pr: Sample.conflictingPullRequest)) }),
            ("pr-watch-only", { pr(.init(tree: tree, pr: Sample.pullRequest), fix: FixContext(mac: Sample.mac)) }),
            ("pr-stale", { pr(.init(tree: tree, pr: Sample.pullRequest, stale: true)) }),
            ("pr-offline", { pr(.init(tree: tree, pr: Sample.readyPullRequest), mac: PrMac(id: Sample.mac, name: "Mingo's MacBook", offline: true)) }),
            ("pr-no-remote", { pr(.init(tree: tree, problem: .noRemote)) }),
            ("pr-unreachable", { pr(.init(tree: tree, problem: .failed)) }),
            ("pr-gh-missing", { pr(.init(tree: tree, problem: .missing)) }),
            ("pr-gh-signed-out", { pr(.init(tree: tree, problem: .signedOut)) }),
            ("pr-none-create", { pr(.init(tree: tree), newPr: newPr) }),
            ("pr-detail", { pr(.init(tree: tree, pr: walletPr), newPr: wallet, cleanup: wcleanup, fix: wfix) }),
            ("pr-checks-open", { pr(.init(tree: tree, pr: runningPr), newPr: wallet, cleanup: wcleanup, fix: wfix, checksOpen: true) }),
            ("pr-checking", { pr(.init(tree: tree, pr: checkingPr), newPr: wallet, cleanup: wcleanup, fix: wfix) }),
            ("pr-conflicts-card", { pr(.init(tree: tree, pr: conflictsPr), newPr: wallet, cleanup: wcleanup, fix: wfix) }),
            ("pr-review-required", { pr(.init(tree: tree, pr: reviewPr), newPr: wallet, cleanup: wcleanup, fix: wfix) }),
            ("pr-merging", { pr(.init(tree: tree, pr: walletPr), newPr: wallet, cleanup: wcleanup, fix: wfix, merging: true) }),
            ("pr-merge-failed", { pr(.init(tree: tree, pr: walletPr), newPr: wallet, cleanup: wcleanup, fix: wfix, mergeError: "main moved while merging") }),
            ("pr-long-description", { pr(.init(tree: tree, pr: longPr), newPr: wallet, cleanup: wcleanup, fix: wfix) }),
            ("threads-all", { threads(Sample.pullRequest, now: now, filter: ThreadFilter(resolved: true)) }),
            ("threads-none-open", { threads(Sample.readyPullRequest, now: now, filter: ThreadFilter()) }),
            ("threads-outdated-hidden", {
                threads(Sample.pullRequest { $0.threads = $0.threads.filter(\.outdated) }, now: now, filter: ThreadFilter(outdated: false))
            }),
            ("pr-list-signed-out", { list(GhPrs(items: Sample.pullRequests, problem: .signedOut)) }),
        ]
        let open = ("pr-long-description-open", { @MainActor in pr(.init(tree: tree, pr: longPr), newPr: wallet, cleanup: wcleanup, fix: wfix, descriptionOpen: true) })
        return screens.flatMap { name, view in
            [GalleryScene("github-\(name)", view: view), GalleryScene("github-\(name)-dark", dark: true, view: view)]
        } + [false, true].map { dark in
            GalleryScene("github-\(open.0)\(dark ? "-dark" : "")", size: CGSize(width: 393, height: 1500), dark: dark, view: open.1)
        } + designScenes
    }

    @MainActor private static var designScenes: [GalleryScene] {
        let tree = Sample.tree
        let wallet = NewPr(branch: "fix/wallet-retry", base: "main", ahead: 8, commits: [
            CommitRef(sha: "a3f9c12", subject: "Back off wallet reconnects"), CommitRef(sha: "8e01b7d", subject: "Add tests for timeout path"),
            CommitRef(sha: "51c0e9a", subject: "Extract wallet client"),
        ])
        let cleanup = WorktreeCleanup(name: "fix/wallet-retry", changes: 0, sessions: 0)
        let frames: [(String, @MainActor () -> AnyView)] = [
            ("11.1", { pr(.init(tree: tree, pr: walletPr), newPr: wallet, cleanup: cleanup, fix: wfix) }),
            ("11.2", { pr(.init(tree: tree, pr: failingPr), newPr: wallet, cleanup: cleanup, fix: wfix) }),
            ("11.11", { pr(.init(tree: tree, pr: runningPr), newPr: wallet, cleanup: cleanup, fix: wfix, checksOpen: true) }),
            ("11.12", { pr(.init(tree: tree, pr: checkingPr), newPr: wallet, cleanup: cleanup, fix: wfix) }),
            ("11.13", { pr(.init(tree: tree, pr: conflictsPr), newPr: wallet, cleanup: cleanup, fix: wfix) }),
            ("11.15", { pr(.init(tree: tree, pr: reviewPr), newPr: wallet, cleanup: cleanup, fix: wfix) }),
            ("11.16", { pr(.init(tree: tree, pr: walletPr), newPr: wallet, cleanup: cleanup, fix: wfix, merging: true) }),
            ("11.17", { pr(.init(tree: tree, pr: walletPr), newPr: wallet, cleanup: cleanup, fix: wfix, mergeError: "main moved while merging") }),
            ("11.18", { pr(.init(tree: tree, pr: longPr), newPr: wallet, cleanup: cleanup, fix: wfix) }),
            ("11.3", { threads(commentsPr, now: Sample.now / 1000, filter: ThreadFilter()) }),
            ("11.4", { list(GhPrs(items: walletItems), name: "Ferry") }),
            ("11.5", { createSheet(wallet: NewPr(branch: "feat/apple-pay", base: "main", ahead: 1, commits: [CommitRef(sha: "b17d0aa", subject: "Apple Pay sheet")])) }),
            ("11.6", { pr(.init(tree: tree), newPr: wallet) }),
            ("11.7", { pr(.init(tree: tree, pr: mergedPr), newPr: wallet, cleanup: cleanup, fix: wfix) }),
            ("11.8", {
                AnyView(pr(.init(tree: tree, pr: walletPr), newPr: wallet, cleanup: cleanup, fix: wfix).overlay(alignment: .bottomTrailing) {
                    MenuCard([MenuSection(leadingChecks: true, items: MergeMethod.allCases.map { MenuItem($0.label, checked: $0 == .squash) {} })], width: 250)
                        .padding(.trailing, Space.l).padding(.bottom, 170)
                })
            }),
            ("11.9", { pr(.init(tree: tree), newPr: NewPr(branch: "chore/notes", base: "main", ahead: 0)) }),
            ("11.10", { list(GhPrs(items: []), name: "Ferry") }),
        ]
        return frames.map { id, view in GalleryScene("d\(id)", view: view) }
            + [GalleryScene("d11.19", size: CGSize(width: 393, height: 1500), view: { pr(.init(tree: tree, pr: longPr), newPr: wallet, cleanup: cleanup, fix: wfix, descriptionOpen: true) })]
    }

    private static func thread(_ id: String, _ path: String, _ line: Int, _ hunk: String, _ body: String, resolved: Bool = false) -> ReviewThread {
        ReviewThread(id: id, path: path, line: line, outdated: false, resolved: resolved,
                     comments: [ThreadComment(author: "Mira R.", body: body, at: Sample.now / 1000 - 720, hunk: hunk)])
    }

    private static func edit(_ pr: PullRequest, _ change: (inout PullRequest) -> Void) -> PullRequest {
        var pr = pr
        change(&pr)
        return pr
    }

    private static let walletThreads = [
        thread("a", "connect.ts", 20, "+ catch { await sleep(BASE_MS * 2 ** i) }", "Swallowing the error loses the cause. Keep the last error and attach it to WalletTimeout."),
        thread("b", "session.ts", 53, "+ if (!res) return connectWithRetry(opts)", "Should this respect the user cancelling the sheet?"),
    ]

    private static let walletPr = Sample.pullRequest {
        $0.number = 128
        $0.title = "Back off wallet reconnects"
        $0.url = "https://github.com/acme/ferry/pull/128"
        $0.base = "main"
        $0.checks = Checks(passed: 2, failed: 0, pending: 1)
        $0.runs = [CheckRun(name: "build", outcome: "passed"), CheckRun(name: "test", outcome: "passed"), CheckRun(name: "lint", outcome: "pending")]
        $0.review = nil
        $0.reviews = []
        $0.requested = ["dana-w"]
        $0.mergeable = "MERGEABLE"
        $0.gate = .ready
        $0.threads = walletThreads
        $0.body = "Retries wallet connect 3× with exponential backoff and surfaces `WalletTimeout` instead of looping."
        $0.author = "mira-t"
        $0.labels = nil
        $0.closingIssues = [ClosingIssue(number: 212, title: "Wallet connect loops on timeout")]
    }

    private static let runningPr = edit(walletPr) {
        $0.checks = Checks(passed: 1, failed: 0, pending: 2)
        $0.runs = [CheckRun(name: "build", outcome: "passed"), CheckRun(name: "test", outcome: "pending"), CheckRun(name: "lint", outcome: "pending")]
        $0.gate = .checksRunning
    }

    private static let checkingPr = edit(walletPr) {
        $0.mergeable = "UNKNOWN"
        $0.gate = .checking
    }

    private static let conflictsPr = edit(walletPr) {
        $0.checks = Checks(passed: 3, failed: 0, pending: 0)
        $0.runs = $0.runs.map { CheckRun(name: $0.name, outcome: "passed") }
        $0.mergeable = "CONFLICTING"
        $0.gate = .conflicts
        $0.threads = []
    }

    private static let reviewPr = edit(walletPr) {
        $0.checks = Checks(passed: 3, failed: 0, pending: 0)
        $0.runs = $0.runs.map { CheckRun(name: $0.name, outcome: "passed") }
        $0.review = "REVIEW_REQUIRED"
        $0.gate = .reviewRequired
    }

    private static let longPr = edit(walletPr) {
        $0.checks = Checks(passed: 2, failed: 0, pending: 1)
        $0.body = Sample.pullRequestBody
    }

    private static let failingPr = edit(walletPr) {
        $0.checks = Checks(passed: 2, failed: 1, pending: 0)
        $0.runs = [CheckRun(name: "build", outcome: "passed"), CheckRun(name: "test", outcome: "failed"), CheckRun(name: "lint", outcome: "passed")]
        $0.gate = .checksFailed
    }

    private static let mergedPr = edit(walletPr) {
        $0.state = "MERGED"
        $0.gate = .done
        $0.checks = Checks(passed: 3, failed: 0, pending: 0)
        $0.runs = $0.runs.map { CheckRun(name: $0.name, outcome: "passed") }
    }

    private static let commentsPr = edit(walletPr) {
        $0.threads = walletThreads + [
            thread("c", "README.md", 7, "+ Phones receive a push", "Typo fixed, thanks.", resolved: true),
            thread("d", "wallet.ts", 12, "+ const BASE_MS = 250", "Name the unit.", resolved: true),
            thread("e", "wallet.ts", 31, "+ await retry()", "Looks right.", resolved: true),
        ]
    }

    private static let walletItems = [
        PrItem(tree: "/Users/mingo/dev/ferry/fix-wallet-retry", number: 128, title: "Back off wallet reconnects", state: "OPEN", draft: false,
               gate: .checksRunning, checks: Checks(passed: 2, failed: 0, pending: 1)),
        PrItem(tree: "/Users/mingo/dev/ferry/feat-apple-pay", number: 131, title: "Apple Pay sheet", state: "OPEN", draft: true, gate: .draft,
               checks: Checks(passed: 0, failed: 1, pending: 0)),
        PrItem(tree: "/Users/mingo/dev/ferry/jun-history-pages", number: 126, title: "Paginate trip history", state: "OPEN", draft: false, gate: .ready,
               checks: Checks(passed: 3, failed: 0, pending: 0)),
    ]

    /// A worktree with one Claude session, on a phone that may prompt it.
    @MainActor private static var fix: FixContext {
        fixing(thread: "Cap sync retries")
    }

    @MainActor private static var wfix: FixContext {
        fixing(thread: "Wallet connect retry loop")
    }

    @MainActor private static func fixing(thread: String) -> FixContext {
        FixContext(mac: Sample.mac, target: .one(ChatSession(id: "a-working", title: thread, agent: "Claude")),
                   canDrive: true, send: { _, _ in true })
    }

    /// What the phone's safe areas give a screen that the macOS render doesn't.
    @MainActor private static func framed(_ view: some View) -> AnyView {
        #if os(macOS)
            AnyView(view.safeAreaPadding(EdgeInsets(top: 54, leading: 0, bottom: 34, trailing: 0)))
        #else
            AnyView(view)
        #endif
    }

    @MainActor private static func pr(
        _ answer: GhPr, mac: PrMac = PrMac(), newPr: NewPr = NewPr(), cleanup: WorktreeCleanup? = nil, fix: FixContext = fix,
        checksOpen: Bool = false, descriptionOpen: Bool = false, merging: Bool = false, mergeError: String? = nil
    ) -> AnyView {
        let store = GitHubStore()
        store.show(answer.tree, answer, merging: merging, mergeError: mergeError)
        let delete: (@MainActor () -> Void)? = cleanup == nil ? nil : { @MainActor in }
        return framed(NavigationStack {
            PullRequestScreen(
                store: store, tree: answer.tree, mac: mac, newPr: newPr, cleanup: cleanup, deleteTree: delete, fix: fix, every: nil,
                checksOpen: checksOpen, descriptionOpen: descriptionOpen, now: Sample.now / 1000)
        })
    }

    @MainActor private static func threads(_ pr: PullRequest, now: Int, filter: ThreadFilter) -> AnyView {
        let store = GitHubStore()
        store.show(Sample.tree, GhPr(tree: Sample.tree, pr: pr))
        return framed(NavigationStack { ThreadsScreen(store: store, model: store.pullRequest(Sample.tree), now: now, filter: filter, fix: fix) })
    }

    @MainActor private static func list(_ list: GhPrs, name: String = "zoes") -> AnyView {
        let store = GitHubStore()
        store.showList("/Users/mingo/dev/zoes", list)
        return framed(NavigationStack {
            PullRequestListScreen(store: store, mac: Sample.mac, project: "/Users/mingo/dev/zoes", projectName: name, load: false)
        })
    }

    @MainActor private static func createSheet(wallet newPr: NewPr) -> AnyView {
        let sheet = CreatePullRequestSheet(store: GitHubStore(), tree: Sample.tree, newPr: newPr)
        #if os(macOS)
            let inset = sheet.safeAreaPadding(.bottom, 34)
        #else
            let inset = sheet
        #endif
        return AnyView(
            inset
                .clipShape(UnevenRoundedRectangle(topLeadingRadius: Radius.sheet, topTrailingRadius: Radius.sheet))
                .padding(.top, 56)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(Color.black)
                .ignoresSafeArea(edges: .top))
    }
}
