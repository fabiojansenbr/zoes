import DesignSystem
import Observation
import SwiftUI

/// A button a row shows when swiped from one edge, as `swipeActions` does in a `List`.
struct SwipeAction {
    let title: String
    let tint: Color
    let action: () -> Void
}

/// The one row of a list that shows its swipe buttons, so opening another or scrolling shuts it.
@MainActor
@Observable
final class SwipeOpen {
    fileprivate var id: String?
    fileprivate var edge: HorizontalEdge = .leading
    fileprivate let held: [String: HorizontalEdge]

    init(held: [String: HorizontalEdge] = [:]) { self.held = held }

    func close() { id = nil }

    fileprivate func edge(of row: String) -> HorizontalEdge? {
        held[row] ?? (id == row ? edge : nil)
    }
}

extension View {
    /// Scrolling shuts the open row, as it does in a `List`.
    @MainActor func closesSwipe(_ open: SwipeOpen) -> some View {
        modifier(ClosesSwipe(open: open))
    }

    /// Swipe from the leading edge for `leading`, from the trailing edge for `trailing`; a full swipe runs it. Rows of a
    /// lazy stack can't use `swipeActions`, which only a `List` draws.
    @MainActor func swipe(_ id: String, open: SwipeOpen, leading: SwipeAction?, trailing: SwipeAction?) -> some View {
        modifier(Swipe(id: id, open: open, leading: leading, trailing: trailing))
    }
}

@MainActor
private struct ClosesSwipe: ViewModifier {
    let open: SwipeOpen
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    func body(content: Content) -> some View {
        #if os(iOS)
            content.onScrollPhaseChange { _, phase in
                if phase == .interacting, open.id != nil { withAnimation(Swipe.spring(reduceMotion: reduceMotion)) { open.close() } }
            }
        #else
            content
        #endif
    }
}

@MainActor
private struct Swipe: ViewModifier {
    let id: String
    let open: SwipeOpen
    let leading: SwipeAction?
    let trailing: SwipeAction?

    static let button: CGFloat = 96
    /// Past this a swipe runs the action without a tap, as a full swipe does.
    static let full: CGFloat = 200
    static func spring(reduceMotion: Bool) -> Animation? { reduceMotion ? nil : .spring(duration: 0.3, bounce: 0.1) }

    @State private var drag: CGFloat = 0
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    func body(content: Content) -> some View {
        let x = offset(drag)
        let row = content
            .offset(x: x)
            .background(alignment: x > 0 ? .leading : .trailing) {
                if x > 0, let leading { button(leading, width: x, edge: .leading) } else if x < 0, let trailing { button(trailing, width: -x, edge: .trailing) }
            }
            .clipped()
        #if os(iOS)
            row
                .overlay {
                    if open.id == id { Color.clear.contentShape(Rectangle()).onTapGesture { settle { open.close() } } }
                }
                // `simultaneousGesture` takes no UIKit recognizer.
                .gesture(SidewaysPan(began: closeOthers, moved: { drag = $0 }, ended: { x, _ in ended(x) }, cancelled: { settle { drag = 0 } }))
                .accessibilityActions {
                    if let leading { Button(leading.title, action: leading.action) }
                    if let trailing { Button(trailing.title, action: trailing.action) }
                }
        #else
            row
        #endif
    }

    private var rest: CGFloat {
        switch open.edge(of: id) {
        case .leading: Self.button
        case .trailing: -Self.button
        case nil: 0
        }
    }

    private func offset(_ drag: CGFloat) -> CGFloat {
        let x = rest + drag
        return min(max(x, trailing == nil ? 0 : -.infinity), leading == nil ? 0 : .infinity)
    }

    private func closeOthers() {
        if open.id != nil, open.id != id { settle { open.close() } }
    }

    private func ended(_ translation: CGFloat) {
        let x = offset(translation)
        settle {
            drag = 0
            if x >= Self.full, let leading {
                open.close()
                leading.action()
            } else if x <= -Self.full, let trailing {
                open.close()
                trailing.action()
            } else if x > Self.button / 2 {
                open.id = id
                open.edge = .leading
            } else if x < -Self.button / 2 {
                open.id = id
                open.edge = .trailing
            } else if open.id == id {
                open.close()
            }
        }
    }

    private func button(_ a: SwipeAction, width: CGFloat, edge: HorizontalEdge) -> some View {
        Button {
            settle { open.close() }
            a.action()
        } label: {
            Text(a.title)
                .font(.system(size: 13, weight: .semibold))
                .lineLimit(1)
                .foregroundStyle(.white)
                .padding(.horizontal, Space.l)
                .frame(width: width, alignment: edge == .leading ? .leading : .trailing)
                .frame(maxHeight: .infinity)
                .background(a.tint)
        }
        .buttonStyle(.plain)
    }

    private func settle(_ change: () -> Void) {
        withAnimation(Self.spring(reduceMotion: reduceMotion), change)
    }
}
