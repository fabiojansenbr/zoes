import DesignSystem
import DiffModel
import FileIcons
import SwiftUI

/// The bar's middle on a diff: the file, where it is and how much changed.
@MainActor
struct DiffTitle: View {
    let path: String
    let doc: DiffDocument?

    var body: some View {
        let (name, dir) = GitText.split(path)
        HStack(spacing: 9) {
            MaterialIcon(path, size: GitMetrics.icon)
            VStack(alignment: .leading, spacing: 1) {
                Text(name).font(TextStyle.callout.weight(.semibold).font).foregroundStyle(Palette.text.color).lineLimit(1).truncationMode(.middle)
                HStack(spacing: 6) {
                    Text(doc?.oldPath.map { "From \(GitText.split($0).name)" } ?? (dir.isEmpty ? "Project root" : dir))
                        .foregroundStyle(Palette.text2.color).lineLimit(1).truncationMode(.head)
                    if let doc, doc.state == .rows {
                        LineCounts(status: nil, added: doc.added, removed: doc.removed, font: TextStyle.footnote.weight(.medium).font.monospacedDigit()).fixedSize()
                    }
                }
                .font(Typography.footnote)
            }
        }
        .accessibilityElement(children: .combine)
    }
}
