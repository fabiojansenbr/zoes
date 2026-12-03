import DesignSystem
import Domain
import Fixtures
import Stores
import SwiftUI
import Wire

/// System chrome (status bar, tab bar, menus, action sheets) doesn't render on the Mac, so scenes draw it around the real screens; menu rows come from the same `Choice`s the app lists.
public enum SessionsGallery {
    @MainActor public static var scenes: [GalleryScene] {
        [
            scene("d2.1", height: 1205) { home($0) },
            scene("d2.2", height: 1205, dark: true) { home($0) },
            scene("d2.3") { home($0, swiped: ["swiftdata", "calendar"]) },
            scene("d2.4") { host in
                home(host).overlay(alignment: .topLeading) {
                    MacSwitcherCard(sampleMacs).padding(.top, 154).padding(.leading, Space.l)
                }
            },
            scene("d2.5") { host in
                let view = HomeView(host: host, mac: Sample.mac, open: { _ in })
                return home(host).overlay(alignment: .topTrailing) {
                    MenuCard([MenuSection("Sessions", leadingChecks: true, items: view.sortChoices.map(\.item)),
                              MenuSection(items: [Choice(title: "Automations", icon: .automation) {}.item])])
                        .padding(.top, 100).padding(.trailing, Space.l)
                }
            },
            scene("d2.6") { home($0).overlay { ActionSheet(title: "Close Calendar drag to reschedule?", message: "The agent and its terminal end.", action: "Close Session") } },
            scene("d2.7") { host in
                let view = HomeView(host: host, mac: Sample.mac, open: { _ in })
                let ferry = host.homeList().sections[0]
                return ZStack(alignment: .topLeading) {
                    home(host).blur(radius: 8).overlay(Color.black.opacity(0.06))
                    VStack(alignment: .leading, spacing: Space.s) {
                        ProjectTile(.pixel(.rocket), name: "Ferry").padding(.horizontal, 6).padding(.vertical, 8)
                            .background(Palette.surface.color, in: RoundedRectangle(cornerRadius: Radius.tile, style: .continuous))
                        MenuCard([MenuSection(items: view.projectChoices(ferry, newSession: true).map(\.item))], width: 220)
                    }
                    .padding(.top, 276).padding(.leading, 161)
                }
            },
            scene("d2.8", host: HomeSample.host(empty: true)) { home($0) },
            scene("d2.9", height: 1410) { _ in ScopeStripSheet() },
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
            scene("d2.12") { home($0, scope: .threads, swiped: ["sqlite"]) },
            scene("d2.13") { home($0, scope: .project(HomeSample.ferry)) },
            scene("d2.14") { home($0, scope: .threads) },
            scene("d2.15") { host in
                let view = HomeView(host: host, mac: Sample.mac, open: { _ in })
                let ferry = host.homeList().sections[0]
                return home(host, scope: .project(HomeSample.ferry)).overlay(alignment: .topTrailing) {
                    MenuCard([MenuSection(items: view.projectChoices(ferry, newSession: false).map(\.item))], width: 230)
                        .padding(.top, 424).padding(.trailing, Space.l)
                }
            },
            scene("d2.16") { home($0, scope: .project(HomeSample.ferry), swiped: [HomeSample.applePay, "backoff"]) },
            scene("d2.17", height: 1000) { host in
                home(host, scope: .project(HomeSample.ferry), swiped: ["pay"]).overlay(alignment: .topTrailing) {
                    MenuCard([MenuSection(items: SessionActions.more(host.sessions.session("pay")!, canStop: true, action: .constant(nil)).map(\.item))], width: 220)
                        .padding(.top, 775).padding(.trailing, 70)
                }
            },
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

    @MainActor static func home(_ host: HostModel, scope: Scope = .all, swiped: Set<String> = []) -> some View {
        phone(HomeView(host: host, mac: Sample.mac, open: { _ in }, scope: scope, swiped: swiped)).environment(\.macSwitch, sampleMacs)
    }

    /// The design's three Macs (2.4), the first one's.
    @MainActor private static let sampleMacs = MacSwitch(
        othersWaiting: false,
        macs: [
            .init(id: "mbp", name: "MacBook Pro", detail: "2 up next · Connected", tone: .up, current: true),
            .init(id: "mini", name: "Mac mini", detail: "0 up next · Connected", tone: .up, current: false),
            .init(id: "studio", name: "Studio", detail: "1 up next · Asleep", tone: .off, current: false),
        ],
        select: { _ in }, pair: {}, terminals: nil)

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
            TabBar([TabItem("Sessions", icon: .sessions, badge: 2), TabItem("Settings", icon: .gear)], selected: "Sessions") { _ in }
                .padding(.bottom, bottom)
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

@MainActor
private struct ScopeStripSheet: View {
    var body: some View {
        let host = HomeSample.host()
        let sections = host.homeList().sections
        let view = HomeView(host: host, mac: Sample.mac, open: { _ in })
        VStack(alignment: .leading, spacing: Space.m) {
            label("As on Home · All selected, scrolls sideways")
            ScopeStrip(projects: sections, scope: .constant(.all)) { _ in EmptyView() }
            label("Dark · Ferry selected")
            ScopeStrip(projects: sections, scope: .constant(.project(HomeSample.ferry))) { _ in EmptyView() }
                .padding(.vertical, Space.l)
                .background(Palette.bg.color, in: RoundedRectangle(cornerRadius: Radius.card, style: .continuous))
                .environment(\.colorScheme, .dark)
                .padding(.horizontal, Space.l)
            label("The tiles")
            HStack(alignment: .top, spacing: 0) {
                spec(.icon(.layers), "All", "Stack glyph. The default")
                spec(.icon(.sessions), "Threads", "Chat-bubble glyph")
                spec(.pixel(.coffee), "Harbor", "A project, its pixel icon")
                spec(.initial("O"), "Orbit", "No icon: initials, project colours")
            }
            .padding(.vertical, Space.m)
            .cardBackground()
            .padding(.horizontal, Space.l)
            note("Tile 56pt, radius 14, hairline; glyphs 24pt; pixel icons 32pt (half the 128px art, so pixels stay whole on a 2× screen). Name 12pt, one line. A 1pt divider, 32pt tall, sits between Threads and the projects. Tiles sit 70pt apart, so the next one is cut at the edge.")
            label("Selected · one at a time")
            HStack(alignment: .top, spacing: 0) {
                spec(.pixel(.rocket), "Ferry", "1.5pt ring in the text colour (light on dark). Name semibold.", selected: true, state: "Selected")
                spec(.pixel(.rocket), "Ferry", "Hairline only. Name medium.", state: "Not selected")
            }
            .padding(.vertical, Space.m)
            .cardBackground()
            .padding(.horizontal, Space.l)
            note("The list under the strip shows only the selected scope. Search always searches everything.")
            label("Long-press a project · the project menu")
            HStack(alignment: .top, spacing: Space.l) {
                ProjectTile(.pixel(.rocket), name: "Ferry")
                MenuCard([MenuSection(items: view.projectChoices(sections[0], newSession: true).map(\.item))], width: 230)
            }
            .padding(.horizontal, Space.l)
            label("The icon pack")
            LazyVGrid(columns: Array(repeating: GridItem(.flexible()), count: 4), spacing: Space.m) {
                ForEach(Self.pack, id: \.self) { icon in
                    VStack(spacing: Space.xs) {
                        ProjectIcon(.pixel(icon), size: 40)
                        Text(icon.rawValue).textStyle(.meta).foregroundStyle(Palette.text2.color)
                    }
                }
            }
            .padding(Space.l)
            .cardBackground()
            .padding(.horizontal, Space.l)
            note("No status on the tiles: what needs you, runs or failed shows in the list below.")
            Spacer()
        }
        .padding(.top, Space.xl)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .ditherBackground(.home(dark: false), height: 420)
        .screenBackground()
    }

    private static let pack: [PixelIcon] = [.rocket, .lightning, .diamond, .palette, .coffee, .brain, .alien, .books]

    private func label(_ text: String) -> some View {
        Text(text).font(.system(size: 17, weight: .medium)).foregroundStyle(Palette.text.color).padding(.horizontal, Space.l).padding(.top, Space.s)
    }

    private func note(_ text: String) -> some View {
        Text(text).textStyle(.footnote).foregroundStyle(Palette.text2.color).padding(.horizontal, Space.l)
    }

    private func spec(_ face: ProjectFace, _ name: String, _ caption: String, selected: Bool = false, state: String? = nil) -> some View {
        VStack(spacing: Space.xs) {
            ProjectTile(face, name: name, selected: selected)
            if let state { Text(state).font(.system(size: 13, weight: .semibold)).foregroundStyle(Palette.text.color) }
            Text(caption).font(.system(size: 11)).foregroundStyle(Palette.text3.color).multilineTextAlignment(.center)
                .fixedSize(horizontal: false, vertical: true)
        }
        .frame(maxWidth: .infinity)
        .padding(.horizontal, Space.xs)
    }
}
