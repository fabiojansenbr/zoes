import DiffModel

/// The files Next and Previous File step through.
enum DiffFiles: Hashable {
    /// A fixed list, as a commit's.
    case list([String])
    /// A section of the tree's changes, read as they load, pages included.
    case changes(ChangeSection)
    /// A compare's files, read as they load.
    case compare(against: String)

    /// The file `by` steps from `path`; nil past either end.
    static func step(from path: String, by: Int, in siblings: [String]) -> String? {
        guard let i = siblings.firstIndex(of: path), siblings.indices.contains(i + by) else { return nil }
        return siblings[i + by]
    }

    /// The file `by` steps from `path`, going round past either end; nil when there's no other file.
    static func cycle(from path: String, by: Int, in siblings: [String]) -> String? {
        guard siblings.count > 1, let i = siblings.firstIndex(of: path) else { return nil }
        let n = siblings.count
        return siblings[((i + by) % n + n) % n]
    }

    /// The files within `reach` of the one at `i`: a menu of a thousand is slow to open and no use to scroll.
    static func near(_ i: Int, in siblings: [String], reach: Int = 15) -> [String] {
        Array(siblings[max(i - reach, 0)..<min(i + reach + 1, siblings.count)])
    }

    /// The file to show once `path` leaves the list: the next, else the one before.
    static func after(removing path: String, in siblings: [String]) -> String? {
        step(from: path, by: 1, in: siblings) ?? step(from: path, by: -1, in: siblings)
    }
}
