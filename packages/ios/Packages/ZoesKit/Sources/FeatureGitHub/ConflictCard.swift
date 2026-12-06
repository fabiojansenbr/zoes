import ChatModel
import DesignSystem
import SwiftUI

struct ResolveAction {
    let title: String
    let provider: String?
    let progress: String?
    let run: () -> Void
}

/// The PR can't merge until its branch and its base agree; the agent in the worktree can resolve it.
@MainActor
struct ConflictCard: View {
    let base: String
    let resolve: ResolveAction?
    let offline: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: Space.s) {
                DotMatrix(DotMatrix.cross, color: Palette.red, size: 12).frame(width: 16)
                Text("Conflicts with \(Text(base).font(.system(size: 15, design: .monospaced)))")
                    .font(TextStyle.rowTitle.weight(.semibold).font)
                    .foregroundStyle(Palette.text.color)
            }
            Text("Both branches changed the same code. GitHub can't merge until it's resolved.")
                .textStyle(.footnote).foregroundStyle(Palette.text2.color).padding(.top, Space.xxs)
            if let resolve {
                Button {
                    Haptics.tap()
                    resolve.run()
                } label: {
                    HStack(spacing: Space.s) {
                        if let provider = resolve.provider { AgentTile(provider, size: 16) }
                        Text(resolve.title)
                    }
                }
                .buttonStyle(.action(.primary, size: .small, fullWidth: true))
                .disabled(resolve.progress != nil || offline)
                .padding(.top, Space.m)
            }
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .cardBackground()
    }
}
