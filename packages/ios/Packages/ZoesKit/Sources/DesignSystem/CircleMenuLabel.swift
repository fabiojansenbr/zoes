import SwiftUI

@MainActor
public struct CircleMenuLabel: View {
    let icon: Icon

    public init(icon: Icon) {
        self.icon = icon
    }

    public var body: some View {
        icon.image(size: 18)
            .font(.system(size: icon.circleGlyphSize, weight: .medium))
            .foregroundStyle(Palette.text.color)
            .frame(width: 36, height: 36)
            .background(Palette.surface.color, in: Circle())
            .overlay(Circle().strokeBorder(Palette.line.color, lineWidth: Border.width))
            .padding(4)
            .contentShape(Circle())
            .padding(-4)
    }
}
