import DesignSystem
import Domain
import Foundation
import Wire

/// The colour a PR's words take, as the desktop's theme tokens name them.
public enum PrTone: Hashable, Sendable {
    case success, failed, waiting, merged, muted, quiet
}

/// What the PR card says, ported from the desktop's `pull_request.rs` and `pull_requests.rs` so both word it alike.
public enum PullRequestText {
    /// A base as gh names it: origin's copy by its branch name (`base_branch`).
    public static func baseBranch(_ base: String) -> String {
        base.hasPrefix("origin/") ? String(base.dropFirst("origin/".count)) : base
    }

    /// Create PR is offered only for a branch off its base, as the desktop's Changes menu does.
    public static func offersCreate(branch: String?, base: String?) -> Bool {
        guard let branch, let base else { return false }
        return baseBranch(base) != branch
    }

    /// What holds the merge back, or that nothing does (`gate_text`).
    public static func gate(_ gate: Gate, base: String) -> String {
        switch gate {
        case .ready: "No conflicts with \(base)"
        case .conflicts: "Conflicts with \(base)"
        case .checking: "Checking for conflicts…"
        case .checksRunning: "Checks in progress"
        case .checksFailed: "Can't merge until checks pass"
        case .changesRequested: "Can't merge until the requested changes are approved"
        case .reviewRequired: "Needs an approving review"
        case .blocked: "A branch rule holds the merge"
        case .draft: "Drafts can't be merged"
        default: ""
        }
    }

    /// What the line above the merge button shows: a mark, the tone of its words, and the words, with `code` set in monospace between `text` and `suffix`.
    public struct MergeStatus: Hashable, Sendable {
        public enum Mark: Hashable, Sendable {
            /// The grid spinner.
            case working
            /// The red dots.
            case failed
            /// The grid at rest.
            case waiting
        }

        public var mark: Mark
        public var tone: PrTone
        public var text: String
        public var code: String?
        public var suffix = ""
    }

    /// Why the merge button waits or failed. A failed merge, then the agent working on the conflict, come before what the PR's
    /// gate holds back. A ready PR, a failed check and a draft say so elsewhere on the screen.
    public static func mergeStatus(_ pr: PullRequest, failure: String?, resolving: String?) -> MergeStatus? {
        let base = baseBranch(pr.base)
        if let failure { return MergeStatus(mark: .failed, tone: .failed, text: mergeFailure(failure)) }
        if let resolving { return MergeStatus(mark: .working, tone: .quiet, text: resolving) }
        return switch pr.gate {
        case .conflicts: MergeStatus(mark: .failed, tone: .failed, text: "Conflicts with ", code: base)
        case .checking: MergeStatus(mark: .working, tone: .quiet, text: "Checking for conflicts with ", code: base, suffix: "…")
        case .checksRunning: MergeStatus(mark: .working, tone: .quiet, text: gate(pr.gate, base: base))
        case .changesRequested, .reviewRequired, .blocked: MergeStatus(mark: .waiting, tone: .waiting, text: gate(pr.gate, base: base))
        default: nil
        }
    }

    /// "Couldn't merge: main moved while merging. Try again.", from gh's first line.
    public static func mergeFailure(_ reason: String) -> String {
        let first = reason.split(whereSeparator: \.isNewline).first.map { $0.trimmingCharacters(in: .whitespaces) } ?? ""
        guard !first.isEmpty else { return "Couldn't merge. Try again." }
        return "Couldn't merge: \(first.hasSuffix(".") ? String(first.dropLast()) : first). Try again."
    }

    public enum ChecksKind: Hashable, Sendable {
        case failed, working, passed
    }

    public static func listStatus(state: String, checks c: Checks) -> (kind: ChecksKind?, text: String) {
        let (kind, counts): (ChecksKind?, String?) =
            if c.failed > 0 { (.failed, "\(c.failed) failed") }
            else if c.pending > 0 { (.working, "\(c.passed) of \(c.passed + c.failed + c.pending)") }
            else if c.passed > 0 { (.passed, "\(c.passed) passed") }
            else { (nil, nil) }
        let label: String? = switch state {
        case "MERGED": "Merged"
        case "CLOSED": "Closed"
        default: nil
        }
        return (kind, [label, counts ?? "No checks"].compactMap(\.self).joined(separator: " · "))
    }

    /// The PR's icon and colour, as GitHub shows its state whatever its checks (`glyph`).
    public static func glyph(state: String, draft: Bool) -> (icon: Icon, tone: PrTone) {
        switch state {
        case "MERGED": (.merged, .merged)
        case "CLOSED": (.closed, .failed)
        default: draft ? (.draft, .muted) : (.prOpen, .success)
        }
    }

    public static func stateLabel(state: String, draft: Bool) -> String {
        switch state {
        case "MERGED": "Merged"
        case "CLOSED": "Closed"
        default: draft ? "Draft" : "Open"
        }
    }

    /// "3 things to fix", over "1 failed check · 2 review comments" (`fix_summary`).
    public static func fixSummary(checks: Int, comments: Int) -> (title: String, detail: String) {
        let parts = [(checks, "failed check"), (comments, "review comment")].filter { $0.0 > 0 }.map { plural($0.0, $0.1) }
        return ("\(plural(checks + comments, "thing")) to fix", parts.joined(separator: " · "))
    }

    /// While the agent sent the conflict works on it (`resolving_text`).
    public static func resolving(_ agent: String) -> String {
        "\(agent) is resolving the conflict"
    }

    public static func plural(_ n: Int, _ one: String) -> String {
        n == 1 ? "1 \(one)" : "\(n) \(one)s"
    }

    public static func orderedChecks(_ pr: PullRequest) -> [CheckRun] {
        pr.runs.filter { $0.outcome == "failed" } + pr.runs.filter { $0.outcome != "failed" }
    }

    /// "1 running, 2 passed": what the Checks row says, worst first; nil when the PR has no checks.
    /// `runs` counts every run: those `c` leaves out were skipped.
    public static func checksSummary(_ c: Checks, runs: Int) -> String? {
        let skipped = runs - c.failed - c.pending - c.passed
        let parts = [(c.failed, "failed"), (c.pending, "running"), (c.passed, "passed"), (skipped, "skipped")].filter { $0.0 > 0 }.map { "\($0.0) \($0.1)" }
        return parts.isEmpty ? nil : parts.joined(separator: ", ")
    }

    /// What the Status row says of the PR itself.
    public static func statusLabel(state: String, draft: Bool) -> String {
        state == "OPEN" && !draft ? "Ready for review" : stateLabel(state: state, draft: draft)
    }

    /// "ferry#128": the repository's name and the PR's number.
    public static func reference(url: String, number: Int) -> String {
        let name = repo(url)?.split(separator: "/").last.map(String.init)
        return "\(name ?? "")#\(number)"
    }

    /// "43m ago", "just now", "yesterday"; nil when pocketd didn't say.
    public static func opened(at seconds: Int?, now: Int) -> String? {
        guard let seconds, seconds > 0 else { return nil }
        let ago = TimeText.ago(ms: seconds * 1000, now: now * 1000)
        return ago == "now" ? "just now" : ago == "yesterday" ? ago : "\(ago) ago"
    }

    /// Everyone asked to review or who has, once each, in the order pocketd listed them.
    public static func reviewers(_ pr: PullRequest) -> [String] {
        var seen = Set<String>()
        return (pr.reviews.map(\.login) + pr.requested).filter { seen.insert($0).inserted }
    }

    public static func commentsValue(_ threads: [ReviewThread]) -> String {
        let open = threads.count { !$0.resolved }
        if threads.isEmpty { return "None yet" }
        return open == 0 ? "All resolved" : "\(open) unresolved"
    }

    /// "1 commit", "3 commits" (`commits`).
    public static func commits(_ n: Int) -> String {
        n == 1 ? "1 commit" : "\(n) commits"
    }

    /// "fix-cap → main · 3 commits ahead": what a new PR would open, as the composer's top line.
    public static func headLine(branch: String, base: String, ahead: Int?) -> String {
        let line = "\(branch) → \(baseBranch(base))"
        return ahead.map { "\(line) · \(commits($0)) ahead" } ?? line
    }

    /// "acme/app" from a PR's URL, the repository a merge method is remembered for.
    /// Where a description's link without a scheme goes: from `/` on GitHub's own host, else a file in the repository at
    /// the PR's `head` commit.
    public static func blob(url: String, head: String, path: String, line: Int?) -> URL? {
        guard let page = URL(string: url), let repo = repo(url), !head.isEmpty else { return nil }
        var c = URLComponents()
        c.scheme = "https"
        c.host = page.host()
        c.path = path.hasPrefix("/") ? path : "/\(repo)/blob/\(head)/\(path)"
        c.fragment = line.map { "L\($0)" }
        return c.url
    }

    public static func repo(_ url: String) -> String? {
        guard let path = URL(string: url)?.path.split(separator: "/"), path.count >= 2 else { return nil }
        return "\(path[0])/\(path[1])"
    }

    /// Whose name a review reply posts under.
    public static func postsAs(login: String?, mac: String) -> String {
        login.map { "Posts to GitHub as @\($0) from \(mac)" } ?? "Posts to GitHub as \(mac)'s gh account"
    }

    /// The create button's words (`composer.rs`).
    public static func createLabel(draft: Bool, busy: String?) -> String {
        busy ?? (draft ? "Create draft PR" : "Create PR")
    }

    /// A title and body from the branch's commits, given newest first, for when no agent writes them (`from_commits`).
    public static func fromCommits(_ commits: [CommitRef]) -> (title: String, body: String) {
        let title = commits.last?.subject ?? ""
        let body = commits.count > 1 ? commits.reversed().map { "- \($0.subject)" }.joined(separator: "\n") : ""
        return (title, body)
    }
}
