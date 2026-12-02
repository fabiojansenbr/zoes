import DesignSystem
import SwiftUI

struct SwipeButton {
    let title: String
    let icon: Icon
    let tint: Color
    let width: CGFloat
    let action: @MainActor () -> Void

    static func pin(_ pinned: Bool, action: @escaping @MainActor () -> Void) -> SwipeButton {
        SwipeButton(title: pinned ? "Unpin" : "Pin", icon: .pin, tint: Color(red: 0x5E / 255, green: 0x5E / 255, blue: 0x59 / 255), width: 116, action: action)
    }

    static func close(action: @escaping @MainActor () -> Void) -> SwipeButton {
        SwipeButton(title: "Close", icon: .close, tint: Palette.redBar.color, width: 104, action: action)
    }
}

/// Drawn here because `swipeActions` needs a `List` and the cards aren't one.
@MainActor
struct Swipe: ViewModifier {
    let leading: SwipeButton?
    let trailing: SwipeButton?
    var open: HorizontalEdge?
    @State private var settled: CGFloat?
    @State private var drag: CGFloat = 0
    @State private var dragging = false
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    func body(content: Content) -> some View {
        let shown = stretch(rest + drag)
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
                if let leading { Button(leading.title) { leading.action() } }
                if let trailing { Button(trailing.title) { trailing.action() } }
            }
    }

    private var rest: CGFloat {
        settled ?? open.map { $0 == .leading ? leading?.width ?? 0 : -(trailing?.width ?? 0) } ?? 0
    }

    @ViewBuilder
    private func band(_ shown: CGFloat) -> some View {
        if shown > 0, let leading {
            button(leading, alignment: .leading, shown: shown)
        } else if shown < 0, let trailing {
            button(trailing, alignment: .trailing, shown: shown)
        }
    }

    private func button(_ swipe: SwipeButton, alignment: Alignment, shown: CGFloat) -> some View {
        let revealed = min(abs(shown) / swipe.width, 1)
        return Button {
            settle(0)
            swipe.action()
        } label: {
            HStack(spacing: 6) {
                if alignment == .leading { swipe.icon.image(size: 14).font(.system(size: 13, weight: .semibold)) }
                Text(swipe.title)
                if alignment == .trailing { swipe.icon.image(size: 14).font(.system(size: 13, weight: .semibold)) }
            }
            .font(.system(size: 13, weight: .semibold))
            .foregroundStyle(.white)
            .opacity(revealed)
            .scaleEffect(reduceMotion ? 1 : 0.8 + 0.2 * revealed)
            .padding(.horizontal, 18)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: alignment)
            .background(swipe.tint)
        }
        .buttonStyle(.plain)
        .accessibilityHidden(true)
    }

    private func stretch(_ x: CGFloat) -> CGFloat {
        Self.stretch(x, leading: leading?.width ?? 0, trailing: trailing?.width ?? 0)
    }

    nonisolated static func clamp(_ x: CGFloat, leading: CGFloat, trailing: CGFloat) -> CGFloat {
        min(max(x, -trailing), leading)
    }

    /// Past a band's width the row follows the finger less and less, as a scroll view does past its end.
    nonisolated static func stretch(_ x: CGFloat, leading: CGFloat, trailing: CGFloat) -> CGFloat {
        if x > leading { return leading + rubber(x - leading, width: leading) }
        if x < -trailing { return -trailing - rubber(-trailing - x, width: trailing) }
        return x
    }

    private nonisolated static func rubber(_ over: CGFloat, width: CGFloat) -> CGFloat {
        width == 0 ? 0 : (1 - 1 / (over * 0.55 / width + 1)) * width
    }

    /// How far the row moves for each point the finger does: all of it within the bands, less and less past them.
    nonisolated static func give(_ x: CGFloat, leading: CGFloat, trailing: CGFloat) -> CGFloat {
        let (over, width) = x > leading ? (x - leading, leading) : x < -trailing ? (-trailing - x, trailing) : (0, 1)
        guard width > 0 else { return 0 }
        let d = over * 0.55 / width + 1
        return over == 0 ? 1 : 0.55 / (d * d)
    }

    /// A flick carries the row on as far as a scroll view's fast deceleration would (0.1s of its speed), but not across shut
    /// to the other band.
    nonisolated static func resting(rest: CGFloat, translation: CGFloat, velocity: CGFloat = 0, leading: CGFloat, trailing: CGFloat) -> CGFloat {
        let at = clamp(rest + translation, leading: leading, trailing: trailing)
        var end = clamp(at + velocity * 0.1, leading: leading, trailing: trailing)
        if at * end < 0 { end = 0 }
        if end > leading / 2 { return leading }
        if -end > trailing / 2 { return -trailing }
        return 0
    }

    nonisolated static let settleDuration = 0.3

    /// A shut doesn't overshoot, or the far band would flash.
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
        settle(Self.resting(rest: rest, translation: translation, velocity: velocity, leading: leading?.width ?? 0, trailing: trailing?.width ?? 0), velocity: velocity)
        Task { dragging = false }
    }

    private func settle(_ x: CGFloat, velocity: CGFloat = 0) {
        let (leading, trailing) = (leading?.width ?? 0, trailing?.width ?? 0)
        let from = Self.stretch(rest + drag, leading: leading, trailing: trailing)
        let speed = velocity * Self.give(rest + drag, leading: leading, trailing: trailing)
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
    func swipe(leading: SwipeButton? = nil, trailing: SwipeButton? = nil, open: HorizontalEdge? = nil) -> some View {
        modifier(Swipe(leading: leading, trailing: trailing, open: open))
    }
}
