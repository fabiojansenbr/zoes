import Client
import DesignSystem
import Fixtures
import Foundation
import Stores
import SwiftUI
import Wire

public enum GitGallery {
    @MainActor public static var scenes: [GalleryScene] {
        [false, true].flatMap { dark in
            let suffix = dark ? "-dark" : ""
            return [
                GalleryScene("d8.1\(suffix)", dark: dark) { screen { ChangesScreen(host: $0, mac: Sample.mac, tree: Sample.tree, message: "Back off wallet reconnects") } },
                GalleryScene("d8.2\(suffix)", dark: dark) {
                    screen {
                        ChangesScreen(
                            host: $0, mac: Sample.mac, tree: Sample.tree,
                            held: [
                                "staged:src/wallet/connect.ts": .leading, "changes:src/wallet/retry.test.ts": .leading,
                                "changes:src/wallet/legacy-reconnect.ts": .trailing,
                            ], message: "Back off wallet reconnects")
                    }
                },
                // Select mode with files of both sections picked, so the bar offers Unstage, Discard and Stage.
                GalleryScene("git-changes-select\(suffix)", dark: dark) {
                    screen {
                        ChangesScreen(
                            host: $0, mac: Sample.mac, tree: Sample.tree,
                            selected: ["staged:src/wallet/connect.ts", "changes:src/wallet/retry.test.ts", "changes:package.json"])
                    }
                },
                GalleryScene("git-changes-tree\(suffix)", dark: dark) {
                    screen { ChangesScreen(host: $0, mac: Sample.mac, tree: Sample.tree, defaults: Design.treeDefaults) }
                },
                GalleryScene("d9.1\(suffix)", dark: dark) { screen { DiffScreen(host: $0, tree: Sample.tree, path: Design.connect, at: .working, files: .list(Design.staged)) } },
                GalleryScene("d9.2\(suffix)", dark: dark) {
                    screen { DiffScreen(host: $0, tree: Sample.tree, path: Design.connect, at: .working, files: .list(Design.staged), open: { _ in }, picked: 3...7) }
                },
                GalleryScene("d10.1\(suffix)", dark: dark) {
                    screen { HistoryScreen(host: $0, mac: Sample.mac, tree: Sample.tree, defaults: Design.defaults, reads: false) }
                },
                GalleryScene("d10.2\(suffix)", dark: dark) { screen { CommitScreen(host: $0, tree: Sample.tree, sha: Design.commit.sha) } },
                // The Mac dropped: the list stays, as of when, with its writes off.
                GalleryScene("git-changes-offline\(suffix)", dark: dark) {
                    screen(online: false) { GitView(host: $0, route: .changes(mac: Sample.mac, tree: Sample.tree)) }
                },
                GalleryScene("git-changes-unreachable\(suffix)", dark: dark) {
                    screen(online: false, status: false) { GitView(host: $0, route: .changes(mac: Sample.mac, tree: Sample.tree)) }
                },
                GalleryScene("git-compare\(suffix)", dark: dark) {
                    screen { CompareList(host: $0, tree: Sample.tree, against: "main", collapsed: .constant(false)) }
                },
                GalleryScene("git-diff-split\(suffix)", size: CGSize(width: 1024, height: 768), dark: dark) {
                    screen { DiffScreen(host: $0, tree: Sample.tree, path: Sample.smallDiff.path, at: .working, files: .list([])) }
                },
                GalleryScene("git-diff-new\(suffix)", dark: dark) {
                    screen { DiffScreen(host: $0, tree: Sample.tree, path: Design.newDiff.path, at: .working, files: .list([])) }
                },
                // A long diff opens on its first hunk, at the left edge.
                GalleryScene("git-diff-long\(suffix)", size: CGSize(width: 1024, height: 768), dark: dark) {
                    screen { DiffScreen(host: $0, tree: Sample.tree, path: Sample.diff().path, at: .working, files: .list([])) }
                },
            ]
        }
    }

    @MainActor private static func screen(online: Bool = true, status: Bool = true, @ViewBuilder _ content: (HostModel) -> some View) -> AnyView {
        let host = HostModel.offline(hello: Sample.hello, messages: [], droppedFor: online ? nil : 60)
        if status { host.git.take(Design.status) }
        host.git.take(Design.log, tree: Sample.tree)
        host.git.take(Design.connectDiff, at: .working)
        host.git.take(Design.commit)
        host.git.take(Design.newDiff, at: .working)
        host.git.take(Sample.smallDiff, at: .working)
        host.git.take(Sample.diff(lines: 2000), at: .working)
        let files = Sample.gitStatus(files: 40).files.filter { $0.status != .untracked }
        host.git.take(GitCompare(
            tree: Sample.tree, against: "main", totals: CompareTotals(files: files.count, added: files.compactMap(\.added).reduce(0, +), removed: files.compactMap(\.removed).reduce(0, +)),
            files: files.map { CommitFile(path: $0.path, oldPath: $0.oldPath, status: $0.status, added: $0.added, removed: $0.removed) }))
        return AnyView(NavigationStack { content(host) })
    }
}

private enum Design {
    static let connect = "src/wallet/connect.ts"
    static let staged = [connect, "src/wallet/session.ts", "src/util/backoff.ts"]
    static var defaults: UserDefaults {
        let defaults = UserDefaults(suiteName: "zoes.gallery.git") ?? .standard
        defaults.set(true, forKey: "git.history.all")
        return defaults
    }

    /// A store of the gallery's own, with the tree view on.
    static var treeDefaults: UserDefaults {
        let defaults = UserDefaults(suiteName: "zoes.gallery.git.tree") ?? .standard
        defaults.set(true, forKey: "git.changes.tree")
        return defaults
    }

    static let status = GitStatus(
        tree: Sample.tree, rev: "design", branch: "fix/wallet-retry", upstream: "origin/fix/wallet-retry", base: "main", ahead: 3, behind: 1, unpushed: 3, unpulled: 1,
        totals: GitTotals(files: 6, added: 50, removed: 68, staged: 3),
        files: [
            GitFile(path: connect, status: .modified, staged: true, unstaged: false, added: 38, removed: 0),
            GitFile(path: "src/wallet/session.ts", status: .modified, staged: true, unstaged: false, added: 2, removed: 1),
            GitFile(path: "src/util/backoff.ts", oldPath: "src/util/delay.ts", status: .renamed, staged: true, unstaged: false, added: 4, removed: 2),
            GitFile(path: "src/wallet/retry.test.ts", status: .added, staged: false, unstaged: true, added: 5, removed: 0),
            GitFile(path: "package.json", status: .modified, staged: false, unstaged: true, added: 1, removed: 1),
            GitFile(path: "src/wallet/legacy-reconnect.ts", status: .deleted, staged: false, unstaged: true, added: 0, removed: 64),
        ],
        commits: [])

    static let connectDiff = GitDiff(
        tree: Sample.tree, path: connect, language: "typescript", added: 38, removed: 0,
        lines: [
            DiffRow(k: .hunk, t: "@@ -12,6 +12,18 @@ import { connect } from './client'"),
            DiffRow(k: .context, o: 12, n: 12, t: "import { sleep } from '../util'"),
            DiffRow(k: .context, o: 13, n: 13, t: ""),
            DiffRow(k: .added, n: 14, t: "const MAX_TRIES = 3"),
            DiffRow(k: .added, n: 15, t: "const BASE_MS = 1000"),
            DiffRow(k: .added, n: 16, t: ""),
            DiffRow(k: .added, n: 17, t: "export async function connectWithRetry(o) {"),
            DiffRow(k: .added, n: 18, t: "  for (let i = 0; i < MAX_TRIES; i++) {"),
            DiffRow(k: .added, n: 19, t: "    try { return await connect(o) }"),
            DiffRow(k: .added, n: 20, t: "    catch { await sleep(BASE_MS * 2 ** i) }"),
            DiffRow(k: .added, n: 21, t: "  }"),
            DiffRow(k: .added, n: 22, t: "  throw new WalletTimeout()"),
            DiffRow(k: .added, n: 23, t: "}"),
            DiffRow(k: .context, o: 14, n: 24, t: ""),
            DiffRow(k: .hunk, t: "@@ -40,7 +52,7 @@ export function useWallet()"),
            DiffRow(k: .context, o: 40, n: 52, t: "  const res = await connect(opts)"),
            DiffRow(k: .deleted, o: 41, t: "  if (!res) return connect(opts)", w: [[19, 26]]),
            DiffRow(k: .added, n: 53, t: "  if (!res) return connectWithRetry(opts)", w: [[19, 35]]),
            DiffRow(k: .context, o: 42, n: 54, t: "  return res"),
            DiffRow(k: .context, o: 43, n: 55, t: "}"),
        ])

    static let newDiff = GitDiff(
        tree: Sample.tree, path: "docs/readme.html", language: "html", added: 9, removed: 0,
        lines: [DiffRow(k: .hunk, t: "@@ -0,0 +1,9 @@")]
            + [
                "<!doctype html>", "<html lang=\"en\">", "<head>", "  <meta name=\"viewport\" content=\"width=device-width, initial-scale=1\" />", "  <style>",
                "    :root {", "      --pending-bg: #FFF7D7; --pending-fg: #4A3B1C;", "    }", "  </style>",
            ].enumerated().map { DiffRow(k: .added, n: $0.offset + 1, t: $0.element) })

    private static func sha(_ short: String) -> String { short + String(repeating: "0", count: 33) }

    static let log: GitLog = {
        let now = Int(Date().timeIntervalSince1970)
        func commit(_ short: String, _ parents: [String], _ author: String, ago: Int, _ subject: String) -> LogCommit {
            LogCommit(sha: sha(short), parents: parents.map(sha), author: author, at: now - ago, subject: subject)
        }
        return GitLog(
            tips: LogTips(head: sha("a3f9c12"), branch: "fix/wallet-retry", base: sha("0b77d2e")),
            commits: [
                commit("a3f9c12", ["8e01b7d"], "Claude Code", ago: 4 * 60, "Back off wallet reconnects"),
                commit("8e01b7d", ["51c0e9a"], "Codex", ago: 22 * 60, "Add tests for timeout path"),
                commit("51c0e9a", ["9ca13b0"], "Mira R.", ago: 3_600, "Extract wallet client"),
                commit("9ca13b0", ["c41e2aa", "0b77d2e"], "Jun T.", ago: 30 * 3_600, "Merge main into fix/wallet-retry"),
                commit("0b77d2e", ["f4a2c90"], "Mira R.", ago: 31 * 3_600, "Log connect failures"),
                commit("c41e2aa", ["f4a2c90"], "Claude Code", ago: 2 * 86_400, "Start wallet retry work"),
                commit("f4a2c90", [], "Cursor", ago: 2 * 86_400 + 600, "Rename ConnectState enum"),
            ], more: false)
    }()

    static let commit = CommitDetail(
        sha: sha("a3f9c12"), subject: "Back off wallet reconnects",
        body: "Retry 3× with 1s/2s/4s delays, then throw WalletTimeout so the UI can show a real error instead of spinning forever.",
        author: "Claude Code", at: Int((Calendar.current.date(bySettingHour: 10, minute: 48, second: 0, of: .now) ?? .now).timeIntervalSince1970),
        files: [
            CommitFile(path: connect, status: .modified, added: 38, removed: 0),
            CommitFile(path: "src/wallet/session.ts", status: .modified, added: 2, removed: 1),
            CommitFile(path: "src/wallet/retry.test.ts", status: .added, added: 5, removed: 0),
        ])
}
