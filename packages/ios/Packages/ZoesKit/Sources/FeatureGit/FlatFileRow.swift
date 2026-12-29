import DesignSystem
import FileIcons
import SwiftUI
import Wire

/// A changed file on the screen's own background: its type, name, what happened to it and where, and its line counts.
@MainActor
struct FlatFileRow: View, Equatable {
    let path: String
    let status: FileStatus
    let added: Int?
    let removed: Int?
    var binary = false
    var depth = 0
    /// A tree's rows are shorter, under their folder's.
    var inTree = false

    var body: some View {
        let _ = BodyCount.hit("FlatFileRow")
        let gone = status == .deleted
        let detail = GitText.detail(path, status: status, inTree: inTree)
        HStack(spacing: FlatRow.gap) {
            MaterialIcon(path, size: inTree ? 20 : GitMetrics.icon).frame(width: inTree ? 28 : nil).grayscale(gone ? 1 : 0).opacity(gone ? 0.6 : 1)
            VStack(alignment: .leading, spacing: 3) {
                Text(GitText.split(path).name)
                    .font(TextStyle.headline.font)
                    .foregroundStyle((gone ? Palette.text2 : Palette.text).color)
                    .lineLimit(1)
                    .truncationMode(.middle)
                if !detail.isEmpty {
                    Text(detail).font(TextStyle.groupHeader.weight(.regular).font).foregroundStyle(Palette.text2.color).lineLimit(1).truncationMode(.middle)
                }
            }
            Spacer(minLength: 0)
            LineCounts(status: status, added: added, removed: removed, binary: binary, font: .system(size: 14, weight: .medium).monospacedDigit()).fixedSize()
        }
        .padding(.leading, FlatRow.margin + CGFloat(depth) * GitMetrics.indent)
        .accessibilityElement(children: .combine)
    }
}

/// The circle at a file's right that stages it, ticked once staged.
@MainActor
struct StageTick: View {
    let name: String
    let staged: Bool
    let toggle: () -> Void
    @Environment(\.isEnabled) private var isEnabled

    var body: some View {
        Button(action: toggle) {
            ZStack {
                if staged {
                    Circle().fill(Palette.accent.color)
                        .overlay { Image(systemName: "checkmark").font(.system(size: 12, weight: .bold)).foregroundStyle(Palette.bg.color) }
                        .transition(.scale(scale: 0.7).combined(with: .opacity))
                } else {
                    Circle().strokeBorder(Palette.text3.color.opacity(0.42), lineWidth: 1.6)
                }
            }
            .frame(width: 26, height: 26)
            .frame(width: GitMetrics.tick)
            .frame(maxHeight: .infinity)
            .contentShape(Rectangle())
        }
        .buttonStyle(.pressable)
        .opacity(isEnabled ? 1 : 0.4)
        .accessibilityLabel(staged ? "Unstage \(name)" : "Stage \(name)")
    }
}
