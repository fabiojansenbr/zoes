import DesignSystem
import Domain
import Stores
import SwiftUI

/// Git, GitHub, files and terminals live in a worktree's screens or the Mac menu: each needs a tree, and a tab would repeat the sessions tree as a picker.
@MainActor
struct PhoneRoot: View {
    let app: AppModel
    let navigator: Navigator
    @State private var typing = false

    var body: some View {
        let _ = BodyCount.hit("PhoneRoot")
        // Only the shown tab is built, so a hidden one's screens get onDisappear and stop streaming; its path stays in `navigator`.
        let bar = !typing && Self.showsTabBar(navigator.path(navigator.tab))
        PhoneSection(app: app, navigator: navigator, tab: navigator.tab).id(navigator.tab)
            // Lists scroll on under the glass bar and stop clear of it. The margin reaches every screen's scroll view, pushed
            // ones too; the safe-area inset it replaces left lists' ends under the bar.
            .contentMargins(.bottom, bar ? TabBar.height : 0, for: .scrollContent)
            // An overlay, not a sibling: hiding the bar then leaves the stack's frame alone, which UIKit grows only after a push ends.
            .overlay(alignment: .bottom) {
                if bar { PhoneTabBar(app: app, navigator: navigator) }
            }
        #if os(iOS)
            .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillShowNotification)) { _ in typing = true }
            .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillHideNotification)) { _ in typing = false }
        #endif
    }

    /// Only a tab's root: a pushed screen may keep its own bar where the tab bar would float, as a chat's composer does.
    nonisolated static func showsTabBar(_ path: [Route]) -> Bool { path.isEmpty }

    nonisolated static func items(upNext: Int) -> [TabItem] {
        [TabItem(Tab.sessions.title, icon: .sessions, badge: upNext), TabItem(Tab.settings.title, icon: .gear)]
    }

    /// An item's id is its title.
    nonisolated static func tab(_ id: String) -> Tab {
        Tab.allCases.first { $0.title == id } ?? .sessions
    }
}

/// Reads the Up next count here, so a status change redraws the bar alone.
@MainActor
private struct PhoneTabBar: View {
    let app: AppModel
    let navigator: Navigator

    var body: some View {
        TabBar(PhoneRoot.items(upNext: navigator.host(in: app)?.sessions.upNext.count ?? 0), selected: navigator.tab.title) { id in
            Haptics.tap()
            navigator.tab = PhoneRoot.tab(id)
        }
    }
}

/// Takes no closures, so a redraw of `PhoneRoot` finds it unchanged and leaves the stack's screens alone.
@MainActor
private struct PhoneSection: View {
    let app: AppModel
    let navigator: Navigator
    let tab: Tab

    var body: some View {
        let _ = BodyCount.hit("PhoneSection")
        NavigationStack(path: Binding(get: { navigator.path(tab) }, set: { navigator.setPath($0, for: tab) })) {
            PhoneHome(app: app, navigator: navigator, tab: tab)
                .macSwitcher(app: app, navigator: navigator, shown: tab != .settings)
                .routeDestinations(app: app, navigator: navigator, banner: tab != .settings)
        }
        .safeAreaInset(edge: .top, spacing: 0) {
            if tab == .sessions { PhoneHeldLink(app: app, navigator: navigator) }
        }
    }
}

@MainActor
private struct PhoneHome: View {
    let app: AppModel
    let navigator: Navigator
    let tab: Tab

    var body: some View {
        Destination.root(
            tab, host: navigator.host(in: app), app: app, pair: { navigator.pairing = PairingRequest() }, open: navigator.push,
            leave: navigator.leave)
    }
}

@MainActor
private struct PhoneHeldLink: View {
    let app: AppModel
    let navigator: Navigator

    var body: some View {
        if let text = HeldLinkRow.text(navigator.held, app: app) {
            HeldLinkRow(text: text, dismiss: navigator.dropHeld)
        }
    }
}

extension Navigator {
    /// The selected Mac.
    func host(in app: AppModel) -> HostModel? {
        macId.flatMap { id in app.hosts.first { $0.id == id } }
    }
}

extension Tab {
    var title: String {
        switch self {
        case .sessions: "Sessions"
        case .settings: "Settings"
        }
    }
}
