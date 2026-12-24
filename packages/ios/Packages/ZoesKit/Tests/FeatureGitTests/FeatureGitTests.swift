import DiffModel
import Fixtures
import Foundation
import Stores
import Testing
import Wire

@testable import FeatureGit

@Test func ages_read_as_minutes_hours_yesterday_days_then_a_date() {
    let now = 1_792_832_400
    #expect(GitText.age(now - 30, now: now) == "now")
    #expect(GitText.age(now - 300, now: now) == "5m")
    #expect(GitText.age(now - 3 * 3_600, now: now) == "3h")
    #expect(GitText.age(now - 30 * 3_600, now: now) == "Yesterday")
    #expect(GitText.age(now - 2 * 86_400, now: now) == "2d")
    #expect(GitText.age(0, now: now) == "1 Jan 1970")
}

@Test func push_counts_unpushed_commits_and_publishes_a_branch_without_upstream() {
    var s = Sample.gitStatus(files: 3)
    #expect(GitText.push(GitHead(s)) == "Push 2")
    s.unpushed = 0
    #expect(GitText.push(GitHead(s)) == nil)
    s.unpushed = nil
    #expect(GitText.push(GitHead(s)) == "Publish Branch")
    s.branch = nil
    s.detached = true
    #expect(GitText.push(GitHead(s)) == nil)
}

@Test func the_branch_bar_names_the_branch_or_says_there_is_none() {
    var s = Sample.gitStatus(files: 1)
    #expect(GitText.branchName(GitHead(s)) == "calm-otter")
    s.detached = true
    #expect(GitText.branchName(GitHead(s)) == "Detached HEAD")
}

@Test func pull_counts_what_the_upstream_has_and_hides_when_there_is_nothing() {
    var s = Sample.gitStatus(files: 1)
    #expect(GitText.pull(GitHead(s)) == "Pull")
    s.unpulled = 12
    #expect(GitText.pull(GitHead(s)) == "Pull 12")
    s.unpulled = 0
    #expect(GitText.pull(GitHead(s)) == nil)
    s.upstream = nil
    #expect(GitText.pull(GitHead(s)) == nil)
}

@Test func commit_all_follows_the_mac_and_defaults_on_for_an_older_pocketd() {
    var s = Sample.gitStatus(files: 1)
    #expect(GitHead(s).commitAll)
    s.commitAll = false
    #expect(!GitHead(s).commitAll)
}

@Test func push_forces_only_over_a_rewritten_branch_and_only_when_the_mac_allows_it() {
    var s = Sample.gitStatus(files: 1)
    s.unpulled = 3
    #expect(GitHead(s).forceReplaces == nil)
    s.forceWithLease = true
    #expect(GitHead(s).forceReplaces == 3)
    s.unpulled = 0
    #expect(GitHead(s).forceReplaces == nil)
    s.unpulled = 3
    s.unpushed = 0
    #expect(GitHead(s).forceReplaces == nil)
    s.unpushed = nil
    s.unpulled = nil
    #expect(GitHead(s).forceReplaces == nil)
}

@Test func the_force_push_confirm_names_the_branch_what_it_replaces_and_the_remote() {
    var s = Sample.gitStatus(files: 1)
    s.forceWithLease = true
    #expect(GitText.forcePush(GitHead(s)) == nil)
    s.unpulled = 1
    #expect(GitText.forcePush(GitHead(s))! == ("Force push calm-otter?", "Replaces 1 commit on origin."))
    s.unpulled = 4
    s.upstream = "fork/team/calm-otter"
    #expect(GitText.forcePush(GitHead(s))! == ("Force push calm-otter?", "Replaces 4 commits on fork."))
}

@Test func stage_all_says_how_many_only_while_it_runs() {
    #expect(GitText.stageAll(.changes, bulk: nil) == "Stage all")
    #expect(GitText.stageAll(.staged, bulk: nil) == "Unstage all")
    let bulk = BulkStage(section: .changes, count: 1200)
    #expect(GitText.stageAll(.changes, bulk: bulk) == "Staging \(1200.formatted())…")
    #expect(GitText.stageAll(.staged, bulk: bulk) == "Unstage all")
}

@Test func the_discard_confirm_says_untracked_files_get_deleted() {
    let files = [
        GitFile(path: "a.swift", status: .modified, staged: false, unstaged: true),
        GitFile(path: "b.swift", status: .untracked, staged: false, unstaged: true),
        GitFile(path: "c.swift", status: .untracked, staged: false, unstaged: true),
    ]
    #expect(GitText.discardFacts(["a.swift"], files: files) == "Unstaged edits can't be restored")
    #expect(GitText.discardFacts(["a.swift", "b.swift"], files: files) == "Unstaged edits can't be restored\nDeletes 1 untracked file")
    #expect(GitText.discardFacts(["b.swift", "c.swift"], files: files) == "Unstaged edits can't be restored\nDeletes 2 untracked files")
}

@Test func the_change_bar_counts_changes_then_shows_where_it_is() {
    #expect(GitText.position(nil, of: 42) == "42 changes")
    #expect(GitText.position(nil, of: 1) == "1 change")
    #expect(GitText.position(2, of: 42) == "3 of 42")
}

@Test func stepping_files_stops_at_the_ends_and_a_staged_file_gives_way_to_the_next() {
    let files = ["a", "b", "c"]
    #expect(DiffFiles.step(from: "b", by: 1, in: files) == "c")
    #expect(DiffFiles.step(from: "c", by: 1, in: files) == nil)
    #expect(DiffFiles.step(from: "x", by: 1, in: files) == nil)
    #expect(DiffFiles.after(removing: "b", in: files) == "c")
    #expect(DiffFiles.after(removing: "c", in: files) == "b")
    #expect(DiffFiles.after(removing: "a", in: ["a"]) == nil)
}

@Test func the_file_bar_goes_round_past_either_end_when_there_is_another_file() {
    let files = ["a", "b", "c"]
    #expect(DiffFiles.cycle(from: "a", by: -1, in: files) == "c")
    #expect(DiffFiles.cycle(from: "c", by: 1, in: files) == "a")
    #expect(DiffFiles.cycle(from: "b", by: 1, in: files) == "c")
    #expect(DiffFiles.cycle(from: "a", by: -1, in: ["a"]) == nil)
    #expect(DiffFiles.cycle(from: "x", by: 1, in: files) == nil)
}

@Test func stepping_changes_starts_at_either_end_and_stops_at_the_ends() {
    #expect(ChangeStep.step(from: nil, by: 1, count: 3) == 0)
    #expect(ChangeStep.step(from: nil, by: -1, count: 3) == 2)
    #expect(ChangeStep.step(from: 2, by: 1, count: 3) == nil)
    #expect(ChangeStep.step(from: 0, by: -1, count: 3) == nil)
    #expect(ChangeStep.step(from: nil, by: 1, count: 0) == nil)
}

@Test func a_reloaded_diff_with_fewer_changes_keeps_the_stepped_change_within_them() {
    #expect(ChangeStep.kept(5, count: 3) == 2)
    #expect(ChangeStep.kept(1, count: 3) == 1)
    #expect(ChangeStep.kept(1, count: 0) == nil)
    #expect(ChangeStep.kept(nil, count: 3) == nil)
    #expect(ChangeStep.step(from: ChangeStep.kept(5, count: 3), by: -1, count: 3) == 1)
}

@Test func a_path_splits_into_name_and_folder() {
    #expect(GitText.split("a/b/c.swift") == ("c.swift", "a/b"))
    #expect(GitText.split("README.md") == ("README.md", ""))
}

@Test func a_separator_sits_between_rows_and_not_under_a_section_s_header() {
    let files = [
        GitFile(path: "a.swift", status: .modified, staged: true, unstaged: true),
        GitFile(path: "b.swift", status: .untracked, staged: false, unstaged: true),
    ]
    let lines = ChangeLine.lines(ChangeTree.rows(files, tree: false, folded: []))
    #expect(lines.map(\.id) == ["staged", "staged:a.swift", "changes", "changes:a.swift", "changes:b.swift"])
    #expect(lines.map(\.first) == [true, true, false, true, false])
}

@Test func a_staged_file_keeps_its_place_on_screen_as_the_same_row_and_one_in_both_sections_has_two() {
    var files = [
        GitFile(path: "a.swift", status: .modified, staged: true, unstaged: true),
        GitFile(path: "b.swift", status: .modified, staged: false, unstaged: true),
    ]
    func slots() -> [String] { ChangeLine.lines(ChangeTree.rows(files, tree: false, folded: [])).map(\.slot) }
    let before = slots()
    #expect(Set(before).count == before.count)
    ChangeTree.flipStaged(&files, paths: ["b.swift"], staged: true)
    #expect(before.last == "file:b.swift" && slots().contains("file:b.swift"))
}

@Test func a_row_says_what_happened_to_a_file_and_where_it_is() {
    #expect(GitText.detail("src/a.ts", status: .modified, inTree: false) == "src")
    #expect(GitText.detail("package.json", status: .modified, inTree: false) == "Project root")
    #expect(GitText.detail("src/a.ts", status: .untracked, inTree: false) == "New · src")
    #expect(GitText.detail("src/a.ts", status: .deleted, inTree: true) == "Deleted")
    #expect(GitText.detail("src/a.ts", status: .modified, inTree: true).isEmpty)
}

@Test func the_file_menu_lists_only_the_files_around_the_one_shown() {
    let files = (0..<1000).map(String.init)
    #expect(DiffFiles.near(500, in: files, reach: 2) == ["498", "499", "500", "501", "502"])
    #expect(DiffFiles.near(0, in: files, reach: 2) == ["0", "1", "2"])
    #expect(DiffFiles.near(999, in: files, reach: 2) == ["997", "998", "999"])
}

@Test func a_selection_picks_files_of_its_own_section_only() {
    let selection: Set = ["staged:a.swift", "changes:b.swift", "changes:dir/", "changes:dir/c.swift"]
    #expect(ChangeLine.paths(selection, in: .changes) == ["b.swift", "dir/c.swift"])
    #expect(ChangeLine.paths(selection, in: .staged) == ["a.swift"])
}

@MainActor
@Test func the_list_keeps_its_lines_until_the_files_or_folds_change() {
    let host = HostModel.offline(hello: Sample.hello, messages: [])
    host.git.take(Sample.gitStatus(files: 3))
    let changes = host.git.changes(Sample.tree)
    let cache = ChangeLines()
    let first = cache.lines(changes, tree: false, folded: [])
    #expect(cache.lines(changes, tree: false, folded: []) == first)
    #expect(cache.lines(changes, tree: false, folded: ["changes"]).count < first.count)
    var next = Sample.gitStatus(files: 3)
    next.files[0].added = 99
    host.git.take(next)
    let moved = cache.lines(changes, tree: false, folded: [])
    #expect(moved != first)
    #expect(moved.map(\.id) == first.map(\.id))
}

@MainActor
@Test func the_tree_view_gives_the_list_folder_rows_the_flat_one_has_none_of() {
    let host = HostModel.offline(hello: Sample.hello, messages: [])
    host.git.take(Design.tree)
    let changes = host.git.changes(Sample.tree)
    let cache = ChangeLines()
    func folders(_ lines: [ChangeLine]) -> [String] {
        lines.compactMap { if case .folder(_, _, let label, _, _) = $0.row { label } else { nil } }
    }
    #expect(folders(cache.lines(changes, tree: false, folded: [])).isEmpty)
    #expect(folders(cache.lines(changes, tree: true, folded: [])) == ["src", "util", "wallet"])
    #expect(folders(cache.lines(changes, tree: true, folded: ["changes:src/"])) == ["src"])
}

@MainActor
@Test func a_filter_keeps_the_files_whose_path_matches_in_any_case() {
    let host = HostModel.offline(hello: Sample.hello, messages: [])
    host.git.take(Sample.gitStatus(files: 3))
    let changes = host.git.changes(Sample.tree)
    let path = changes.files[0].path
    let lines = ChangeLines().lines(changes, tree: false, folded: [], filter: " \(path.uppercased()) ")
    let files = lines.compactMap { line -> String? in
        if case .file(_, let f, _) = line.row { f.path } else { nil }
    }
    #expect(Set(files) == [path])
}

@Test func a_commit_reads_as_today_yesterday_or_its_day() {
    var calendar = Calendar(identifier: .gregorian)
    calendar.timeZone = TimeZone(identifier: "UTC")!
    let now = Date(timeIntervalSince1970: 1_792_832_400)
    #expect(GitText.when(1_792_832_400 - 3_600, now: now, calendar: calendar) == "Today, 08:00")
    #expect(GitText.when(1_792_832_400 - 86_400, now: now, calendar: calendar) == "Yesterday, 09:00")
    #expect(GitText.when(1_792_832_400 - 86_400 * 5, now: now, calendar: calendar) == "19 Oct, 09:00")
}

@Test func a_new_file_counts_only_added_lines_and_a_deleted_one_only_removed() {
    #expect(LineCounts.shown(.added) == (true, false))
    #expect(LineCounts.shown(.untracked) == (true, false))
    #expect(LineCounts.shown(.deleted) == (false, true))
    #expect(LineCounts.shown(.modified) == (true, true))
    #expect(LineCounts.shown(.renamed) == (true, true))
    #expect(LineCounts.shown(nil) == (true, true))
}

@Test func tips_label_the_commits_they_point_at_by_name() {
    let tips = LogTips(head: "h", branch: "calm-otter", upstream: "u", base: "h")
    let head = GitHead(Sample.gitStatus(files: 1))
    #expect(HistoryScreen.labels("h", tips: tips, head: head).map(\.name) == ["calm-otter", "main"])
    #expect(HistoryScreen.labels("u", tips: tips, head: head).map(\.name) == ["origin/calm-otter"])
    #expect(HistoryScreen.labels("x", tips: tips, head: head).isEmpty)
}

private enum Design {
    static let tree = GitStatus(
        tree: Sample.tree, rev: "t", branch: "b", base: "main", ahead: 0, behind: 0,
        totals: GitTotals(files: 3, added: 3, removed: 0, staged: 0),
        files: [
            GitFile(path: "src/util/a.ts", status: .modified, staged: false, unstaged: true, added: 1, removed: 0),
            GitFile(path: "src/wallet/b.ts", status: .modified, staged: false, unstaged: true, added: 1, removed: 0),
            GitFile(path: "README.md", status: .modified, staged: false, unstaged: true, added: 1, removed: 0),
        ],
        commits: [])
}
