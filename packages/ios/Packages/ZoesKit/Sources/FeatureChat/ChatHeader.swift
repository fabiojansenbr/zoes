import ChatModel
import DesignSystem
import Stores
import SwiftUI
import Wire

@MainActor
struct ChatHeader: View {
    let title: String
    let subtitle: String
    let branch: String?
    let git: TreeChanges?
    let context: (used: Int, window: Int)?
    let hasMore: Bool
    @Binding var overlay: ChatOverlay?
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        ScreenBar(back: { dismiss() }) {
            VStack(spacing: 2) {
                Text(title).font(.system(size: 17, weight: .semibold)).foregroundStyle(Palette.text.color)
                HeaderDetail(subtitle: subtitle, branch: branch, git: git)
            }
            .lineLimit(1)
            .accessibilityElement(children: .combine)
        } trailing: {
            HStack(spacing: Space.s) {
                if let context {
                    ContextRingButton(used: context.used, window: context.window, open: overlay == .context) { toggle(.context) }
                }
                if hasMore { CircleButton(.more, label: "More") { toggle(.more) } }
            }
        }
    }

    private func toggle(_ o: ChatOverlay) {
        Haptics.tap()
        overlay = overlay == o ? nil : o
    }
}

/// Its own view, so a status read redraws only it.
@MainActor
private struct HeaderDetail: View {
    let subtitle: String
    let branch: String?
    let git: TreeChanges?

    var body: some View {
        if let head = git?.head {
            line(ChatTitle.branch(head.branch, detached: head.detached), head.totals)
        } else if let branch, !branch.isEmpty {
            line(branch, nil)
        } else {
            Text(subtitle).font(.system(size: 13)).foregroundStyle(Palette.text2.color)
        }
    }

    private func line(_ branch: String, _ totals: GitTotals?) -> some View {
        HStack(spacing: 5) {
            Text(branch).font(.system(size: 12, design: .monospaced)).foregroundStyle(Palette.text2.color).truncationMode(.middle)
            if let totals, totals.files > 0 {
                Circle().fill(Palette.text3.color).frame(width: 2.5, height: 2.5)
                if totals.added + totals.removed > 0 {
                    DiffStat(added: totals.added, removed: totals.removed).fixedSize()
                } else {
                    Text(ChatTitle.change(files: totals.files, added: 0, removed: 0) ?? "").font(.system(size: 13)).foregroundStyle(Palette.text2.color)
                        .fixedSize()
                }
            }
        }
    }
}
