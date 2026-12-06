import DesignSystem
import Domain
import SwiftUI

@MainActor
struct OnboardingRow: View {
    let provider: String
    let title: String
    let status: Status

    var body: some View {
        HStack(spacing: Space.m) {
            AgentTile(provider, size: 30, running: status == .working)
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.system(size: 17, weight: .medium)).foregroundStyle(Palette.text.color).lineLimit(1)
                HStack(spacing: 5) {
                    Text("Ferry")
                    Text("·").foregroundStyle(Palette.text3.color)
                    Text(status == .needsYou ? "Allow Bash?" : status.label ?? "").contentTransition(.opacity)
                }
                .font(.system(size: 13))
                .foregroundStyle(Palette.text2.color)
                .lineLimit(1)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            trailing
        }
        .padding(.horizontal, Space.m)
        .frame(minHeight: 60)
        .cardBackground(radius: 16)
        .floatingShadow()
    }

    @ViewBuilder
    private var trailing: some View {
        if status == .done { Seal(size: 18) } else { StatusGlyph(status) }
    }
}
