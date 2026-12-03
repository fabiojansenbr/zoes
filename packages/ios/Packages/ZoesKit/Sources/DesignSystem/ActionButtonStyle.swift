import SwiftUI

public struct ActionButtonStyle: ButtonStyle {
    public enum Kind: Hashable, Sendable {
        case primary, secondary, destructive, accent
        /// Accent text alone, as a sheet's Cancel under its primary.
        case link
    }

    public enum Size: Hashable, Sendable {
        case regular
        case small
        case large
    }

    public enum Shape: Hashable, Sendable {
        case rounded, capsule
    }

    let kind: Kind
    let size: Size
    let shape: Shape
    let fullWidth: Bool
    @Environment(\.isEnabled) private var isEnabled

    public init(_ kind: Kind = .primary, size: Size = .regular, shape: Shape? = nil, fullWidth: Bool = false) {
        self.kind = kind
        self.size = size
        self.shape = shape ?? (size == .small ? .capsule : .rounded)
        self.fullWidth = fullWidth
    }

    public func makeBody(configuration: Configuration) -> some View {
        let colors = Self.colors(kind)
        let metrics = Self.metrics(size)
        let label = configuration.label
            .font(.system(size: metrics.font, weight: .semibold))
            .lineLimit(1)
            .foregroundStyle(colors.text.color)
            .padding(.horizontal, size == .small ? Space.m : Space.l)
            .frame(maxWidth: fullWidth ? .infinity : nil)
            .frame(height: metrics.height)
        return Group {
            if shape == .capsule {
                label.filled(Capsule(style: .circular), colors)
            } else {
                label.filled(RoundedRectangle(cornerRadius: metrics.radius, style: .continuous), colors)
            }
        }
        .opacity(configuration.isPressed ? 0.7 : isEnabled ? 1 : 0.45)
        .frame(minHeight: HitTarget.minimum)
    }

    static func metrics(_ size: Size) -> (font: CGFloat, height: CGFloat, radius: CGFloat) {
        switch size {
        case .small: (13, 32, Radius.card)
        case .regular: (15, 44, Radius.card)
        case .large: (16, 52, Radius.tile)
        }
    }

    public static func colors(_ kind: Kind) -> (text: Token, fill: Token, line: Token?) {
        switch kind {
        case .primary: (Palette.textInverse, Palette.text, nil)
        case .secondary: (Palette.text, Palette.surface, Palette.line)
        case .destructive: (Palette.red, Palette.surface, Palette.line)
        case .accent: (Token(0xFFFFFFFF, 0x111111FF), Palette.accent, nil)
        case .link: (Palette.accent, Token.fixed(0), nil)
        }
    }
}

extension ButtonStyle where Self == ActionButtonStyle {
    public static func action(_ kind: ActionButtonStyle.Kind = .primary, size: ActionButtonStyle.Size = .regular, fullWidth: Bool = false) -> ActionButtonStyle {
        ActionButtonStyle(kind, size: size, fullWidth: fullWidth)
    }
}

extension View {
    fileprivate func filled<S: InsettableShape>(_ shape: S, _ colors: (text: Token, fill: Token, line: Token?)) -> some View {
        background(colors.fill.color, in: shape)
            .overlay {
                if let line = colors.line { shape.strokeBorder(line.color, lineWidth: Border.width) }
            }
            .contentShape(shape)
    }
}
