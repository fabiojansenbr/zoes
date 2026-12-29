import DesignSystem
import FileIcons
import SwiftUI

/// A folder of the tree view, as a file row draws: its chevron, folder icon and path; tapping it folds what it holds.
@MainActor
struct FolderRow: View, Equatable {
    let label: String
    let depth: Int
    let open: Bool

    var body: some View {
        HStack(spacing: Space.s) {
            Image(systemName: "chevron.right")
                .font(.system(size: 11, weight: .semibold))
                .foregroundStyle(Palette.text3.color)
                .rotationEffect(.degrees(open ? 90 : 0))
                .frame(width: 10)
            MaterialIcon(label, folder: true, open: open)
            Text(label)
                .font(Typography.body)
                .foregroundStyle(Palette.text.color)
                .lineLimit(1)
                .truncationMode(.head)
            Spacer(minLength: 0)
        }
        .padding(.leading, FlatRow.margin + CGFloat(depth) * GitMetrics.indent)
        .padding(.trailing, FlatRow.margin)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
        .accessibilityValue(open ? "Open" : "Folded")
        .accessibilityAddTraits(.isButton)
    }
}
