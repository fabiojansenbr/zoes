import SwiftUI

public enum Space {
    public static let xxs: CGFloat = 2
    /// Icon to label.
    public static let xs: CGFloat = 4
    /// Between chips, toolbar items.
    public static let s: CGFloat = 8
    /// A row's padding, icon to text.
    public static let m: CGFloat = 12
    /// The screen's side margin, a card's padding.
    public static let l: CGFloat = 16
    /// Inside a section.
    public static let section: CGFloat = 20
    /// Between groups.
    public static let xl: CGFloat = 24
    /// Between blocks of a screen.
    public static let xxl: CGFloat = 32
}

public enum Radius {
    /// Small controls, keys.
    public static let small: CGFloat = 8
    /// Grouped cards, rows in groups, menus, buttons, fields.
    public static let card: CGFloat = 12
    /// A project's tile in the scope strip.
    public static let tile: CGFloat = 14
    /// Popovers anchored to a control: the model picker.
    public static let popover: CGFloat = 16
    /// The composer: half its one-line height, so it starts as a capsule.
    public static let composer: CGFloat = 26
    public static let sheet: CGFloat = 24

    public static func agentTile(_ size: CGFloat) -> CGFloat { (size * 0.29 * 10).rounded() / 10 }
}

/// Borders are always one hairline; only floating things have a shadow.
public enum Border {
    public static let width: CGFloat = 1
}

public enum RowHeight {
    public static let single: CGFloat = 44
    public static let double: CGFloat = 62
    public static let topBar: CGFloat = 52
    /// Where a row's separator starts: past a 28pt tile and its 12pt padding and gap.
    public static let separatorInset: CGFloat = 52
}

extension View {
    /// The one shadow in the design, for things floating over content: the composer, menus, popovers, toasts.
    public func floatingShadow() -> some View {
        modifier(FloatingShadow())
    }

    public func cardBackground(_ fill: Token = Palette.surface, radius: CGFloat = Radius.card, line: Token = Palette.line) -> some View {
        background(fill.color, in: RoundedRectangle(cornerRadius: radius, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: radius, style: .continuous).strokeBorder(line.color, lineWidth: Border.width))
    }
}

private struct FloatingShadow: ViewModifier {
    @Environment(\.colorScheme) private var scheme

    func body(content: Content) -> some View {
        let dark = scheme == .dark
        content
            .shadow(color: .black.opacity(dark ? 0.3 : 0.04), radius: 1, y: 1)
            .shadow(color: Color(red: 0.08, green: 0.08, blue: 0.07).opacity(dark ? 0.45 : 0.12), radius: 12, y: dark ? 12 : 10)
    }
}
