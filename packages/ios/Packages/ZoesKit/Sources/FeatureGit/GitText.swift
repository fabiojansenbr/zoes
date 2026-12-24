import DesignSystem
import DiffModel
import Foundation
import Stores
import Wire

/// The words the git screens show, as pure functions of their data.
enum GitText {
    nonisolated static func age(_ at: Int, now: Int) -> String {
        let s = max(now - at, 0)
        switch s {
        case ..<60: return "now"
        case ..<3_600: return "\(s / 60)m"
        case ..<86_400: return "\(s / 3_600)h"
        case ..<172_800: return "Yesterday"
        case ..<(86_400 * 30): return "\(s / 86_400)d"
        default:
            let f = DateFormatter()
            f.locale = Locale(identifier: "en_US_POSIX")
            f.dateFormat = "d MMM yyyy"
            return f.string(from: Date(timeIntervalSince1970: TimeInterval(at)))
        }
    }

    nonisolated static func when(_ at: Int, now: Date, calendar: Calendar = .current) -> String {
        let date = Date(timeIntervalSince1970: TimeInterval(at))
        func format(_ pattern: String) -> String {
            let f = DateFormatter()
            f.locale = Locale(identifier: "en_US_POSIX")
            f.timeZone = calendar.timeZone
            f.dateFormat = pattern
            return f.string(from: date)
        }
        let clock = format("HH:mm")
        if calendar.isDate(date, inSameDayAs: now) { return "Today, \(clock)" }
        if let yesterday = calendar.date(byAdding: .day, value: -1, to: now), calendar.isDate(date, inSameDayAs: yesterday) { return "Yesterday, \(clock)" }
        return "\(format("d MMM")), \(clock)"
    }

    nonisolated static func branchName(_ head: GitHead) -> String {
        head.detached ? "Detached HEAD" : head.branch ?? "No branch"
    }

    /// What Push says: how many commits it sends, or that it publishes the branch.
    nonisolated static func push(_ head: GitHead) -> String? {
        guard !head.detached, head.branch != nil else { return nil }
        guard let unpushed = head.unpushed else { return "Publish Branch" }
        return unpushed > 0 ? "Push \(unpushed)" : nil
    }

    /// The confirm before a Push that replaces commits on the remote, the one the upstream is on; nil when Push needs none.
    nonisolated static func forcePush(_ head: GitHead) -> (title: String, message: String)? {
        guard let n = head.forceReplaces, let branch = head.branch else { return nil }
        let remote = head.upstream.flatMap { $0.split(separator: "/", maxSplits: 1).first }.map(String.init) ?? "the remote"
        return ("Force push \(branch)?", "Replaces \(n) commit\(n == 1 ? "" : "s") on \(remote).")
    }

    /// "Pull 3" when the upstream has commits this branch lacks; a plain Pull from a pocketd that doesn't count them.
    nonisolated static func pull(_ head: GitHead) -> String? {
        guard head.upstream != nil else { return nil }
        guard let unpulled = head.unpulled else { return "Pull" }
        return unpulled > 0 ? "Pull \(unpulled)" : nil
    }

    nonisolated static func stageAll(_ section: ChangeSection, bulk: BulkStage?) -> String {
        let staged = section == .staged
        if let bulk, bulk.section == section { return "\(staged ? "Unstaging" : "Staging") \(bulk.count.formatted())…" }
        return staged ? "Unstage all" : "Stage all"
    }

    /// The desktop's discard facts: edits are lost, and untracked files among `paths` are deleted.
    nonisolated static func discardFacts(_ paths: [String], files: [GitFile]) -> String {
        let picked = Set(paths)
        let untracked = files.count { $0.status == .untracked && picked.contains($0.path) }
        let deletes = untracked > 0 ? "\nDeletes \(untracked) untracked file\(untracked == 1 ? "" : "s")" : ""
        return "Unstaged edits can't be restored" + deletes
    }

    /// "3 of 42" once a change is stepped to, else how many there are.
    nonisolated static func position(_ current: Int?, of count: Int) -> String {
        if let current, count > 0 { return "\(current + 1) of \(count)" }
        return count == 1 ? "1 change" : "\(count) changes"
    }

    /// The file's name and the folder it sits in, apart.
    nonisolated static func split(_ path: String) -> (name: String, dir: String) {
        guard let slash = path.lastIndex(of: "/") else { return (path, "") }
        return (String(path[path.index(after: slash)...]), String(path[..<slash]))
    }

    /// A row's second line: what happened to the file unless it was only edited, and its folder unless a tree shows it.
    nonisolated static func detail(_ path: String, status: FileStatus, inTree: Bool) -> String {
        let kind: String? =
            switch status {
            case .added, .untracked: "New"
            case .deleted: "Deleted"
            case .renamed: "Renamed"
            default: nil
            }
        let dir = split(path).dir
        return [kind, inTree ? nil : dir.isEmpty ? "Project root" : dir].compactMap(\.self).joined(separator: " · ")
    }

    nonisolated static func short(_ sha: String) -> String { String(sha.prefix(7)) }
}
