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
        let rest = settled ?? open.map { $0 == .leading ? leading?.width ?? 0 : -(trailing?.width ?? 0) } ?? 0
        let shown = clamp(rest + drag)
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
                .gesture(SidewaysPan(moved: { dragging = true; drag = $0 }, ended: { end($0, rest: rest) }, cancelled: { end(0, rest: rest) }))
            #endif
            .accessibilityActions {
                if let leading { Button(leading.title) { leading.action() } }
                if let trailing { Button(trailing.title) { trailing.action() } }
            }
    }

    @ViewBuilder
    private func band(_ shown: CGFloat) -> some View {
        if shown > 0, let leading {
            button(leading, alignment: .leading)
        } else if shown < 0, let trailing {
            button(trailing, alignment: .trailing)
        }
    }

    private func button(_ swipe: SwipeButton, alignment: Alignment) -> some View {
        Button {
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
            .padding(.horizontal, 18)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: alignment)
            .background(swipe.tint)
        }
        .buttonStyle(.plain)
        .accessibilityHidden(true)
    }

    private func clamp(_ x: CGFloat) -> CGFloat {
        Self.clamp(x, leading: leading?.width ?? 0, trailing: trailing?.width ?? 0)
    }

    nonisolated static func clamp(_ x: CGFloat, leading: CGFloat, trailing: CGFloat) -> CGFloat {
        min(max(x, -trailing), leading)
    }

    nonisolated static func resting(rest: CGFloat, translation: CGFloat, leading: CGFloat, trailing: CGFloat) -> CGFloat {
        let end = clamp(rest + translation, leading: leading, trailing: trailing)
        if end > leading / 2 { return leading }
        if -end > trailing / 2 { return -trailing }
        return 0
    }

    private func end(_ translation: CGFloat, rest: CGFloat) {
        drag = 0
        settle(Self.resting(rest: rest, translation: translation, leading: leading?.width ?? 0, trailing: trailing?.width ?? 0))
        Task { dragging = false }
    }

    private func settle(_ x: CGFloat) {
        withAnimation(reduceMotion ? nil : .snappy(duration: 0.25)) { settled = x }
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
