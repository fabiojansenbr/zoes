import DesignSystem
import Domain
import Stores
import SwiftUI

/// Git, GitHub, files and terminals live in a worktree's screens or the Mac menu: each needs a tree, and a tab would repeat the sessions tree as a picker.
@MainActor
struct PhoneRoot: View {
    let app: AppModel
    @Bindable var navigator: Navigator
    @State private var typing = false

    var body: some View {
        // Only the shown tab is built, so a hidden one's screens get onDisappear and stop streaming; its path stays in `navigator`.
        section(navigator.tab).id(navigator.tab)
            // An inset, not a sibling: hiding the bar then leaves the stack's frame alone, which UIKit grows only after a push ends.
            .safeAreaInset(edge: .bottom, spacing: 0) {
                if !hidesTabBar {
                    TabBar(Self.items(upNext: host?.sessions.upNext.count ?? 0), selected: navigator.tab.title) { id in
                        Haptics.tap()
                        navigator.tab = Self.tab(id)
                    }
                }
            }
        #if os(iOS)
            .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillShowNotification)) { _ in typing = true }
            .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillHideNotification)) { _ in typing = false }
        #endif
    }

    private var hidesTabBar: Bool {
        typing || Self.hidesTabBar(navigator.path(navigator.tab).last)
    }

    /// A session takes the screen, as the composer sits where the tab bar would; a pull request's merge bar sits there too.
    nonisolated static func hidesTabBar(_ route: Route?) -> Bool {
        switch route {
        case .chat, .subAgent, .pullRequest, .reviewThreads: true
        default: false
        }
    }

    nonisolated static func items(upNext: Int) -> [TabItem] {
        [TabItem(Tab.sessions.title, icon: .sessions, badge: upNext), TabItem(Tab.settings.title, icon: .gear)]
    }

    /// An item's id is its title.
    nonisolated static func tab(_ id: String) -> Tab {
        Tab.allCases.first { $0.title == id } ?? .sessions
    }

    private var host: HostModel? {
        navigator.macId.flatMap { id in app.hosts.first { $0.id == id } }
    }

    private func section(_ tab: Tab) -> some View {
        NavigationStack(path: Binding(get: { navigator.path(tab) }, set: { navigator.setPath($0, for: tab) })) {
            Destination.root(tab, host: host, app: app, pair: pair, open: navigator.push, leave: navigator.leave)
                .macSwitcher(app: app, navigator: navigator, shown: tab != .settings)
                .routeDestinations(app: app, navigator: navigator, banner: tab != .settings, pair: pair)
        }
        .safeAreaInset(edge: .top, spacing: 0) {
            if tab == .sessions, let text = HeldLinkRow.text(navigator.held, app: app) {
                HeldLinkRow(text: text, dismiss: navigator.dropHeld)
            }
        }
    }

    private func pair() { navigator.pairing = PairingRequest() }
}

extension Tab {
    var title: String {
        switch self {
        case .sessions: "Sessions"
        case .terminals: "Terminals"
        case .settings: "Settings"
        }
    }
}
