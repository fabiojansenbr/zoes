import DesignSystem
import SwiftUI
#if os(iOS)
    import UIKit
#endif

/// Search and New session under Home's list: the system's own bottom bar on iOS 26, and one drawn like it before.
@MainActor
struct HomeDock: ViewModifier {
    @Environment(\.showInDetail) private var showInDetail
    @Binding var query: String
    let offline: () -> Bool
    let marks: [Date]
    let start: () -> Void

    func body(content: Content) -> some View {
        #if os(iOS) && compiler(>=6.2)
            if #available(iOS 26, *), showInDetail == nil {
                content
                    .background(SearchCloser(empty: query.isEmpty))
                    .searchable(text: $query, prompt: "Search sessions")
                    .autocorrectionDisabled()
                    .toolbar {
                        DefaultToolbarItem(kind: .search, placement: .bottomBar)
                        ToolbarSpacer(.fixed, placement: .bottomBar)
                        ToolbarItem(placement: .bottomBar) {
                            TimelineView(.explicit(marks)) { _ in
                                Button(action: tapped) {
                                    Label("New session", systemImage: Icon.newSession.systemName).foregroundStyle(Palette.textInverse.color)
                                }
                                .buttonStyle(.glassProminent)
                                .tint(Palette.text.color)
                                .disabled(offline())
                            }
                        }
                    }
            } else {
                drawn(content)
            }
        #else
            drawn(content)
        #endif
    }

    private func tapped() {
        Haptics.tap()
        start()
    }

    private func drawn(_ content: Content) -> some View {
        content.safeAreaInset(edge: .bottom, spacing: 0) {
            HStack(spacing: 10) {
                SearchField("Search sessions", text: $query, floating: true)
                TimelineView(.explicit(marks)) { _ in
                    let offline = offline()
                    Button(action: tapped) {
                        Icon.newSession.image(size: 21).font(.system(size: 19, weight: .medium)).foregroundStyle(Palette.textInverse.color)
                            .frame(width: 50, height: 50)
                            .background(Palette.text.color, in: Circle())
                            .floatingShadow()
                    }
                    .buttonStyle(.pressable)
                    .disabled(offline)
                    .opacity(offline ? 0.35 : 1)
                    .accessibilityLabel("New session")
                }
            }
            .padding(.horizontal, Space.l)
            .padding(.top, Space.m)
            .padding(.bottom, Space.s)
            .background {
                LinearGradient(colors: [Palette.bg.color.opacity(0), Palette.bg.color], startPoint: .top, endPoint: .bottom).ignoresSafeArea().allowsHitTesting(false)
            }
        }
    }
}

#if os(iOS)
    /// Scrolling drops the keyboard but leaves an empty search open, its ✕ in New session's place. Inside the searched view,
    /// as only there can the search be closed.
    @MainActor
    private struct SearchCloser: View {
        let empty: Bool
        @Environment(\.isSearching) private var isSearching
        @Environment(\.dismissSearch) private var dismissSearch

        var body: some View {
            Color.clear.onReceive(NotificationCenter.default.publisher(for: UITextField.textDidEndEditingNotification)) { _ in
                if isSearching, empty { dismissSearch() }
            }
        }
    }
#endif
