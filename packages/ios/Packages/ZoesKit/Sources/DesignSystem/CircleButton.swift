import SwiftUI

@MainActor
public struct CircleButton: View {
    let icon: Icon
    let label: String
    let badge: Bool
    let ghost: Bool
    let large: Bool
    let action: () -> Void

    public init(_ icon: Icon, label: String, badge: Bool = false, ghost: Bool = false, large: Bool = false, action: @escaping () -> Void) {
        self.icon = icon
        self.label = label
        self.badge = badge
        self.ghost = ghost
        self.large = large
        self.action = action
    }

    private var diameter: CGFloat { large ? 40 : 36 }

    public var body: some View {
        Button(action: action) {
            icon.image(size: 18)
                .font(.system(size: icon.circleGlyphSize + (large ? 2 : 0), weight: .medium))
                .foregroundStyle(Palette.text.color)
                .frame(width: diameter, height: diameter)
                .modifier(CircleFace(ghost: ghost))
                .overlay(alignment: .topTrailing) {
                    if badge {
                        Circle().fill(Palette.accent.color).frame(width: 9, height: 9)
                            .overlay(Circle().strokeBorder(Palette.bg.color, lineWidth: 2).padding(-2))
                            .offset(x: 1, y: -1)
                    }
                }
                // A 44pt hit area around the circle without taking the room in the bar's layout.
                .padding((44 - diameter) / 2)
                .contentShape(Circle())
                .padding((diameter - 44) / 2)
        }
        .buttonStyle(.pressable)
        .accessibilityLabel(label)
    }
}

private struct CircleFace: ViewModifier {
    let ghost: Bool

    func body(content: Content) -> some View {
        if ghost {
            content.overlay(Circle().strokeBorder(Palette.line.color, lineWidth: Border.width))
        } else {
            content.glass(in: Circle(), interactive: true)
        }
    }
}

extension Icon {
    /// The size its glyph takes in a round nav button, as the design draws each: close and copy small, more smaller than the rest.
    var circleGlyphSize: CGFloat {
        switch self {
        case .close, .copy: 12
        case .more: 15
        default: 16
        }
    }
}
