import DesignSystem
import Domain
import FeaturePairing
import FeatureSettings
import FeatureSessions
import Stores
import SwiftUI

/// iPad: a sidebar of Macs and their sections, the section's list in the middle, and the chat, diff or file it opens on
/// the right; Settings takes both of those columns. It shares the iPhone's `Navigator`, so a size-class change keeps the place.
@MainActor
struct PadRoot: View {
    let app: AppModel
    @Bindable var navigator: Navigator
    /// Here, as the sidebar is built anew between Settings' two columns and the sections' three.
    @State private var folds = PadSidebar.Folds()

    enum Item: Hashable {
        case allMachines
        case sessions(mac: String, tree: Route? = nil)
        case settings
    }

    var body: some View {
        Group {
            if navigator.tab == .settings { settings } else { sections }
        }
        .onChange(of: navigator.sessionsPath, initial: true) { _, _ in navigator.unstackSettings() }
    }

    private var sidebar: some View {
        PadSidebar(app: app, selection: selection, macId: navigator.macId, folds: $folds)
    }

    private var settings: some View {
        NavigationSplitView {
            sidebar
        } detail: {
            NavigationStack(path: path(.settings)) {
                SettingsView(app: app, pair: pair, isColumn: true).routeDestinations(app: app, navigator: navigator)
            }
        }
        .navigationSplitViewStyle(.balanced)
    }

    private var sections: some View {
        NavigationSplitView {
            sidebar
        } content: {
            ScrollViewReader { list in
                sessionList.onAppear {
                    if let route = navigator.selectedSession, case .chat(_, let id) = route {
                        if navigator.tree?.tree != nil { list.scrollTo(id) } else { list.scrollTo(route) }
                    }
                }
            }
            .navigationSplitViewColumnWidth(min: 320, ideal: 380)
        } detail: {
            NavigationStack(path: path(.sessions)) {
                EmptyState("Pick a session", actionTitle: host?.link == .online ? "New session" : nil) {
                    if let host { navigator.openFromHome(host.newSession(in: navigator.tree), in: app) }
                }
                .frame(maxHeight: .infinity).screenBackground()
                .routeDestinations(app: app, navigator: navigator)
            }
        }
        .navigationSplitViewStyle(.balanced)
    }

    private var sessionList: some View {
        Destination.root(navigator.tab, host: host, app: app, allMachines: navigator.allMachines, tree: navigator.tree, upNext: true, pair: pair,
                         open: { navigator.openFromHome($0, in: app) },
                         leave: navigator.leave)
            .safeAreaInset(edge: .top, spacing: 0) {
                VStack(spacing: 0) {
                    if let host, !navigator.allMachines { ConnectionBanner(host: host).padding(.horizontal, Space.l) }
                    if navigator.tab == .sessions, let text = HeldLinkRow.text(navigator.held, app: app) {
                        HeldLinkRow(text: text, dismiss: navigator.dropHeld)
                    }
                }
            }
            .environment(\.showInDetail, ShowInDetail(owner: navigator) { navigator.openFromHome($0, in: app, inDetail: true) })
            .environment(\.selectedSession, navigator.selectedSession)
    }

    private func path(_ tab: Tab) -> Binding<[Route]> {
        Binding(get: { navigator.path(tab) }, set: { navigator.setPath($0, for: tab) })
    }

    private var host: HostModel? {
        navigator.homeHost(in: app)
    }

    private var selection: Binding<Item?> {
        Binding(
            get: {
                if navigator.tab == .settings { return .settings }
                if navigator.allMachines { return .allMachines }
                return navigator.macId.map { .sessions(mac: $0, tree: navigator.tree) }
            },
            set: { item in
                guard let item else { return }
                switch item {
                case .settings:
                    navigator.tab = .settings
                    navigator.select(place: nil, chats: [])
                case .allMachines:
                    navigator.selectAllMachines()
                    navigator.tab = .sessions
                case .sessions(let mac, let tree):
                    navigator.select(mac: mac)
                    navigator.tab = .sessions
                    navigator.select(place: tree, chats: tree.flatMap { host?.chats(in: $0) } ?? [])
                }
            })
    }

    private func pair() { navigator.pairing = PairingRequest() }
}
