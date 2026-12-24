import DesignSystem
import SwiftUI

@MainActor
struct ChangesTitle: View {
    let title: String
    let files: Int
    let added: Int
    let removed: Int

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.m) {
            Text(title).textStyle(.largeTitle).foregroundStyle(Palette.text.color).lineLimit(1).minimumScaleFactor(0.5)
                .accessibilityAddTraits(.isHeader)
            Spacer(minLength: 0)
            if files > 0 {
                HStack(spacing: Space.s) {
                    Text("\(files.formatted()) file\(files == 1 ? "" : "s")").foregroundStyle(Palette.text2.color)
                    LineCounts(status: nil, added: added, removed: removed, font: TextStyle.groupHeader.weight(.medium).font.monospacedDigit())
                }
                .font(TextStyle.groupHeader.weight(.regular).font.monospacedDigit())
                .fixedSize()
            }
        }
        .padding(.horizontal, FlatRow.margin)
        .padding(.top, Space.s)
    }
}
