import DesignSystem
import FileIcons
import SwiftUI
import Wire

@MainActor
struct FileRow: View, Equatable {
    let path: String
    let oldPath: String?
    let status: FileStatus
    let added: Int?
    let removed: Int?
    var binary = false

    var body: some View {
        let _ = BodyCount.hit("FileRow")
        let (name, dir) = GitText.split(path)
        HStack(spacing: 10) {
            MaterialIcon(path)
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Text(oldPath.map { "\(GitText.split($0).name) → \(name)" } ?? name)
                    .font(Typography.body)
                    .foregroundStyle(Palette.text.color)
                    .strikethrough(status == .deleted)
                    .lineLimit(1)
                    .truncationMode(.middle)
                if !dir.isEmpty {
                    Text(dir)
                        .font(Typography.meta)
                        .foregroundStyle(Palette.text3.color)
                        .lineLimit(1)
                        .truncationMode(.head)
                        .layoutPriority(-1)
                }
            }
            Spacer(minLength: Space.s)
            LineCounts(status: status, added: added, removed: removed, binary: binary)
        }
        .padding(.horizontal, Space.m)
        .frame(minHeight: GitMetrics.fileRow)
        .accessibilityElement(children: .combine)
    }
}

@MainActor
struct LineCounts: View, Equatable {
    let status: FileStatus?
    let added: Int?
    let removed: Int?
    var binary = false
    var font = Typography.diffStat

    var body: some View {
        HStack(spacing: 5) {
            if binary {
                Text("binary").foregroundStyle(Palette.text3.color)
            } else {
                let shown = Self.shown(status)
                if let added, added > 0, shown.added { Text("+\(added)").foregroundStyle(Palette.green.color) }
                if let removed, removed > 0, shown.removed { Text("−\(removed)").foregroundStyle(Palette.red.color) }
            }
        }
        .font(font)
    }

    nonisolated static func shown(_ status: FileStatus?) -> (added: Bool, removed: Bool) {
        (status != .deleted, status != .added && status != .untracked)
    }
}

enum GitMetrics {
    static let fileRow: CGFloat = 48
    static let flatRow: CGFloat = 68
    static let treeRow: CGFloat = 52
    static let icon: CGFloat = 24
    static let textInset = FlatRow.margin + icon + FlatRow.gap
    /// The room a row's stage circle takes at its right.
    static let tick: CGFloat = 62
    /// How far each folder of the tree sets its rows in: past a folder row's chevron.
    static let indent: CGFloat = 18
}
