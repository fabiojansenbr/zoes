import DesignSystem
import SwiftUI

@MainActor
struct PairingBar<Trailing: View>: View {
    let icon: Icon?
    let label: String
    var title: String?
    var titleColor: Color = Palette.text.color
    let leading: () -> Void
    @ViewBuilder let trailing: Trailing

    var body: some View {
        HStack {
            if let icon { CircleButton(icon, label: label, action: leading) } else { Color.clear.frame(width: 36, height: 36) }
            Spacer(minLength: Space.s)
            trailing
        }
        .overlay {
            if let title { Text(title).font(.system(size: 17, weight: .semibold)).foregroundStyle(titleColor).accessibilityAddTraits(.isHeader) }
        }
        .padding(.horizontal, Space.l)
        .frame(height: 52)
    }
}

extension PairingBar where Trailing == EmptyView {
    init(_ icon: Icon?, label: String, title: String? = nil, titleColor: Color = Palette.text.color, leading: @escaping () -> Void) {
        self.init(icon: icon, label: label, title: title, titleColor: titleColor, leading: leading) { EmptyView() }
    }
}
