import DesignSystem
import SwiftUI

/// One property of the PR: a leading icon and its name in a column, then its value. A row continuing the one above has neither.
@MainActor
struct PrPropertyRow<Value: View>: View {
    let icon: Image?
    let label: String
    @ViewBuilder let value: Value
    @ScaledMetric(relativeTo: .body) private var column: CGFloat = 112

    var body: some View {
        HStack(spacing: 0) {
            HStack(spacing: 10) {
                (icon ?? Image(systemName: "circle")).font(.system(size: 14)).foregroundStyle(Palette.text3.color).frame(width: 16)
                    .opacity(icon == nil ? 0 : 1)
                Text(label).foregroundStyle(Palette.text2.color).lineLimit(1)
            }
            .frame(width: column, alignment: .leading)
            HStack(spacing: 7) { value }
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .font(.system(size: 15))
        .foregroundStyle(Palette.text.color)
        .frame(minHeight: 38)
    }
}
