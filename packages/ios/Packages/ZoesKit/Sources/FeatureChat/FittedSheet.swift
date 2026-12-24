import DesignSystem
import SwiftUI

/// A sheet as tall as what it holds, which scrolls between its header and its buttons once it no longer fits.
@MainActor
struct FittedSheet<Header: View, Content: View, Footer: View>: View {
    @ViewBuilder let header: Header
    @ViewBuilder let content: Content
    @ViewBuilder let footer: Footer
    @State private var heights: [Part: CGFloat] = [:]

    private enum Part { case header, content, footer }

    var body: some View {
        VStack(spacing: 0) {
            header
                .padding(EdgeInsets(top: Space.section, leading: Space.section, bottom: Space.s, trailing: Space.section))
                .onHeight { heights[.header] = $0 }
            ScrollView {
                content
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(EdgeInsets(top: Space.xs, leading: Space.section, bottom: Space.l, trailing: Space.section))
                    .onHeight { heights[.content] = $0 }
            }
            .scrollBounceBehavior(.basedOnSize)
            footer
                .padding(EdgeInsets(top: Space.xs, leading: Space.section, bottom: Space.m, trailing: Space.section))
                .onHeight { heights[.footer] = $0 }
        }
        .tint(Palette.accent.color)
        .presentationDetents([.height(max(heights.values.reduce(0, +), 160))])
        .presentationDragIndicator(.visible)
        .presentationBackground(Palette.bg.color)
    }
}
