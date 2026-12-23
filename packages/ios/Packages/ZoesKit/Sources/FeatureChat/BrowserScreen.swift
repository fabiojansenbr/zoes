import DesignSystem
import Stores
import SwiftUI

#if os(iOS)
    import WebKit
#endif

extension View {
    /// The page the chat's agent opened on this phone, in a sheet over the chat that leaves the chat usable below it.
    func agentBrowser(_ browser: BrowserStore, agentId: String) -> some View {
        #if os(iOS)
            // Closing goes through the screen leaving, so a tab the agent stopped and another it opened are never mixed up.
            sheet(item: Binding(get: { browser.tab(agentId) }, set: { _ in })) { tab in
                BrowserScreen(tab: tab, browser: browser)
            }
        #else
            self
        #endif
    }
}

#if os(iOS)
    /// The agent's private tab: the page, who has it, and a way to take it over or close it.
    @MainActor
    struct BrowserScreen: View {
        let tab: BrowserTab
        let browser: BrowserStore
        /// Made once the screen is up: the sheet's content is built again on every change to the chat.
        @State private var page: BrowserPage?
        @State private var detent = PresentationDetent.large
        @Environment(\.dismiss) private var dismiss

        var body: some View {
            Group {
                if let page { content(page) } else { Palette.bg.color }
            }
            .presentationDetents([.medium, .large], selection: $detent)
            .presentationBackgroundInteraction(.enabled(upThrough: .medium))
            .presentationDragIndicator(.visible)
            .onAppear {
                guard page == nil else { return }
                let made = BrowserPage()
                page = made
                browser.attach(made, to: tab)
            }
            .onDisappear {
                page?.stop()
                browser.close(tab)
            }
        }

        private func content(_ page: BrowserPage) -> some View {
            VStack(spacing: 0) {
                bar(page)
                GeometryReader { space in
                    let viewport = page.viewport
                    let scale = viewport.map { min(space.size.width / $0.width, space.size.height / $0.height, 1) } ?? 1
                    BrowserWebView(view: page.view)
                        .frame(width: viewport?.width ?? space.size.width, height: viewport?.height ?? space.size.height)
                        .scaleEffect(scale, anchor: .top)
                        .frame(width: space.size.width, height: space.size.height, alignment: .top)
                        .clipped()
                }
                .overlay {
                    // The agent's glow, while it works the page.
                    RoundedRectangle(cornerRadius: 10)
                        .strokeBorder(Palette.accent.color, lineWidth: 3)
                        .opacity(page.acting && !page.taken ? 0.9 : 0)
                        .animation(.easeOut(duration: 0.2), value: page.acting)
                        .allowsHitTesting(false)
                }
            }
            .background(Palette.bg.color)
        }

        private func bar(_ page: BrowserPage) -> some View {
            HStack(spacing: Space.s) {
                Icon.webFetch.image(size: 14).foregroundStyle(Palette.text2.color)
                VStack(alignment: .leading, spacing: 0) {
                    Text(page.address?.host() ?? tab.url.host() ?? "")
                        .font(Typography.rowTitle).foregroundStyle(Palette.text.color).lineLimit(1)
                    Text(page.taken ? "You have the page" : "The agent is using this page")
                        .font(Typography.meta).foregroundStyle(Palette.text2.color).lineLimit(1)
                }
                Spacer(minLength: Space.s)
                Button(page.taken ? "Hand back" : "Take over") {
                    if page.taken { page.handBack() } else { page.takeOver() }
                }
                .font(Typography.footnote)
                .buttonStyle(.bordered)
                CircleButton(.close, label: "Close the browser", ghost: true) { dismiss() }
            }
            .padding(.horizontal, Space.l)
            .padding(.vertical, Space.s)
        }
    }

    /// The tab's web view, which the page made and keeps; SwiftUI only places it.
    private struct BrowserWebView: UIViewRepresentable {
        let view: WKWebView

        func makeUIView(context: Context) -> WKWebView { view }
        func updateUIView(_ view: WKWebView, context: Context) {}
    }
#endif
