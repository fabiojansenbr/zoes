import DesignSystem
import SwiftUI

struct SwipeButton {
    let title: String
    let icon: Icon
    let tint: Color
    var menu: [Choice] = []
    let action: @MainActor () -> Void

    static let neutral = Color(red: 0x5E / 255, green: 0x5E / 255, blue: 0x59 / 255)
    static let light = Color(red: 0xA3 / 255, green: 0xA3 / 255, blue: 0x9E / 255)

    static func pin(_ pinned: Bool, action: @escaping @MainActor () -> Void) -> SwipeButton {
        SwipeButton(title: pinned ? "Unpin" : "Pin", icon: .pin, tint: neutral, action: action)
    }

    /// Opens a menu of the actions the band has no room for.
    static func more(_ choices: [Choice]) -> SwipeButton {
        SwipeButton(title: "More", icon: .more, tint: light, menu: choices) {}
    }

    static func close(action: @escaping @MainActor () -> Void) -> SwipeButton {
        SwipeButton(title: "Close", icon: .close, tint: Palette.redBar.color, action: action)
    }
}

extension SwipeButton {
    init(_ choice: Choice) {
        self.init(title: choice.title, icon: choice.icon ?? .more, tint: choice.destructive ? Palette.redBar.color : Self.neutral, action: choice.action)
    }
}

/// Drawn here because `swipeActions` needs a `List` and the cards aren't one.
@MainActor
struct Swipe: ViewModifier {
    let buttons: [SwipeButton]
    var open = false
    @State private var settled: CGFloat?
    @State private var drag: CGFloat = 0
    @State private var dragging = false
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private static let slot: CGFloat = 68

    private var width: CGFloat { Self.slot * CGFloat(buttons.count) }

    func body(content: Content) -> some View {
        let shown = Self.stretch(rest + drag, width: width)
        content
            .overlay {
                if shown != 0 { Color.clear.contentShape(Rectangle()).onTapGesture { settle(0) } }
            }
            // The row's link must not open its chat when a swipe's finger lifts.
            .disabled(dragging)
            .modifier(Slid(x: shown) { band($0) })
            .clipped()
            .contentShape(Rectangle())
            #if os(iOS)
                .gesture(SidewaysPan(moved: { dragging = true; drag = $0 }, ended: { end($0, velocity: $1) }, cancelled: { end(0, velocity: 0) }))
            #endif
            .accessibilityActions {
                ForEach(Array(spoken.enumerated()), id: \.offset) { _, b in Button(b.title) { b.action() } }
            }
    }

    /// A menu's actions in place of its button, so VoiceOver reaches each.
    private var spoken: [(title: String, action: @MainActor () -> Void)] {
        buttons.flatMap { b in b.menu.isEmpty ? [(b.title, b.action)] : b.menu.map { ($0.title, $0.action) } }
    }

    private var rest: CGFloat {
        settled ?? (open ? -width : 0)
    }

    @ViewBuilder
    private func band(_ shown: CGFloat) -> some View {
        if shown < 0 {
            let revealed = min(-shown / width, 1)
            HStack(spacing: 0) {
                ForEach(buttons.indices, id: \.self) { i in button(buttons[i], revealed: revealed) }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .trailing)
            .background(Palette.surface.color)
        }
    }

    @ViewBuilder
    private func button(_ swipe: SwipeButton, revealed: CGFloat) -> some View {
        if swipe.menu.isEmpty {
            Button {
                settle(0)
                swipe.action()
            } label: {
                label(swipe, revealed: revealed)
            }
            .buttonStyle(.plain)
            .accessibilityHidden(true)
        } else {
            Menu {
                ChoiceButtons(swipe.menu.map { c in Choice(title: c.title, icon: c.icon, checked: c.checked, destructive: c.destructive) { settle(0); c.action() } })
            } label: {
                label(swipe, revealed: revealed)
            }
            .buttonStyle(.plain)
            .menuIndicator(.hidden)
            .accessibilityHidden(true)
        }
    }

    private func label(_ swipe: SwipeButton, revealed: CGFloat) -> some View {
        VStack(spacing: 2) {
            swipe.icon.image(size: 15)
                .font(.system(size: 14, weight: .semibold))
                .foregroundStyle(.white)
                .frame(width: 48)
                .frame(minHeight: 18, maxHeight: 34)
                .background(swipe.tint, in: Capsule())
            Text(swipe.title)
                .font(.system(size: 11, weight: .medium))
                .foregroundStyle(Palette.text2.color)
                .lineLimit(1)
                .minimumScaleFactor(0.8)
        }
        .padding(.vertical, 4)
        .opacity(revealed)
        .scaleEffect(reduceMotion ? 1 : 0.8 + 0.2 * revealed)
        .frame(width: Self.slot)
        .frame(maxHeight: .infinity)
        .contentShape(Rectangle())
    }

    /// Past the band's width the row follows the finger less and less, as a scroll view does past its end.
    nonisolated static func stretch(_ x: CGFloat, width: CGFloat) -> CGFloat {
        if x > 0 { return 0 }
        if x < -width { return -width - rubber(-width - x, width: width) }
        return x
    }

    private nonisolated static func rubber(_ over: CGFloat, width: CGFloat) -> CGFloat {
        width == 0 ? 0 : (1 - 1 / (over * 0.55 / width + 1)) * width
    }

    /// How far the row moves for each point the finger does: all of it within the band, less and less past it.
    nonisolated static func give(_ x: CGFloat, width: CGFloat) -> CGFloat {
        guard x <= 0, width > 0 else { return 0 }
        guard x < -width else { return 1 }
        let d = (-width - x) * 0.55 / width + 1
        return 0.55 / (d * d)
    }

    /// A flick carries the row on as far as a scroll view's fast deceleration would (0.1s of its speed).
    nonisolated static func resting(rest: CGFloat, translation: CGFloat, velocity: CGFloat = 0, width: CGFloat) -> CGFloat {
        let clamp = { (x: CGFloat) in min(max(x, -width), 0) }
        let end = clamp(clamp(rest + translation) + velocity * 0.1)
        return -end > width / 2 ? -width : 0
    }

    nonisolated static let settleDuration = 0.3

    /// A shut doesn't overshoot, or the row would slide past its place and show a gap.
    nonisolated static func bounce(to: CGFloat) -> Double { to == 0 ? 0 : 0.1 }

    /// Starts at the row's speed, so it doesn't stall as it's let go.
    nonisolated static func spring(from: CGFloat, to: CGFloat, velocity: CGFloat) -> Animation {
        .interpolatingSpring(duration: settleDuration, bounce: bounce(to: to), initialVelocity: pace(from: from, to: to, velocity: velocity))
    }

    /// The row's speed as a share of the way left, a second; capped where a spring with no bounce starts to carry past its
    /// end, so a hard flick doesn't throw the row further than a drag could.
    nonisolated static func pace(from: CGFloat, to: CGFloat, velocity: CGFloat) -> Double {
        let distance = to - from
        guard distance != 0 else { return 0 }
        return min(Double(velocity / distance), 2 * .pi / settleDuration)
    }

    private func end(_ translation: CGFloat, velocity: CGFloat) {
        settle(Self.resting(rest: rest, translation: translation, velocity: velocity, width: width), velocity: velocity)
        Task { dragging = false }
    }

    private func settle(_ x: CGFloat, velocity: CGFloat = 0) {
        let from = Self.stretch(rest + drag, width: width)
        let speed = velocity * Self.give(rest + drag, width: width)
        withAnimation(reduceMotion ? nil : Self.spring(from: from, to: x, velocity: speed)) {
            drag = 0
            settled = x
        }
    }
}

/// Decides the row's fill and the band from the offset on screen, frame by frame: decided from where a settle ends, both
/// would cross-fade while the row slides, and the band would show through the row.
private struct Slid<Band: View>: ViewModifier, Animatable {
    var x: CGFloat
    let band: (CGFloat) -> Band

    nonisolated var animatableData: CGFloat {
        get { x }
        set { x = newValue }
    }

    func body(content: Content) -> some View {
        content
            // Opaque only while slid: at rest it would cover the card's hairline edge.
            .background(x == 0 ? Color.clear : Palette.surface.color)
            .offset(x: x)
            .background { band(x) }
    }
}

extension View {
    func swipe(_ buttons: [SwipeButton], open: Bool = false) -> some View {
        modifier(Swipe(buttons: buttons, open: open))
    }
}
