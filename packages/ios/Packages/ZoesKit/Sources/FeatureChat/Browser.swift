import DesignSystem
import SwiftUI
#if os(iOS)
    import CodeView
    import WebKit
#endif

extension View {
    /// Opens web links in the app's own browser, over this view. `handled` gets each link first and says whether it took it.
    public func inAppBrowser(handled: @escaping (URL) -> Bool) -> some View {
        modifier(InAppBrowser(handled: handled))
    }
}

private struct InAppBrowser: ViewModifier {
    let handled: (URL) -> Bool
    @State private var link: BrowsedLink?

    func body(content: Content) -> some View {
        content
            .environment(\.openURL, OpenURLAction { url in
                if handled(url) { return .handled }
                #if os(iOS)
                    if BrowserLink.opensInApp(url) {
                        link = BrowsedLink(url: url)
                        return .handled
                    }
                #endif
                return .systemAction
            })
            #if os(iOS)
                .fullScreenCover(item: $link) { WebScreen(url: $0.url) }
                // A notification's chat would open out of sight under the page.
                .onOpenURL { _ in link = nil }
            #endif
    }
}

private struct BrowsedLink: Identifiable {
    let id = UUID()
    let url: URL
}

#if os(iOS)
    private struct WebScreen: View {
        let url: URL
        @State private var browser = Browser(keepsCookies: true)
        @Environment(\.dismiss) private var dismiss

        var body: some View {
            BrowserScreen(browser: browser, close: { dismiss() })
                .task { if browser.url == nil { browser.open(url) } }
        }
    }

    struct BrowserPreview {
        let title: String
        let html: String?
        var failed = false
    }

    @MainActor
    struct BrowserScreen: View {
        let browser: Browser
        var preview: BrowserPreview?
        let close: () -> Void
        @State private var source = false

        private var onPreview: Bool { preview != nil && browser.onFile }

        private var title: BrowserTitle {
            if let preview, onPreview { return BrowserTitle(name: preview.title, detail: "HTML preview") }
            guard let url = browser.url else { return BrowserTitle(name: "", detail: "") }
            return .web(url, title: browser.title, loading: browser.loading, secure: browser.secure)
        }

        var body: some View {
            VStack(spacing: 0) {
                bar
                content
                toolbar
            }
            .screenBackground()
            // The web view moves its own page clear of the keyboard.
            .ignoresSafeArea(.keyboard)
        }

        private var bar: some View {
            TopBar {
                CircleButton(.close, label: "Close", action: close)
            } center: {
                VStack(spacing: Space.xxs) {
                    HStack(spacing: Space.xs) {
                        if title.secure {
                            Image(systemName: "lock.fill").font(.system(size: 11, weight: .semibold)).accessibilityLabel("Secure")
                        }
                        Text(title.name).font(.system(size: 16, weight: .semibold)).truncationMode(.middle)
                    }
                    .foregroundStyle(Palette.text.color)
                    Text(title.detail).font(Typography.meta).foregroundStyle(Palette.text2.color)
                }
                .lineLimit(1)
            } trailing: {
                menu
            }
            .overlay(alignment: .bottom) {
                if browser.loading {
                    GeometryReader { bar in
                        Palette.accent.color.frame(width: bar.size.width * browser.progress)
                    }
                    .frame(height: 2)
                    .accessibilityHidden(true)
                }
            }
        }

        private var menu: some View {
            Menu {
                if onPreview {
                    Button { source.toggle() } label: {
                        Label(source ? "Show Preview" : "Show Source", systemImage: source ? "eye" : "chevron.left.forwardslash.chevron.right")
                    }
                    .disabled(preview?.html == nil)
                } else if let url = browser.url {
                    Button { UIApplication.shared.open(url) } label: { Label("Open in External Browser", systemImage: "arrow.up.right.square") }
                    Button {
                        Clipboard.copy(url.absoluteString)
                        Haptics.success()
                    } label: { Label("Copy Link", systemImage: "doc.on.doc") }
                }
            } label: {
                CircleMenuLabel(icon: .more)
            }
            .buttonStyle(.plain)
            .tint(Palette.text.color)
            .accessibilityLabel("More")
        }

        private var content: some View {
            ZStack {
                BrowserWebView(view: browser.view).background(Color.white)
                if let preview, onPreview {
                    if preview.failed {
                        cover { EmptyState("This page can't be read from here", mood: .stuck) }
                    } else if let html = preview.html {
                        if source { CodeTextView(text: html, language: "html", wrap: true).background(Palette.bg.color) }
                    } else {
                        cover { ProgressView() }
                    }
                }
                if let failure = browser.failure {
                    cover { EmptyState("Can't open this page", mood: .stuck, detail: failure, actionTitle: "Try Again") { browser.reload() } }
                }
            }
        }

        private func cover(@ViewBuilder _ content: () -> some View) -> some View {
            content().frame(maxWidth: .infinity, maxHeight: .infinity).background(Palette.bg.color)
        }

        private var toolbar: some View {
            HStack {
                button("chevron.left", "Back", enabled: browser.canGoBack) { browser.back() }
                Spacer()
                button("chevron.right", "Forward", enabled: browser.canGoForward) { browser.view.goForward() }
                Spacer()
                if let url = onPreview ? browser.file : browser.url {
                    ShareLink(item: url, preview: SharePreview(onPreview ? title.name : url.absoluteString)) { glyph("paperplane") }
                        .accessibilityLabel("Share")
                } else {
                    glyph("paperplane").opacity(0.35).accessibilityHidden(true)
                }
                Spacer()
                button("arrow.clockwise", "Reload", enabled: browser.url != nil) { browser.reload() }
            }
            .buttonStyle(.plain)
            .padding(.horizontal, Space.l)
            .padding(.vertical, Space.xs)
        }

        private func button(_ symbol: String, _ label: String, enabled: Bool, action: @escaping () -> Void) -> some View {
            Button(action: action) { glyph(symbol) }
                .opacity(enabled ? 1 : 0.35)
                .disabled(!enabled)
                .accessibilityLabel(label)
        }

        private func glyph(_ symbol: String) -> some View {
            Image(systemName: symbol)
                .font(.system(size: 20, weight: .medium))
                .foregroundStyle(Palette.text.color)
                .frame(width: HitTarget.minimum, height: HitTarget.minimum)
                .contentShape(Rectangle())
        }
    }

    private struct BrowserWebView: UIViewRepresentable {
        let view: WKWebView

        func makeUIView(context: Context) -> WKWebView { view }
        func updateUIView(_ view: WKWebView, context: Context) {}
    }

    @MainActor
    @Observable
    final class Browser: NSObject, WKNavigationDelegate, WKUIDelegate {
        /// Made on first use: SwiftUI builds a `@State` default again, and drops it, each time the parent redraws.
        @ObservationIgnored private(set) lazy var view = makeView()
        private(set) var url: URL?
        private(set) var title = ""
        private(set) var secure = false
        private(set) var loading = false
        private(set) var progress = 0.0
        private(set) var canGoForward = false
        private(set) var failure: String?
        private(set) var file: URL?
        private var hasBack = false
        private var hasPage = false
        @ObservationIgnored private var asked: URL?
        /// From a tapped link or Try Again until the page comes: WebKit reports its redirects, and a load made here, as a script's.
        @ObservationIgnored private var followingTap = false
        @ObservationIgnored private var observations: [NSKeyValueObservation] = []

        private let keepsCookies: Bool

        init(keepsCookies: Bool) {
            self.keepsCookies = keepsCookies
        }

        private func makeView() -> WKWebView {
            let config = WKWebViewConfiguration()
            config.websiteDataStore = keepsCookies ? .default() : .nonPersistent()
            config.allowsInlineMediaPlayback = true
            config.userContentController.addUserScript(
                WKUserScript(source: "if (location.protocol === 'file:') { \(PageScript.viewport) }", injectionTime: .atDocumentStart, forMainFrameOnly: true))
            let view = WKWebView(frame: .zero, configuration: config)
            view.allowsBackForwardNavigationGestures = true
            view.navigationDelegate = self
            view.uiDelegate = self
            observations = [
                observe(view, \.url), observe(view, \.title), observe(view, \.isLoading), observe(view, \.estimatedProgress),
                observe(view, \.canGoBack), observe(view, \.canGoForward), observe(view, \.hasOnlySecureContent),
            ]
            return view
        }

        /// Whether the HTML preview is what shows: also before it has loaded.
        var onFile: Bool { url.map(\.isFileURL) ?? true }

        var canGoBack: Bool { failure == nil ? hasBack : hasPage }

        func open(_ url: URL) {
            asked = url
            self.url = url
            followingTap = true
            view.load(URLRequest(url: url))
        }

        func show(file: URL) {
            if self.file == file {
                if onFile { view.reload() }
                return
            }
            self.file = file
            view.loadFileURL(file, allowingReadAccessTo: file)
        }

        /// A page that never opened left the one before it in place, so back from its error is that page.
        func back() {
            if failure == nil {
                view.goBack()
            } else {
                failure = nil
                sync()
            }
        }

        func reload() {
            if failure != nil, let asked {
                failure = nil
                open(asked)
            } else {
                view.reload()
            }
        }

        private func observe<Value>(_ view: WKWebView, _ path: KeyPath<WKWebView, Value>) -> NSKeyValueObservation {
            view.observe(path) { [weak self] _, _ in
                MainActor.assumeIsolated { self?.sync() }
            }
        }

        private func sync() {
            hasPage = view.backForwardList.currentItem != nil
            hasBack = view.canGoBack
            canGoForward = view.canGoForward
            title = view.title ?? ""
            secure = view.hasOnlySecureContent
            loading = view.isLoading
            progress = view.estimatedProgress
            if failure == nil, let shown = view.url { url = shown }
        }

        private func fail(_ error: any Error) {
            let error = error as NSError
            // Cancelled by the next load, or by this delegate, which WebKit reports as 102.
            guard error.code != NSURLErrorCancelled, (error.domain, error.code) != ("WebKitErrorDomain", 102) else { return }
            failed(error.localizedDescription, at: error.userInfo[NSURLErrorFailingURLErrorKey] as? URL)
        }

        private func failed(_ message: String, at url: URL?) {
            failure = message
            title = ""
            secure = false
            if let url {
                asked = url
                self.url = url
            }
        }

        func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction) async -> WKNavigationActionPolicy {
            guard action.targetFrame?.isMainFrame ?? true, let url = action.request.url else { return .allow }
            let onFile = file != nil && (webView.url?.isFileURL ?? true)
            let tapped = [.linkActivated, .backForward].contains(action.navigationType) || followingTap
            switch BrowserLink.move(to: url, tapped: tapped, onFile: onFile, file: file) {
            case .load:
                if tapped, BrowserLink.isWeb(url) { followingTap = true }
                return .allow
            case .leave:
                await UIApplication.shared.open(url)
                return .cancel
            case .stop: return .cancel
            }
        }

        func webView(_ webView: WKWebView, decidePolicyFor response: WKNavigationResponse) async -> WKNavigationResponsePolicy {
            guard response.isForMainFrame, !response.canShowMIMEType else { return .allow }
            failed("It's a file this browser can't show. Open it in an external browser instead.", at: response.response.url)
            return .cancel
        }

        func webView(_ webView: WKWebView, didStartProvisionalNavigation navigation: WKNavigation!) {
            failure = nil
        }

        func webView(_ webView: WKWebView, didCommit navigation: WKNavigation!) {
            followingTap = false
        }

        func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: any Error) {
            followingTap = false
            fail(error)
        }

        /// iOS ends the page's process when memory runs low, which leaves it blank.
        func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
            webView.reload()
        }

        func webView(
            _ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration, for action: WKNavigationAction, windowFeatures: WKWindowFeatures
        ) -> WKWebView? {
            webView.load(action.request)
            return nil
        }
    }
#endif
