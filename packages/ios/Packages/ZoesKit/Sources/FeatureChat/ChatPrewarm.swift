#if os(iOS)
    import Fixtures
    import Stores
    import SwiftUI
    import UIKit
    import Wire

    /// Lays out a sample chat once, unseen, so the first chat the user opens doesn't pay for SwiftUI's and UIKit's first
    /// use of its rows, fonts and the composer's text view: on the simulator that first push drops from ~560 ms to ~340, for ~320 ms here.
    @MainActor
    public enum ChatPrewarm {
        private static var done = false

        public static var keyWindow: UIWindow? {
            UIApplication.shared.connectedScenes.compactMap { ($0 as? UIWindowScene)?.keyWindow }.first
        }

        public static func run(in window: UIWindow? = keyWindow) {
            guard let window else { return }
            guard !done else { return }
            done = true
            let agentId = "prewarm"
            let items = Sample.chatPerf(items: 12)
            let agent = AgentSummary(
                id: agentId, terminalId: "", title: "", cwd: "/", provider: "claude", model: "", effort: "", access: "edits", status: .idle,
                attached: true, epoch: 1, maxSeq: items.count, createdAt: Sample.now, updatedAt: Sample.now)
            let host = HostModel.offline(
                hello: Sample.hello,
                messages: [
                    .agentList(.init(agents: [agent])),
                    .agentTimeline(.init(agentId: agentId, epoch: 1, items: items, hasOlder: false, maxSeq: items.count)),
                ])
            let controller = UIHostingController(rootView: NavigationStack { ChatView(host: host, agentId: agentId) })
            let view: UIView = controller.view
            view.frame = window.bounds
            view.alpha = 0
            view.isUserInteractionEnabled = false
            view.accessibilityElementsHidden = true
            window.insertSubview(view, at: 0)
            view.layoutIfNeeded()
            Task { @MainActor in
                view.removeFromSuperview()
                _ = controller
            }
        }
    }
#endif
