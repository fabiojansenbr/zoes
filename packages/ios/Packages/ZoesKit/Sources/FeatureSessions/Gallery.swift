import DesignSystem
import Domain
import Fixtures
import Stores
import SwiftUI
import Wire

/// System chrome (status bar, menus, action sheets) doesn't render on the Mac, so scenes draw it around the real screens; menu rows come from the same `Choice`s the app lists.
public enum SessionsGallery {
    @MainActor public static var scenes: [GalleryScene] {
        [
            scene("d2.1", height: 1205) { home($0) },
            scene("d2.2", height: 1205, dark: true) { home($0) },
            scene("d2.5") { host in
                let view = HomeView(host: host, mac: Sample.mac, open: { _ in })
                return home(host).overlay(alignment: .topTrailing) {
                    MenuCard([MenuSection("Sessions", leadingChecks: true, items: view.sortChoices.map(\.item)),
                              MenuSection(items: [Choice(title: "Automations", icon: .automation) {}.item])])
                        .padding(.top, 100).padding(.trailing, Space.l)
                }
            },
            scene("d2.6") { home($0).overlay { ActionSheet(title: "Close Calendar drag to reschedule?", message: "The agent and its terminal end.", action: "Close Session") } },
            scene("d2.8", host: HomeSample.host(empty: true)) { home($0) },
            scene("home-search") { home($0, query: "atlas") },
            scene("home-no-match") { home($0, query: "kotlin") },
            scene("home-offline", host: HomeSample.host(droppedFor: 600)) { home($0, saved: true) },
            scene("home-no-connection", host: HomeSample.host(droppedFor: 600)) { home($0) },
            scene("home-no-connection-dark", dark: true, host: HomeSample.host(droppedFor: 600)) { home($0) },
            scene("home-first-load", host: HostModel.offline(hello: HomeSample.hello, messages: [], droppedFor: 600)) { home($0) },
            scene("d2.10") { host in
                home(host, scope: .threads).overlay(alignment: .topTrailing) {
                    MenuCard([MenuSection(items: [Choice(title: "Rename", icon: .edit) {}.item, Choice(title: "Delete", icon: .trash, destructive: true) {}.item])],
                             width: 220)
                        .padding(.top, 500).padding(.trailing, Space.l)
                }
            },
            scene("d2.11") { host in
                home(host, scope: .threads).overlay {
                    ActionSheet(title: "Delete this thread?", message: "“Why does tailscale serve return 502?” and its folder, which holds 3 files, are deleted.",
                                action: "Delete Thread")
                }
            },
            scene("d2.13") { home($0, scope: .project(HomeSample.ferry)) },
            scene("d2.14") { home($0, scope: .threads) },
            scene("d2.15") { host in
                let view = HomeView(host: host, mac: Sample.mac, open: { _ in })
                let ferry = HomeProject.merge(view.sources)[0].checkouts[0]
                return home(host, scope: .project(HomeSample.ferry)).overlay(alignment: .topTrailing) {
                    MenuCard([MenuSection(items: view.projectChoices(ferry).map(\.item)), MenuSection(items: view.treesChoices(ferry).map(\.item))], width: 260)
                        .padding(.top, 160).padding(.trailing, Space.l)
                }
            },
            scene("home-all-machines", height: 1205) { allMachines($0) },
            scene("home-all-machines-projects") { host in
                let view = HomeView(host: host, mac: host.mac, open: { _ in }, machines: [host, HomeSample.studio()])
                return allMachines(host).overlay(alignment: .topTrailing) {
                    MenuCard([MenuSection(items: view.scopeChoices(view.sources).map { choice in
                        MenuItem(choice.name, hint: choice.detail, checked: choice.scope == .all) {}
                    })], width: 260)
                        .padding(.top, 100).padding(.trailing, Space.l)
                }
            },
            scene("trees") { phone(TreesView(host: $0, mac: Sample.mac, project: HomeSample.ferry, open: { _ in })) },
            scene("d3.1") { tree($0, HomeSample.walletRetry) },
            scene("d3.2") { host in
                tree(host, HomeSample.applePay).overlay(alignment: .topTrailing) {
                    MenuCard([MenuSection(items: [Choice(title: "Rename", icon: .edit) {}.item, Choice(title: "Delete", icon: .trash, destructive: true) {}.item])],
                             width: 220)
                        .padding(.top, 100).padding(.trailing, 60)
                }
            },
        ].flatMap { $0 }
    }

    @MainActor static func scene(_ name: String, height: CGFloat = 852, dark: Bool = false, host: @autoclosure @escaping @MainActor () -> HostModel = HomeSample.host(),
                                 _ screen: @escaping @MainActor (HostModel) -> some View) -> [GalleryScene] {
        [GalleryScene(name, size: CGSize(width: 393, height: height), dark: dark) {
            AnyView(screen(host()).preferredColorScheme(dark ? .dark : .light))
        }]
    }

    @MainActor static func home(_ host: HostModel, scope: Scope = .all, query: String = "", saved: Bool = false) -> some View {
        phone(HomeView(host: host, mac: Sample.mac, open: { _ in }, scope: scope, query: query, showsSaved: saved)).environment(\.macSwitch, sampleMacs)
    }

    @MainActor static func allMachines(_ host: HostModel) -> some View {
        let grouped = UserDefaults(suiteName: "zoes-gallery")!
        grouped.set(HomeGrouping.project.rawValue, forKey: "sessions.grouping")
        return phone(HomeView(host: host, mac: host.mac, open: { _ in }, showsSaved: true, machines: [host, HomeSample.studio()]))
            .defaultAppStorage(grouped)
            .environment(\.macSwitch, MacSwitch(othersWaiting: false, macs: [], allMachines: true, selectAll: {}, select: { _ in }, pair: {}))
    }

    /// The design's three Macs (2.4), the first one's.
    @MainActor private static let sampleMacs = MacSwitch(
        othersWaiting: false,
        macs: [
            .init(id: "mbp", name: "MacBook Pro", detail: "2 up next · Connected", tone: .up, current: true),
            .init(id: "mini", name: "Mac mini", detail: "0 up next · Connected", tone: .up, current: false),
            .init(id: "studio", name: "Studio", detail: "1 up next · Asleep", tone: .off, current: false),
        ],
        allMachines: false, selectAll: {}, select: { _ in }, pair: {})

    @MainActor static func tree(_ host: HostModel, _ key: String) -> some View {
        phone(TreeView(host: host, mac: Sample.mac, key: key, open: { _ in }, bar: { _, _ in
            AnyView(HStack(spacing: Space.s) {
                CircleButton(.chevronLeft, label: "Sessions") {}
                Spacer()
                CircleButton(.more, label: "More") {}
                CircleButton(.plus, label: "New Session") {}
            }
            .frame(height: 52))
        }))
    }

    /// The Mac has no status bar or home indicator, so only there are they left as room.
    @MainActor static func phone(_ screen: some View) -> some View {
        #if os(iOS)
            let top: CGFloat = 0
            let bottom: CGFloat = 0
        #else
            let top: CGFloat = 54
            let bottom: CGFloat = 34
        #endif
        return NavigationStack {
            #if os(iOS)
                screen.toolbar(.hidden, for: .navigationBar)
            #else
                screen
            #endif
        }
        .scrollIndicators(.never)
        .safeAreaInset(edge: .top, spacing: 0) { Color.clear.frame(height: top) }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            Color.clear.frame(height: bottom)
        }
    }
}

@MainActor
private struct ActionSheet: View {
    let title: String
    let message: String
    let action: String

    var body: some View {
        ZStack(alignment: .bottom) {
            Color.black.opacity(0.2).ignoresSafeArea()
            VStack(spacing: Space.s) {
                VStack(spacing: 0) {
                    VStack(spacing: Space.xs) {
                        Text(title).font(.system(size: 13, weight: .semibold))
                        Text(message).font(.system(size: 13))
                    }
                    .foregroundStyle(Palette.text2.color)
                    .multilineTextAlignment(.center)
                    .padding(.horizontal, Space.l)
                    .padding(.vertical, 14)
                    Palette.line.color.frame(height: Border.width)
                    Text(action).font(.system(size: 18)).foregroundStyle(Palette.red.color).frame(maxWidth: .infinity, minHeight: 56)
                }
                .background(Palette.sheet.color, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                Text("Cancel").font(.system(size: 18, weight: .semibold)).foregroundStyle(Palette.accent.color).frame(maxWidth: .infinity, minHeight: 56)
                    .background(Palette.sheet.color, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
            }
            .padding(.horizontal, Space.s)
            .padding(.bottom, 34)
        }
    }
}
