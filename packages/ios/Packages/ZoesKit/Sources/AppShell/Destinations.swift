import DesignSystem
import Domain
import FeatureChat
import FeatureFiles
import FeatureGit
import FeatureGitHub
import FeaturePairing
import FeatureSessions
import FeatureSettings
import Stores
import SwiftUI

/// The one place a `Route` meets the feature view that shows it. Features navigate with `NavigationLink(value: Route…)`
/// and never import each other; when a feature's entry view changes, only this file follows.
@MainActor
struct Destination: View {
    let route: Route
    let app: AppModel
    let pair: @MainActor () -> Void
    let open: @MainActor (Route) -> Void
    let leave: @MainActor (String) -> Void
    /// Shows the reconnecting banner under the bar; the iPad's column shows its own.
    var banner = false

    var body: some View {
        switch route {
        case .pairing:
            PairingView(app: app)
        case .settings:
            SettingsView(app: app, pair: pair)
        default:
            if let mac = route.mac, let host = app.host(mac: mac) {
                // A Mac dialed again is a new host, so the screen's stores bind to it afresh.
                Self.screen(route, host, open: open, leave: leave)
                    .id(ObjectIdentifier(host))
                    .safeAreaInset(edge: .top, spacing: 0) {
                        VStack(spacing: 0) {
                            if banner { ConnectionBanner(host: host).padding(.horizontal, Space.l) }
                            EndedStrip(app: app, host: host)
                        }
                    }
            } else {
                EmptyState("This machine isn’t paired", mood: .stuck, detail: "Pair it again from Settings.").fullScreen()
            }
        }
    }

    @ViewBuilder
    static func screen(
        _ route: Route, _ host: HostModel, open: @escaping @MainActor (Route) -> Void, leave: @escaping @MainActor (String) -> Void
    ) -> some View {
        switch route {
        case .sessions, .project, .worktree, .local, .newSession, .automations:
            SessionsView(host: host, route: route, open: open, leave: leave)
        case .chat(_, let agentId):
            ChatView(host: host, agentId: agentId, open: open)
        case .subAgent(_, let agentId, let callId):
            SubAgentView(host: host, agentId: agentId, callId: callId, open: open)
        case .changes, .diff, .turn, .history, .commit, .branches:
            GitView(host: host, route: route, open: open)
        case .pullRequest, .pullRequests, .reviewThreads:
            GitHubView(host: host, route: route, open: open, leave: leave)
        case .files, .file:
            FilesView(host: host, route: route, open: open)
        case .pairing, .settings:
            EmptyView()
        }
    }

    /// The root of a section for a Mac, its sessions narrowed to `tree` if given; a Mac whose link ended shows why instead.
    /// With `upNext`, a Mac's sessions leave out its projects, as the iPad's sidebar holds them.
    @ViewBuilder
    static func root(
        _ tab: Tab, host: HostModel?, app: AppModel, tree: Route? = nil, upNext: Bool = false, pair: @escaping @MainActor () -> Void,
        open: @escaping @MainActor (Route) -> Void, leave: @escaping @MainActor (String) -> Void
    ) -> some View {
        switch tab {
        case .settings:
            SettingsView(app: app, pair: pair)
        case .sessions:
            if let host {
                if host.reachability(at: .now).isFinal {
                    EndedView(app: app, host: host)
                } else if upNext && tree == nil {
                    UpNextList(host: host, open: open)
                } else {
                    SessionsView(host: host, route: tree ?? .sessions(mac: host.mac), open: open, leave: leave)
                }
            } else {
                EmptyState("No machine selected", mood: .waiting).fullScreen()
            }
        }
    }
}

extension View {
    /// Every `Route` a stack can push.
    func routeDestinations(app: AppModel, navigator: Navigator, banner: Bool = false) -> some View {
        // The iPad swaps the route in place: without the id, the next chat keeps the last one's store.
        navigationDestination(for: Route.self) { RouteDestination(route: $0, app: app, navigator: navigator, banner: banner).id($0) }
    }
}

/// A `Destination` with no closure props, so the stack building it again leaves a screen already pushed unchanged.
@MainActor
private struct RouteDestination: View {
    let route: Route
    let app: AppModel
    let navigator: Navigator
    let banner: Bool

    var body: some View {
        Destination(
            route: route, app: app, pair: { navigator.pairing = PairingRequest() }, open: navigator.push, leave: navigator.leave,
            banner: banner)
    }
}

extension EmptyState {
    fileprivate func fullScreen() -> some View {
        frame(maxHeight: .infinity).screenBackground()
    }
}
