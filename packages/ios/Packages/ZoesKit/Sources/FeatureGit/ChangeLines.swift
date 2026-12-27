import DiffModel
import Foundation
import Observation
import Stores

/// A row of the Changes list and where it sits in its section.
struct ChangeLine: Identifiable, Equatable {
    let row: ChangeRow
    /// Right under the section's header, with no separator above.
    let first: Bool
    var id: String { row.id }

    /// The row's identity on screen: a file's own, whichever section it is in, so staging it slides its row across. One in
    /// both sections has two rows, each with its section's.
    var slot: String {
        if case .file(_, let f, _) = row, f.staged != f.unstaged { "file:\(f.path)" } else { id }
    }

    nonisolated static func lines(_ rows: [ChangeRow]) -> [ChangeLine] {
        rows.indices.map { i in
            guard i > 0, case .header = rows[i - 1] else { return ChangeLine(row: rows[i], first: i == 0) }
            return ChangeLine(row: rows[i], first: true)
        }
    }

    /// The paths a selection of row ids picks in one section.
    nonisolated static func paths(_ selection: Set<String>, in section: ChangeSection) -> [String] {
        let prefix = section.rawValue + ":"
        return selection.filter { $0.hasPrefix(prefix) && !$0.hasSuffix("/") }.map { String($0.dropFirst(prefix.count)) }.sorted()
    }
}

/// The list's lines, worked out once per read of the files, view and fold rather than on every redraw.
@MainActor
final class ChangeLines {
    private struct Key: Equatable {
        let revision: Int
        let tree: Bool
        let folded: Set<String>
        let filter: String
    }

    private var key: Key?
    private var lines: [ChangeLine] = []

    func lines(_ changes: TreeChanges, tree: Bool, folded: Set<String>, filter: String = "") -> [ChangeLine] {
        let filter = filter.trimmingCharacters(in: .whitespaces)
        let key = Key(revision: changes.revision, tree: tree, folded: folded, filter: filter)
        if key != self.key {
            self.key = key
            let files = filter.isEmpty ? changes.files : changes.files.filter { $0.path.localizedCaseInsensitiveContains(filter) }
            lines = ChangeLine.lines(ChangeTree.rows(files, tree: tree, folded: folded))
        }
        return lines
    }
}

/// Select mode's picked rows, read by each row, so picking one redraws the rows on screen and not the list.
@MainActor
@Observable
final class ChangeSelection {
    var selecting: Bool
    var ids: Set<String>

    init(_ ids: Set<String>? = nil) {
        selecting = ids != nil
        self.ids = ids ?? []
    }

    func toggle(_ id: String) {
        if ids.remove(id) == nil { ids.insert(id) }
    }
}
