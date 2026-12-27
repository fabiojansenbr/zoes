import DesignSystem
import Domain
import FeatureSessions
import Stores
import SwiftUI

/// One stack: Settings is pushed from Home, and git, GitHub, files and terminals live in a worktree's screens, as each needs a tree.
@MainActor
struct PhoneRoot: View {
    let app: AppModel
    let navigator: Navigator

    var body: some View {
        let _ = BodyCount.hit("PhoneRoot")
        PhoneSection(app: app, navigator: navigator)
            .onChange(of: navigator.tab, initial: true) { _, _ in navigator.stackSettings() }
    }
}

/// Takes no closures, so a redraw of `PhoneRoot` finds it unchanged and leaves the stack's screens alone.
@MainActor
private struct PhoneSection: View {
    let app: AppModel
    let navigator: Navigator

    var body: some View {
        let _ = BodyCount.hit("PhoneSection")
        NavigationStack(path: Binding(get: { navigator.sessionsPath }, set: { navigator.setPath($0, for: .sessions) })) {
            PhoneHome(app: app, navigator: navigator)
                .macSwitcher(app: app, navigator: navigator)
                .routeDestinations(app: app, navigator: navigator, banner: true)
        }
        .safeAreaInset(edge: .top, spacing: 0) { PhoneHeldLink(app: app, navigator: navigator) }
    }
}

@MainActor
private struct PhoneHome: View {
    let app: AppModel
    let navigator: Navigator

    var body: some View {
        let host = navigator.homeHost(in: app)
        Destination.root(
            .sessions, host: host, app: app, allMachines: navigator.allMachines, pair: { navigator.pairing = PairingRequest() },
            open: { navigator.openFromHome($0, in: app) },
            leave: navigator.leave)
            .safeAreaInset(edge: .top, spacing: 0) {
                if host?.reachability(at: .now).isFinal != false { HomeBar(host: host) { navigator.push(.settings) } }
            }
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
    func homeHost(in app: AppModel) -> HostModel? {
        let selected = macId.flatMap { id in app.hosts.first { $0.id == id } }
        guard allMachines, selected?.link != .online else { return selected }
        return app.hosts.first { $0.link == .online } ?? app.sessionHosts.first ?? selected
    }

    func openFromHome(_ route: Route, in app: AppModel, inDetail: Bool = false) {
        if allMachines, let mac = route.mac, let target = app.host(mac: mac) {
            select(mac: target.id, allMachines: true)
        }
        if inDetail { setPath([route], for: .sessions) } else { push(route) }
    }
}
