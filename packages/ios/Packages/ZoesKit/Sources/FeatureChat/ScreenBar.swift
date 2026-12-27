import DesignSystem
import SwiftUI

@MainActor
struct ScreenBar<Middle: View, Trailing: View>: View {
    let back: () -> Void
    @ViewBuilder let middle: Middle
    @ViewBuilder let trailing: Trailing

    var body: some View {
        HStack(spacing: Space.s) {
            CircleButton(.chevronLeft, label: "Back", action: back)
            middle.frame(maxWidth: .infinity)
            trailing
        }
        .padding(.horizontal, Space.l)
        .frame(minHeight: RowHeight.topBar)
    }
}
