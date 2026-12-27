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
    let more: [ChatMenuItem]
    @Binding var overlay: ChatOverlay?
    @Environment(\.dismiss) private var dismiss
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        ScreenBar(back: { dismiss() }) {
            VStack(spacing: 2) {
                Text(title).font(Typography.headline).foregroundStyle(Palette.text.color)
                    .lineLimit(typeSize.isAccessibilitySize ? 2 : 1)
                    .multilineTextAlignment(.center)
                HeaderDetail(subtitle: subtitle, branch: branch, git: git)
                    .lineLimit(1)
            }
            .fixedSize(horizontal: false, vertical: true)
            .accessibilityElement(children: .combine)
        } trailing: {
            HStack(spacing: Space.s) {
                if let context {
                    ContextRingButton(used: context.used, window: context.window, open: overlay == .context) { toggle(.context) }
                }
                if !more.isEmpty { ChoiceMenu(icon: .more, label: "More") { MoreRows(items: more) } }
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
            line(ChatTitle.branch(head.branch, detached: head.detached))
        } else if let branch, !branch.isEmpty {
            line(branch)
        } else {
            Text(subtitle).font(Typography.footnote).foregroundStyle(Palette.text2.color)
        }
    }

    private func line(_ branch: String) -> some View {
        Text(branch).font(.caption.monospaced()).foregroundStyle(Palette.text2.color).truncationMode(.middle)
    }
}

/// Its own view, so what a live hint reads redraws only the menu.
@MainActor
private struct MoreRows: View {
    let items: [ChatMenuItem]

    var body: some View {
        ForEach(items) { item in
            Button(action: item.action) {
                Text(item.title)
                if let hint = item.liveHint?() { Text(hint) }
                item.icon?.image(size: 17)
            }
        }
    }
}
