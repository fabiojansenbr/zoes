import SwiftUI

extension View {
    /// Hides the system navigation bar and keeps edge-swipe Back, which UIKit turns off with the bar.
    @ViewBuilder
    public func hidesNavigationBar() -> some View {
        #if os(iOS)
            toolbar(.hidden, for: .navigationBar).background(SwipeBackKeeper())
        #else
            self
        #endif
    }
}

#if os(iOS)
    import UIKit

    /// While its screen is on top, answers for the stack's pop gesture; gives the system's own answerer back when it leaves.
    struct SwipeBackKeeper: UIViewControllerRepresentable {
        func makeUIViewController(context: Context) -> Keeper { Keeper() }

        func updateUIViewController(_ controller: Keeper, context: Context) {}

        final class Keeper: UIViewController, UIGestureRecognizerDelegate {
            private weak var stack: UINavigationController?
            /// The system's delegate, never another keeper: keepers come and go, and restoring a gone one leaves the
            /// gesture free to start on a root screen, which freezes the stack.
            private weak var original: UIGestureRecognizerDelegate?

            // Claimed once the push or pop has settled: a cancelled swipe never calls this on the screen underneath.
            override func viewDidAppear(_ animated: Bool) {
                super.viewDidAppear(animated)
                guard let stack = navigationController, let gesture = stack.interactivePopGestureRecognizer else { return }
                self.stack = stack
                // A search open on the screen below brings the bar back over this one.
                stack.setNavigationBarHidden(true, animated: false)
                if gesture.delegate !== self {
                    original = (gesture.delegate as? Keeper)?.original ?? gesture.delegate
                    gesture.delegate = self
                }
            }

            override func viewDidDisappear(_ animated: Bool) {
                super.viewDidDisappear(animated)
                if let gesture = stack?.interactivePopGestureRecognizer, gesture.delegate === self { gesture.delegate = original }
            }

            func gestureRecognizerShouldBegin(_ gestureRecognizer: UIGestureRecognizer) -> Bool {
                (stack?.viewControllers.count ?? 0) > 1
            }

            // The system's delegate makes other recognizers wait for the edge pan; without it a transcript's drag takes the swipe.
            func gestureRecognizer(_ gestureRecognizer: UIGestureRecognizer, shouldBeRequiredToFailBy other: UIGestureRecognizer) -> Bool {
                true
            }
        }
    }
#endif
