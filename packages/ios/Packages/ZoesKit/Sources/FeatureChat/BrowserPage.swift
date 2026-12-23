#if os(iOS)
    import Foundation
    import Observation
    import Stores
    import UIKit
    import UIKit.UIGestureRecognizerSubclass
    import WebKit
    import Wire

    /// An agent's private tab on the phone, and the commands it runs on it: the desktop's `Page` control for its WKWebView
    /// (`packages/desktop/crates/web/src/page/control.rs`), with the same scripts and the same answers.
    @MainActor
    @Observable
    final class BrowserPage: NSObject, BrowserDriver {
        @ObservationIgnored let view: WKWebView
        @ObservationIgnored let steer = BrowserSteer()
        /// The address on screen, for the bar.
        private(set) var address: URL?
        /// The user took the page over.
        private(set) var taken = false
        /// An agent command is under way.
        private(set) var acting = false
        /// The viewport the agent asked for, in CSS pixels; nil fills the screen.
        private(set) var viewport: CGSize?
        @ObservationIgnored private var stage = Stage.idle
        @ObservationIgnored private var loading = false
        @ObservationIgnored private var watching: NSKeyValueObservation?

        static let takenMessage = "The user took over the browser. Wait until they hand it back, then take a browser_snapshot."
        static let steppedIn = "The user stepped in and used the page, so this didn't run. Take a browser_snapshot and go on from what it shows."
        static let openLimit: Duration = .seconds(15)

        /// How far the page the agent last asked for has got. Until it commits, the one it replaces is still on screen.
        enum Stage { case idle, asked, jumping, begun, committed, failed(String?) }

        /// The desktop's WebView exposes `window.ipc`; WebKit's handler takes its place.
        private static let bridge = "window.ipc = { postMessage: s => window.webkit.messageHandlers.ipc.postMessage(s) };"

        override init() {
            let config = WKWebViewConfiguration()
            // A private tab: nothing the agent's page stores outlives it, and it sees none of the user's sign-ins.
            config.websiteDataStore = .nonPersistent()
            config.allowsInlineMediaPlayback = true
            let scripts = config.userContentController
            for source in [Self.bridge, BrowserScripts.console, BrowserScripts.heard] {
                scripts.addUserScript(WKUserScript(source: source, injectionTime: .atDocumentStart, forMainFrameOnly: true))
            }
            view = WKWebView(frame: .zero, configuration: config)
            super.init()
            scripts.add(WeakMessages(self), name: "ipc")
            view.navigationDelegate = self
            view.uiDelegate = self
            view.allowsBackForwardNavigationGestures = false
            let touches = TouchWatcher { [weak self] in self?.touched() }
            view.addGestureRecognizer(touches)
            watching = view.observe(\.url, options: [.new]) { [weak self] view, _ in
                MainActor.assumeIsolated {
                    self?.address = view.url
                    // A jump within the page commits nothing; the address changing is all it says.
                    if case .jumping = self?.stage { self?.stage = .committed }
                }
            }
        }

        /// The user touched the page, as the app itself saw it.
        private func touched() {
            steer.touch()
        }

        func takeOver() {
            steer.take(true)
            taken = steer.taken
        }

        func handBack() {
            steer.take(false)
            taken = steer.taken
        }

        /// The tab closed: the agent's next command finds no page.
        func stop() {
            steer.stop()
            taken = false
            view.stopLoading()
            view.configuration.userContentController.removeScriptMessageHandler(forName: "ipc")
        }

        // MARK: Commands

        func run(_ tool: String, _ args: JSONValue) async -> Result<JSONValue, BrowserRefusal> {
            acting = true
            defer { acting = false }
            do {
                return .success(try await command(tool, args))
            } catch let refusal as BrowserRefusal {
                return .failure(refusal)
            } catch {
                return .failure(BrowserRefusal("Browser request canceled"))
            }
        }

        private func command(_ tool: String, _ args: JSONValue) async throws -> JSONValue {
            if steer.taken { throw BrowserRefusal(Self.takenMessage) }
            if tool == "browser_open" {
                guard let url = args["url"]?.string.flatMap(BrowserAddress.page) else { throw BrowserRefusal("Only HTTP(S) without credentials is supported") }
                if !steer.active {
                    steer.start()
                } else if steer.unseen {
                    throw BrowserRefusal(Self.steppedIn)
                }
                steer.open(url)
                navigate(url)
                return try await waitForPage()
            }
            try checkControl()
            if ["browser_act", "browser_resize"].contains(tool), steer.unseen { throw BrowserRefusal(Self.steppedIn) }
            switch tool {
            case "browser_resize":
                removePointer()
                if let width = args["width"]?.number, let height = args["height"]?.number {
                    viewport = CGSize(width: width, height: height)
                } else {
                    viewport = nil
                }
                // Let the screen lay the page out at its new size before it answers.
                try await Task.sleep(for: .milliseconds(150))
                return try await evaluate("({resized:true,width:innerWidth,height:innerHeight})")
            case "browser_console":
                return try await evaluate("({messages: window.__zoesBrowserConsole || []})")
            case "browser_snapshot":
                try await waitForUser()
                let (acts, steppedIn) = (steer.acts, steer.unseen)
                var value = try await step(args, commit: false)
                steer.see(acts)
                if steppedIn { value = value.setting("userActed", .bool(true)) }
                if let why = steer.blocked() { value = value.setting("blocked", .string(why)) }
                return value
            case "browser_act":
                let (acts, moves) = (steer.acts, steer.moves)
                steer.stepped()
                var value = try await step(args, commit: false)
                if let ms = value["moveMs"]?.number, (1...250).contains(ms) {
                    // A hidden or released tab must never run an action that was still under way.
                    try await Task.sleep(for: .milliseconds(Int(ms)))
                    try checkControl()
                    try stillMine(acts)
                    steer.stepped()
                    value = try await step(args, commit: true)
                }
                if let action = args["action"]?.string, action == "click" || action == "press" {
                    return await aftermath(moves, .string(action))
                }
                return value
            case "browser_screenshot":
                return try await screenshot()
            default:
                throw BrowserRefusal("Unknown browser command")
            }
        }

        private func checkControl() throws {
            if steer.taken { throw BrowserRefusal(Self.takenMessage) }
            guard steer.active else { throw BrowserRefusal("Use browser_open first") }
            if loading || view.url.flatMap(BrowserAddress.origin) == nil { throw BrowserRefusal("The requested page isn't ready") }
        }

        private func stillMine(_ acts: UInt64) throws {
            if steer.acts != acts { throw BrowserRefusal(Self.steppedIn) }
        }

        /// The agent looks at the page only once the user leaves it alone.
        private func waitForUser() async throws {
            let from = ContinuousClock.now
            while steer.userBusy {
                if .now - from > BrowserSteer.idle * 5 {
                    throw BrowserRefusal("The user is still using the page. Take another browser_snapshot in a moment.")
                }
                try await Task.sleep(for: .milliseconds(50))
                try checkControl()
            }
        }

        /// What a press or key led to: the tab on its way elsewhere, or kept from going.
        private func aftermath(_ moves: UInt64, _ action: JSONValue) async -> JSONValue {
            let from = ContinuousClock.now
            while steer.moves == moves, !steer.wasBlocked, .now - from < .milliseconds(60) {
                try? await Task.sleep(for: .milliseconds(5))
            }
            var value = JSONValue.object(["performed": action])
            if let why = steer.blocked() {
                value = value.setting("blocked", .string(why))
            } else if steer.moves != moves {
                value = value.setting("navigating", .bool(true))
            }
            return value
        }

        private func navigate(_ url: URL) {
            let from = view.url
            stage = from.map { Self.jumpsWithin($0, url) } == true ? .jumping : .asked
            view.load(URLRequest(url: url))
        }

        /// Whether going from `from` to `to` only jumps within the page. Asked for the fragment it is already at,
        /// WebKit loads the page again.
        static func jumpsWithin(_ from: URL, _ to: URL) -> Bool {
            guard to.fragment != nil, from != to, var a = URLComponents(url: from, resolvingAgainstBaseURL: false),
                var b = URLComponents(url: to, resolvingAgainstBaseURL: false)
            else { return false }
            a.fragment = nil
            b.fragment = nil
            return a == b
        }

        private func waitForPage() async throws -> JSONValue {
            let acts = steer.acts
            let asked = ContinuousClock.now
            while .now - asked < Self.openLimit {
                try await Task.sleep(for: .milliseconds(60))
                guard steer.active else { throw BrowserRefusal("Browser control ended") }
                try stillMine(acts)
                switch stage {
                case .failed(let why):
                    throw BrowserRefusal(
                        steer.blocked() ?? why ?? "The page didn't open. The server may be down, or have sent a download or nothing to show.")
                case .committed where !loading:
                    if !steer.taken, let url = view.url, BrowserAddress.origin(url) != nil {
                        return .object(["opened": .bool(true), "url": .string(url.absoluteString)])
                    }
                default:
                    break
                }
            }
            throw BrowserRefusal("Page not ready. Check the tab or try browser_snapshot.")
        }

        private func removePointer() {
            view.evaluateJavaScript(
                "(() => { const key = Symbol.for('zoes.browser.pointer'); window[key]?.host?.remove(); delete window[key]; })()", in: nil,
                in: .page)
        }

        /// A step of control.js: a snapshot without an action, else the action, or the pointer's move toward it.
        private func step(_ args: JSONValue, commit: Bool) async throws -> JSONValue {
            let json = String(decoding: try WireCoding.encoder().encode(args), as: UTF8.self)
            let reduced = UIAccessibility.isReduceMotionEnabled
            return try await evaluate("(\(BrowserScripts.control))(\(json), true, (\(BrowserScripts.pointer)), \(commit), \(reduced))")
        }

        /// Runs `expression` in the page and reads back the object it gives.
        private func evaluate(_ expression: String) async throws -> JSONValue {
            try checkControl()
            let script = "JSON.stringify((\(expression)) ?? null)"
            let result: String? = await withCheckedContinuation { done in
                view.evaluateJavaScript(script, in: nil, in: .page) { done.resume(returning: (try? $0.get()) as? String) }
            }
            try Task.checkCancellation()
            try checkControl()
            guard let text = result, text.utf8.count <= 180_000,
                let value = try? JSONDecoder().decode(JSONValue.self, from: Data(text.utf8))
            else { throw BrowserRefusal("Cannot inspect this page") }
            if let message = value["error"]?.string { throw BrowserRefusal(String(message.prefix(250))) }
            guard case .object = value, text.utf8.count <= 120_000 else { throw BrowserRefusal("Cannot inspect this page") }
            return value
        }

        /// The viewport as the agent sees it, one image pixel to a CSS pixel: a PNG, or a JPEG when a PNG wouldn't fit
        /// in one answer.
        private func screenshot() async throws -> JSONValue {
            let size = viewport ?? view.bounds.size
            let shot: (data: Data, format: String)? = await withCheckedContinuation { done in
                view.takeSnapshot(with: WKSnapshotConfiguration()) { image, _ in
                    done.resume(returning: image.flatMap { Self.encode($0, size: size) })
                }
            }
            try checkControl()
            guard let shot else { throw BrowserRefusal("WebKit could not capture the viewport, or the image is too large to send") }
            return .object(["image": .string(shot.data.base64EncodedString()), "format": .string(shot.format)])
        }

        /// `image` drawn at `size`: a PNG, or a JPEG when the PNG is too big for one answer.
        private static func encode(_ image: UIImage, size: CGSize) -> (data: Data, format: String)? {
            let format = UIGraphicsImageRendererFormat()
            format.scale = 1
            let renderer = UIGraphicsImageRenderer(size: size, format: format)
            let rect = CGRect(origin: .zero, size: size)
            let png = renderer.pngData { _ in image.draw(in: rect) }
            if png.count <= 600_000 { return (png, "png") }
            let jpeg = renderer.jpegData(withCompressionQuality: 0.75) { _ in image.draw(in: rect) }
            return jpeg.count <= 600_000 ? (jpeg, "jpeg") : nil
        }

        fileprivate func heard(_ message: WKScriptMessage) {
            guard message.frameInfo.isMainFrame, message.body as? String == "heard" else { return }
            steer.heard()
        }
    }

    extension BrowserPage: WKNavigationDelegate, WKUIDelegate {
        func webView(
            _ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
            decisionHandler: @escaping @MainActor @Sendable (WKNavigationActionPolicy) -> Void
        ) {
            guard let url = action.request.url else { return decisionHandler(.cancel) }
            if ["about:blank", "about:srcdoc"].contains(url.absoluteString) { return decisionHandler(.allow) }
            let frame = action.targetFrame.map { !$0.isMainFrame } ?? false
            guard steer.allows(url, frame: frame) else {
                if !frame, case .asked = stage { stage = .failed(nil) }
                return decisionHandler(.cancel)
            }
            decisionHandler(.allow)
        }

        func webView(
            _ webView: WKWebView, decidePolicyFor response: WKNavigationResponse,
            decisionHandler: @escaping @MainActor @Sendable (WKNavigationResponsePolicy) -> Void
        ) {
            // Never a download: the tab only shows pages.
            guard response.canShowMIMEType || !response.isForMainFrame else {
                if case .begun = stage { stage = .failed(nil) }
                return decisionHandler(.cancel)
            }
            decisionHandler(.allow)
        }

        func webView(_ webView: WKWebView, didStartProvisionalNavigation navigation: WKNavigation!) {
            if case .asked = stage { stage = .begun }
        }

        func webView(_ webView: WKWebView, didCommit navigation: WKNavigation!) {
            loading = true
            if let url = webView.url { steer.arrive(url) }
            switch stage {
            case .asked, .jumping, .begun: stage = .committed
            default: break
            }
        }

        func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
            loading = false
        }

        func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: any Error) {
            steer.stay()
            loading = false
            // A navigation dropped for a newer one isn't the page failing.
            if (error as NSError).code == NSURLErrorCancelled { return }
            if case .begun = stage { stage = .failed(nil) }
        }

        func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: any Error) {
            loading = false
        }

        func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
            loading = false
            webView.reload()
        }

        /// A window the page asks for opens in this tab, as on the desktop.
        func webView(
            _ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration, for action: WKNavigationAction,
            windowFeatures: WKWindowFeatures
        ) -> WKWebView? {
            if let url = action.request.url, steer.active, steer.allows(url) { webView.load(URLRequest(url: url)) }
            return nil
        }
    }

    /// WebKit holds its message handlers strongly; this holds the page weakly so closing the tab frees it.
    @MainActor
    private final class WeakMessages: NSObject, WKScriptMessageHandler {
        weak var page: BrowserPage?
        init(_ page: BrowserPage) { self.page = page }

        func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage) {
            page?.heard(message)
        }
    }

    /// Sees each touch on the page without taking it: a touch the app sees is the user's, which no page can fake.
    @MainActor
    private final class TouchWatcher: UIGestureRecognizer, UIGestureRecognizerDelegate {
        let touched: @MainActor () -> Void

        init(_ touched: @escaping @MainActor () -> Void) {
            self.touched = touched
            super.init(target: nil, action: nil)
            cancelsTouchesInView = false
            delaysTouchesBegan = false
            delaysTouchesEnded = false
            delegate = self
        }

        override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent) {
            touched()
            state = .failed
        }

        func gestureRecognizer(_ g: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool { true }
    }

    extension JSONValue {
        var number: Double? {
            if case .number(let n) = self { n } else { nil }
        }

        func setting(_ key: String, _ value: JSONValue) -> JSONValue {
            guard case .object(var object) = self else { return self }
            object[key] = value
            return .object(object)
        }
    }
#endif
