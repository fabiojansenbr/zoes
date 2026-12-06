import DesignSystem
import SwiftUI

@MainActor
struct OpenOnGitHub: View {
    let url: URL

    var body: some View {
        Link(destination: url) {
            HStack(spacing: Space.s) {
                Icon.external.image(size: 15).font(.system(size: 13, weight: .medium))
                Text("Open on GitHub").font(.system(size: 14, weight: .semibold))
            }
            .foregroundStyle(Palette.text.color)
            .padding(.horizontal, Space.m)
            .frame(height: 36)
            .background(Palette.surface.color, in: Capsule(style: .circular))
            .overlay(Capsule(style: .circular).strokeBorder(Palette.line.color, lineWidth: Border.width))
        }
    }
}
