import DesignSystem
import Foundation
import SwiftUI

#if os(iOS)
    import WebKit
#endif

/// The page of a machine's Simulators and emulators, which pocketd serves and the desktop shows in a tab.
struct SimulatorPage: Identifiable {
    let url: URL
    var id: URL { url }
}

/// What the devices page asks of the chat.
enum SimulatorPost: Equatable {
    /// A screenshot saved on the Mac at `path`, with a small JPEG for the tile.
    case shot(path: String, thumbnail: Data?)
    /// A prompt for the agent, such as the setup step's "Ask Claude".
    case ask(String)
    case close

    /// The JSON the page passes to `window.ipc.postMessage`; nil for what the phone doesn't act on.
    init?(_ body: String) {
        guard let data = body.data(using: .utf8), let json = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else { return nil }
        switch json["kind"] as? String {
        case "sim.shot":
            guard let path = json["path"] as? String, !path.isEmpty else { return nil }
            self = .shot(path: path, thumbnail: (json["thumb"] as? String).flatMap(Self.jpeg))
        case "sim.ask":
            guard let text = json["text"] as? String, !text.isEmpty else { return nil }
            self = .ask(text)
        case "sim.close":
            self = .close
        default:
            return nil
        }
    }

    private static func jpeg(_ dataURL: String) -> Data? {
        let prefix = "data:image/jpeg;base64,"
        guard dataURL.hasPrefix(prefix) else { return nil }
        return Data(base64Encoded: String(dataURL.dropFirst(prefix.count)))
    }
}

@MainActor
struct SimulatorScreen: View {
    let page: SimulatorPage
    let post: (SimulatorPost) -> Void
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var colorScheme
    @State private var failure: String?
    @State private var attempt = 0

    var body: some View {
        #if os(iOS)
            SimulatorWebView(url: page.url, post: post) { failure = $0 }
                .id(attempt)
                .ignoresSafeArea(edges: .bottom)
                .overlay {
                    if let failure {
                        VStack(spacing: Space.m) {
                            Text("Couldn't load the devices").font(Typography.headline).foregroundStyle(Palette.text.color)
                            Text(failure).font(Typography.footnote).foregroundStyle(Palette.text2.color).multilineTextAlignment(.center)
                            HStack(spacing: Space.l) {
                                Button("Close") { dismiss() }
                                Button("Try again") {
                                    self.failure = nil
                                    attempt += 1
                                }
                            }
                            .font(Typography.footnote)
                        }
                        .padding(Space.xl)
                    }
                }
                // The page's own bar color, so the status bar's strip reads as part of it.
                .background(colorScheme == .dark ? Color(red: 0.086, green: 0.086, blue: 0.09) : .white)
        #else
            EmptyView()
        #endif
    }
}

extension View {
    func simulator(_ page: Binding<SimulatorPage?>, toast: Binding<Toast?>, post: @escaping (SimulatorPost) -> Void) -> some View {
        #if os(iOS)
            fullScreenCover(item: page) { SimulatorScreen(page: $0, post: post).toast(toast) }
        #else
            sheet(item: page) { SimulatorScreen(page: $0, post: post).toast(toast) }
        #endif
    }
}

#if os(iOS)
    private struct SimulatorWebView: UIViewRepresentable {
        let url: URL
        let post: (SimulatorPost) -> Void
        let failed: (String) -> Void

        /// The desktop's WebView exposes `window.ipc`; WebKit's handler takes its place.
        private static let bridge = "window.ipc = { postMessage: s => window.webkit.messageHandlers.ipc.postMessage(s) };"

        func makeUIView(context: Context) -> WKWebView {
            let config = WKWebViewConfiguration()
            config.userContentController.addUserScript(WKUserScript(source: Self.bridge, injectionTime: .atDocumentStart, forMainFrameOnly: true))
            config.userContentController.add(context.coordinator, name: "ipc")
            let view = WKWebView(frame: .zero, configuration: config)
            view.isOpaque = false
            view.backgroundColor = .clear
            view.scrollView.isScrollEnabled = false
            view.scrollView.contentInsetAdjustmentBehavior = .never
            view.navigationDelegate = context.coordinator
            view.load(URLRequest(url: url))
            return view
        }

        func updateUIView(_ view: WKWebView, context: Context) {
            context.coordinator.post = post
            context.coordinator.failed = failed
        }

        static func dismantleUIView(_ view: WKWebView, coordinator: Coordinator) {
            view.configuration.userContentController.removeScriptMessageHandler(forName: "ipc")
        }

        func makeCoordinator() -> Coordinator { Coordinator(page: url, post: post, failed: failed) }

        @MainActor
        final class Coordinator: NSObject, WKScriptMessageHandler, WKNavigationDelegate {
            let page: URL
            var post: (SimulatorPost) -> Void
            var failed: (String) -> Void

            init(page: URL, post: @escaping (SimulatorPost) -> Void, failed: @escaping (String) -> Void) {
                self.page = page
                self.post = post
                self.failed = failed
            }

            func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: any Error) {
                failed(error.localizedDescription)
            }

            func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: any Error) {
                failed(error.localizedDescription)
            }

            /// Only the page itself speaks: a link it followed elsewhere can't post into the chat.
            func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage) {
                guard message.frameInfo.isMainFrame, let at = message.webView?.url, at.host == page.host, at.port == page.port,
                    at.path.hasPrefix(page.path), let body = message.body as? String, let request = SimulatorPost(body)
                else { return }
                post(request)
            }
        }
    }
#endif
