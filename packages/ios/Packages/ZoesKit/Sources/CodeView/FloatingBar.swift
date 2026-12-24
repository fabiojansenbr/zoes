import DesignSystem
import SwiftUI

/// The controls floating over the bottom of a screen, on a fade to its background.
@MainActor
public struct FloatingBar<Content: View>: View {
    let content: Content

    public init(@ViewBuilder content: () -> Content) {
        self.content = content()
    }

    public var body: some View {
        HStack(alignment: .bottom, spacing: Space.s) { content }
            .frame(maxWidth: 560)
            .frame(maxWidth: .infinity)
            .padding(.horizontal, Space.l)
            .padding(.top, Space.xl)
            .padding(.bottom, Space.s)
            .background {
                LinearGradient(colors: [Palette.bg.color.opacity(0), Palette.bg.color], startPoint: .top, endPoint: UnitPoint(x: 0.5, y: 0.7))
                    .ignoresSafeArea()
                    .allowsHitTesting(false)
            }
    }
}

/// Small controls floating over the bottom right of a diff, each its own glass, with the code in plain view around them.
@MainActor
public struct FloatingCorner<Content: View>: View {
    let content: Content

    public init(@ViewBuilder content: () -> Content) {
        self.content = content()
    }

    public var body: some View {
        HStack(spacing: Space.s) { content }
            .frame(maxWidth: .infinity, alignment: .trailing)
            .padding(.horizontal, Space.l)
            .padding(.vertical, Space.s)
    }
}

/// The button set into a floating card: solid once it's `ready`, quiet until then.
public struct CardButtonFace: ViewModifier {
    public static let height: CGFloat = 40
    let ready: Bool
    @Environment(\.isEnabled) private var isEnabled

    public init(ready: Bool = true) {
        self.ready = ready
    }

    public func body(content: Content) -> some View {
        content
            .font(TextStyle.groupHeader.font.monospacedDigit())
            .foregroundStyle((ready ? Palette.textInverse : Palette.text2).color)
            .lineLimit(1)
            .padding(.horizontal, Space.l)
            .frame(height: Self.height)
            .background((ready ? Palette.text : Palette.fill).color, in: Capsule())
            .animation(.easeOut(duration: 0.16), value: ready)
            .opacity(isEnabled ? 1 : 0.4)
            .contentShape(Capsule())
    }
}

/// A floating bar's buttons: a glass capsule, or a solid one for its `primary`.
public struct BarButtonStyle: ButtonStyle {
    public static let height: CGFloat = 50
    /// In a `FloatingCorner`.
    public static let small: CGFloat = 44
    let primary: Bool
    let round: Bool
    let height: CGFloat
    @Environment(\.isEnabled) private var isEnabled
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    public init(primary: Bool = false, round: Bool = false, height: CGFloat = Self.height) {
        self.primary = primary
        self.round = round
        self.height = height
    }

    public func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(TextStyle.callout.weight(.semibold).font.monospacedDigit())
            .lineLimit(1)
            .foregroundStyle((primary ? Palette.textInverse : Palette.text).color)
            .padding(.horizontal, round ? 0 : Space.l)
            .frame(width: round ? height : nil, height: height)
            .modifier(BarButtonFace(primary: primary))
            .contentShape(Capsule())
            .opacity(isEnabled ? 1 : 0.4)
            .scaleEffect(configuration.isPressed && !reduceMotion ? 0.97 : 1)
            .animation(.easeOut(duration: 0.16), value: configuration.isPressed)
    }
}

private struct BarButtonFace: ViewModifier {
    let primary: Bool

    func body(content: Content) -> some View {
        if primary { content.background(Palette.text.color, in: Capsule()) } else { content.glass(in: Capsule(), interactive: true) }
    }
}
