import DesignSystem
import SwiftUI

@MainActor
struct PrBottomBar<Content: View>: View {
    let padding: CGFloat
    @ViewBuilder let content: Content

    init(padding: CGFloat = Space.m, @ViewBuilder content: () -> Content) {
        self.padding = padding
        self.content = content()
    }

    var body: some View {
        content
            .padding(padding)
            .frame(maxWidth: 560)
            .glass(in: RoundedRectangle(cornerRadius: Radius.composer, style: .continuous))
            .padding(.horizontal, Space.l)
            .padding(.vertical, Space.s)
    }
}
