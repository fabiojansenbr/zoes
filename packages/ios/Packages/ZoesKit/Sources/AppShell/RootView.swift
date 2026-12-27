import DesignSystem
import Domain
import FeatureChat
import FeaturePairing
import FeatureSessions
import FeatureSettings
import FileIcons
import Stores
import SwiftUI
import Wire
#if os(iOS)
    import UIKit
#endif

/// The app's root: pairing until a Mac is paired, then a stack or a split view. It opens deep links,
/// restores where the user was, keeps only the chats on a stack, and tells each Mac when the app goes to the background.
@MainActor
public struct RootView: View {
    public enum Layout: Sendable {
        case phone
        case pad

        static func fitting(width: CGFloat, regular: Bool) -> Self {
            regular && width >= 700 ? .pad : .phone
        }
    }

    let app: AppModel
    let layout: Layout?
    @State private var navigator: Navigator
    @State private var launch = SessionLaunch()
    @State private var restored = false
    @State private var importing: Importing?
    @SceneStorage("navigation") private var savedNavigation: Data?
    @AppStorage(Appearance.key) private var appearance = Appearance.system
    @Environment(\.scenePhase) private var scenePhase
    #if os(iOS)
        @Environment(\.horizontalSizeClass) private var horizontal
        @Environment(\.verticalSizeClass) private var vertical
    #endif

    /// `layout` forces one layout, as the gallery does; nil fits the window.
    public init(app: AppModel, layout: Layout? = nil, navigator: Navigator = Navigator()) {
        self.app = app
        self.layout = layout
        _navigator = State(initialValue: navigator)
    }

    public var body: some View {
        GeometryReader { window in
            let fit = resolvedLayout(width: window.size.width)
            Group {
                if app.needsPairing {
                    firstPairing
                } else if fit == .pad {
                    PadRoot(app: app, navigator: navigator)
                } else {
                    PhoneRoot(app: app, navigator: navigator)
                }
            }
            .padding(.top, fit == .phone ? windowInset(window) : 0)
            .screenBackground()
        }
        .environment(\.sessionLaunch, launch)
        .onChange(of: navigator.activeLaunch) { _, route in launch.keep(route) }
        .environment(\.launchHosts, app.hosts)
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
        .task(id: justPaired) { await offerMachines() }
        #if os(iOS)
            .fullScreenCover(item: $importing) { importView($0) }
        #else
            .sheet(item: $importing) { importView($0) }
        #endif
        .onOpenURL { url in
            guard let link = DeepLink.parse(url) else { return }
            navigator.open(link, macs: macs)
        }
        .onChange(of: macs, initial: true) { _, macs in settle(macs) }
        .onChange(of: app.awaitsCloud) { _, _ in settle(macs) }
        .onChange(of: selected?.agentsListed) { _, _ in dropClosedChats() }
        .onChange(of: app.lastPaired) { _, id in
            if let id { navigator.select(mac: id) }
        }
        .onChange(of: navigator.saved) { _, _ in
            let chats = navigator.chats
            for host in app.hosts { host.keepChats(host.id == navigator.macId ? chats : []) }
            if restored { savedNavigation = navigator.encoded() }
        }
        .onChange(of: scenePhase) { _, phase in
            for host in app.hosts { host.scene(active: phase == .active) }
            if phase == .active, let cloud = app.cloud { Task { await cloud.refresh() } }
        }
        // Links a feature opens, such as a new session's chat, push over the current screen; links from outside replace it.
        .inAppBrowser { url in
            guard let link = DeepLink.parse(url) else { return false }
            var transaction = Transaction()
            // A started session's screen already looks like the chat that takes its place.
            transaction.disablesAnimations = navigator.path(navigator.tab).last?.startsSession == true
            withTransaction(transaction) { navigator.show(link, macs: macs) }
            return true
        }
    }

    private var firstPairing: some View {
        // Clearing the request on success stops the sheet below from showing it again once a Mac exists.
        PairingView(
            app: app, link: navigator.pairing?.link, intro: true, onPaired: { navigator.pairing = nil }, cloud: app.cloud
        )
        .id(navigator.pairing?.id)
    }

    private struct Importing: Identifiable {
        let host: HostModel
        let machines: [Machine]
        var id: String { host.id }
    }

    /// The Mac pairing saved last, once it has said hello.
    private var justPaired: String? {
        app.hosts.first { $0.id == app.lastPaired && $0.hello != nil }?.id
    }

    private func offerMachines() async {
        guard let host = app.hosts.first(where: { $0.id == justPaired }) else { return }
        // The pairing sheet is still going down, and nothing can be shown over it until it's gone.
        async let gone: Void? = try? Task.sleep(for: .milliseconds(700))
        await host.loadMachines()
        _ = await gone
        let machines = app.unpaired(on: host)
        guard !Task.isCancelled, machines.contains(where: { MachineStatus($0).addable }) else { return }
        importing = Importing(host: host, machines: machines)
    }

    private func importView(_ request: Importing) -> some View {
        ImportMachinesView(app: app, host: request.host, machines: request.machines) { importing = nil }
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

    private func windowInset(_ window: GeometryProxy) -> CGFloat {
        #if os(iOS) && compiler(>=6.2)
            if #available(iOS 26, *), UIDevice.current.userInterfaceIdiom == .pad {
                return max(0, window.containerCornerInsets.topLeading.height - window.safeAreaInsets.top)
            }
        #endif
        return 0
    }

    private func resolvedLayout(width: CGFloat) -> Layout {
        if let layout { return layout }
        #if os(iOS)
            return .fitting(width: width, regular: horizontal == .regular && vertical != .compact)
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
