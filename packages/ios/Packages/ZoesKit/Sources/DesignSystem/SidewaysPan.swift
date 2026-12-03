#if os(iOS)
    import SwiftUI
    import UIKit

    /// A pan that starts only when the finger moves more sideways than up or down, and reports how far across (and, as it
    /// ends, how fast, in points a second). A SwiftUI drag on a row of a scroll view holds up the scroll and leaves the
    /// row's link pressed, so a vertical drag that starts on a row opens it instead of scrolling.
    public struct SidewaysPan: UIGestureRecognizerRepresentable {
        let began: () -> Void
        let moved: (CGFloat) -> Void
        let ended: (_ x: CGFloat, _ velocity: CGFloat) -> Void
        /// The system took the touch (a multitasking gesture, a call); nothing is run.
        let cancelled: () -> Void

        public init(began: @escaping () -> Void = {}, moved: @escaping (CGFloat) -> Void, ended: @escaping (_ x: CGFloat, _ velocity: CGFloat) -> Void, cancelled: @escaping () -> Void) {
            self.began = began
            self.moved = moved
            self.ended = ended
            self.cancelled = cancelled
        }

        public func makeCoordinator(converter: CoordinateSpaceConverter) -> Coordinator { Coordinator() }

        public func makeUIGestureRecognizer(context: Context) -> UIPanGestureRecognizer {
            let pan = UIPanGestureRecognizer()
            pan.delegate = context.coordinator
            return pan
        }

        public func handleUIGestureRecognizerAction(_ recognizer: UIPanGestureRecognizer, context: Context) {
            let x = recognizer.translation(in: recognizer.view).x
            switch recognizer.state {
            case .began:
                began()
                moved(x)
            case .changed: moved(x)
            case .ended: ended(x, recognizer.velocity(in: recognizer.view).x)
            case .cancelled, .failed: cancelled()
            default: break
            }
        }

        public final class Coordinator: NSObject, UIGestureRecognizerDelegate {
            public func gestureRecognizerShouldBegin(_ recognizer: UIGestureRecognizer) -> Bool {
                guard let pan = recognizer as? UIPanGestureRecognizer else { return false }
                let v = pan.velocity(in: pan.view)
                return abs(v.x) > abs(v.y)
            }
        }
    }
#endif
