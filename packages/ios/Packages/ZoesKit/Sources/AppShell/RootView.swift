import DesignSystem
import Domain
import FeatureChat
import FeaturePairing
import FeatureSettings
import FileIcons
import Stores
import SwiftUI

/// The app's root: pairing until a Mac is paired, then tabs on iPhone and a split view on iPad. It opens deep links,
/// restores where the user was, keeps only the chats on a stack, and tells each Mac when the app goes to the background.
@MainActor
public struct RootView: View {
    public enum Layout: Sendable {
        case phone
        case pad
    }

    let app: AppModel
    let layout: Layout?
    @State private var navigator: Navigator
    @State private var restored = false
    @SceneStorage("navigation") private var savedNavigation: Data?
    @AppStorage(Appearance.key) private var appearance = Appearance.system
    @Environment(\.scenePhase) private var scenePhase
    #if os(iOS)
        @Environment(\.horizontalSizeClass) private var sizeClass
    #endif

    /// `layout` forces one layout, as the gallery does; nil follows the size class.
    public init(app: AppModel, layout: Layout? = nil, navigator: Navigator = Navigator()) {
        self.app = app
        self.layout = layout
        _navigator = State(initialValue: navigator)
    }

    public var body: some View {
        Group {
            if app.needsPairing {
                firstPairing
            } else if resolvedLayout == .pad {
                PadRoot(app: app, navigator: navigator)
            } else {
                PhoneRoot(app: app, navigator: navigator)
            }
        }
        .preferredColorScheme(appearance.colorScheme)
        .tint(Palette.accent.color)
        .task { await Task.detached(priority: .utility) { MaterialIcons.preload() }.value }
        #if os(iOS)
            // A second after the sessions show, unless a chat is already open: the first push then costs ~40% less.
            .task(id: app.needsPairing) {
                guard !app.needsPairing, (try? await Task.sleep(for: .seconds(1))) != nil, navigator.chats.isEmpty else { return }
                ChatPrewarm.run()
            }
        #endif
        .sheet(item: pairingSheet) { request in
            PairingView(app: app, link: request.link, knownHost: request.knownHost, onPaired: { navigator.pairing = nil })
        }
        .sheet(isPresented: Binding(get: { navigator.sheet != nil }, set: { if !$0 { navigator.sheet = nil } })) {
            // New Session brings its own stack.
            if let route = navigator.sheet {
                Destination(route: route, app: app, pair: { navigator.pairing = PairingRequest() }, open: navigator.push, leave: navigator.leave)
            }
        }
        .onOpenURL { url in
            guard let link = DeepLink.parse(url) else { return }
            navigator.open(link, macs: macs)
        }
        .onChange(of: macs, initial: true) { _, macs in settle(macs) }
        .onChange(of: app.awaitsCloud) { _, _ in settle(macs) }
        .onChange(of: selected?.agentsListed) { _, _ in dropClosedChats() }
        .onChange(of: navigator.chats) { _, chats in
            for host in app.hosts { host.keepChats(host.id == navigator.macId ? chats : []) }
        }
        .onChange(of: app.lastPaired) { _, id in
            if let id { navigator.select(mac: id) }
        }
        .onChange(of: navigator.saved) { _, _ in
            if restored { savedNavigation = navigator.encoded() }
        }
        .onChange(of: scenePhase) { _, phase in
            for host in app.hosts { host.scene(active: phase == .active) }
            if phase == .active, let cloud = app.cloud { Task { await cloud.refresh() } }
        }
        // Links a feature opens, such as a new session's chat, push over the current screen; links from outside replace it.
        .environment(\.openURL, OpenURLAction { url in
            guard let link = DeepLink.parse(url) else { return .systemAction }
            navigator.show(link, macs: macs)
            return .handled
        })
    }

    private var firstPairing: some View {
        // Clearing the request on success stops the sheet below from showing it again once a Mac exists.
        PairingView(
            app: app, link: navigator.pairing?.link, intro: true, onPaired: { navigator.pairing = nil }, cloud: app.cloud
        )
        .id(navigator.pairing?.id)
    }

    /// A saved cloud Mac is in `macs` only once the account first lists it, so restoring waits for that.
    private func settle(_ macs: [MacRef]) {
        if !restored {
            guard !app.awaitsCloud else { return }
            restored = true
            if let savedNavigation { navigator.restore(savedNavigation, macs: macs) }
            dropClosedChats()
        }
        navigator.keepSelection(macs)
        navigator.release(macs)
    }

    private var selected: HostModel? {
        navigator.macId.flatMap { id in app.hosts.first { $0.id == id } }
    }

    private func dropClosedChats() {
        guard let selected, selected.agentsListed else { return }
        navigator.dropClosedChats(listed: Set(selected.sessions.sessions.keys))
    }

    private var resolvedLayout: Layout {
        if let layout { return layout }
        #if os(iOS)
            return sizeClass == .regular ? .pad : .phone
        #else
            return .pad
        #endif
    }

    private var macs: [MacRef] {
        app.hosts.map { MacRef(id: $0.id, serverId: $0.hello?.serverId ?? $0.credentials.serverId, online: $0.link == .online) }
    }

    /// With no Mac yet, the root itself is the pairing flow, so no sheet.
    private var pairingSheet: Binding<PairingRequest?> {
        Binding(get: { app.needsPairing ? nil : navigator.pairing }, set: { navigator.pairing = $0 })
    }
}
