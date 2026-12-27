import DesignSystem
import SwiftUI

/// A row continuing the previous property omits its icon and label.
@MainActor
struct PrPropertyRow<Value: View>: View {
    let icon: Image?
    let label: String
    @ViewBuilder let value: Value
    @Environment(\.dynamicTypeSize) private var typeSize
    @ScaledMetric(relativeTo: .subheadline) private var column: CGFloat = 112

    var body: some View {
        let stacked = typeSize.isAccessibilitySize
        let layout = stacked ? AnyLayout(VStackLayout(alignment: .leading, spacing: Space.xs)) : AnyLayout(HStackLayout(spacing: 0))
        layout {
            if let icon {
                HStack(spacing: 10) {
                    icon.font(.system(size: 14)).foregroundStyle(Palette.text3.color).frame(width: 16)
                    Text(label).foregroundStyle(Palette.text2.color)
                }
                .frame(width: stacked ? nil : column, alignment: .leading)
            } else if !stacked {
                Color.clear.frame(width: column, height: 0)
            }
            HStack(spacing: 7) { value }
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .font(.subheadline)
        .foregroundStyle(Palette.text.color)
        .padding(.vertical, stacked ? Space.s : 0)
        .frame(minHeight: 38)
    }
}
