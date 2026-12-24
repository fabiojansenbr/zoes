import DesignSystem
import DiffModel
import SwiftUI

@MainActor
struct ChangeSectionHeader: View {
    let section: ChangeSection
    let count: Int
    let folded: Bool
    let stageAll: String?
    let busy: Bool
    let fold: () -> Void
    let stage: () -> Void
    @ScaledMetric(relativeTo: .title3) private var titleSize: CGFloat = 20

    var body: some View {
        HStack(spacing: 0) {
            Button(action: fold) {
                HStack(alignment: .firstTextBaseline, spacing: 7) {
                    Text(section.title).font(.system(size: titleSize, weight: .semibold)).foregroundStyle(Palette.text.color)
                    Text(count.formatted()).font(TextStyle.groupHeader.weight(.regular).font.monospacedDigit()).foregroundStyle(Palette.text3.color)
                }
                .frame(minHeight: 44)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityValue(folded ? "Folded" : "Open")
            Spacer(minLength: Space.m)
            if let stageAll {
                Button(action: stage) {
                    Text(stageAll).font(TextStyle.groupHeader.weight(.medium).font.monospacedDigit()).foregroundStyle(Palette.text2.color)
                        .frame(minHeight: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.pressable)
                .disabled(busy)
                .opacity(busy ? 0.4 : 1)
            }
        }
        .padding(.horizontal, FlatRow.margin)
        .padding(.top, Space.l)
    }
}
