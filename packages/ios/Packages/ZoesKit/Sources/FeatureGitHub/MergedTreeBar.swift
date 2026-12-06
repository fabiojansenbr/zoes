import DesignSystem
import SwiftUI

@MainActor
struct MergedTreeBar: View {
    let cleanup: WorktreeCleanup
    let offline: Bool
    let keep: () -> Void
    let delete: () -> Void

    var body: some View {
        PrBottomBar(padding: 14) {
            VStack(alignment: .leading, spacing: Space.m) {
                HStack(spacing: 10) {
                    Icon.worktree.image(size: 18).foregroundStyle(Palette.text2.color)
                    Text("Delete the worktree \(Text(cleanup.name).font(.system(size: 14, weight: .medium, design: .monospaced)))?")
                        .font(TextStyle.rowTitle.weight(.semibold).font)
                        .foregroundStyle(Palette.text.color)
                        .lineLimit(2)
                }
                HStack(spacing: Space.s) {
                    Button("Keep", action: keep).buttonStyle(.action(.secondary, fullWidth: true))
                    Button("Delete Worktree", action: delete).buttonStyle(.action(.destructive, fullWidth: true)).disabled(offline)
                }
            }
        }
    }
}
