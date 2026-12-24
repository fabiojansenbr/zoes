import DesignSystem
import Domain
import Stores
import SwiftUI

/// Paired Macs, notifications, appearance and about.
@MainActor
public struct SettingsView: View {
    private enum Paired: Identifiable {
        case mac(HostModel)
        case pair

        var id: String {
            switch self {
            case .mac(let host): host.id
            case .pair: "pair"
            }
        }
    }

    let app: AppModel
    let pair: (@MainActor () -> Void)?
    var center = PushCenter.shared
    var alerts: [NotificationsSection.Row]?
    var scrolled = false
    @AppStorage(Appearance.key) private var appearance = Appearance.system
    @State private var forgetting: HostModel?
    @State private var collapsed = false
    /// Pushed on iPhone; on iPad it is a column's root.
    @Environment(\.isPresented) private var isPresented

    /// `pair` shows the pairing flow; the shell owns it because features don't import each other.
    public init(app: AppModel, pair: (@MainActor () -> Void)? = nil) {
        self.app = app
        self.pair = pair
    }

    init(app: AppModel, center: PushCenter, alerts: [NotificationsSection.Row], scrolled: Bool = false) {
        self.app = app
        self.pair = {}
        self.center = center
        self.alerts = alerts
        self.scrolled = scrolled
    }

    public var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: Space.xl) {
                    VStack(alignment: .leading, spacing: 0) {
                        if isPresented { BackButton().frame(height: 52) }
                        LargeTitle("Settings").padding(.top, isPresented ? Space.xs : 18).padding(.bottom, -Space.s)
                    }
                    if let cloud = app.cloud { CloudSection(app: app, account: cloud) }
                    macs
                    ForEach(app.hosts) { MachinesSection(app: app, host: $0).id(ObjectIdentifier($0)) }
                    if let alerts { NotificationsSection(center: center, rows: alerts) } else { NotificationsSection(hosts: app.hosts) }
                    appearanceGroup
                    about
                }
                .padding(.horizontal, Space.l)
                .padding(.bottom, Space.xl)
            }
            .onAppear { if scrolled { proxy.scrollTo(NotificationsSection.alertsId, anchor: .top) } }
        }
        .modifier(CollapsedTitle(collapsed: $collapsed, title: "Settings"))
        .task(id: app.hosts.filter { $0.link == .online }.map(\.id)) {
            await withTaskGroup { group in
                for host in app.hosts { group.addTask { await host.loadMachines() } }
            }
        }
        .screenBackground()
        .hidesNavigationBar()
        .tint(Palette.text.color)
        .confirmationDialog(
            "Forget \(forgetting?.name ?? "")?", isPresented: Binding(get: { forgetting != nil }, set: { if !$0 { forgetting = nil } }),
            titleVisibility: .visible, presenting: forgetting
        ) { host in
            Button("Forget", role: .destructive) { app.forget(host.id) }
        } message: { _ in
            Text("This iPhone stops connecting to it. Pair again to bring it back.")
        }
    }

    private var macs: some View {
        VStack(alignment: .leading, spacing: 0) {
            SectionHeader("Paired Machines")
            GroupCard(app.hosts.filter { !app.isCloud($0.id) }.map(Paired.mac) + (pair == nil ? [] : [.pair])) { item in
                switch item {
                case .mac(let host):
                    NavigationLink { MacSettingsView(app: app, host: host) } label: { MacRow(host: host) }
                        .buttonStyle(.plain)
                        .contextMenu {
                            Button("Reconnect", systemImage: "arrow.clockwise") { reconnect(host) }
                            if !app.isCloud(host.id) { Button("Forget", systemImage: "trash", role: .destructive) { forgetting = host } }
                        }
                case .pair:
                    Button {
                        Haptics.tap()
                        pair?()
                    } label: {
                        HStack(spacing: Space.m) {
                            Icon.plus.image(size: 18).frame(width: 28, height: 28)
                            Text("Pair another machine").font(Typography.rowTitle)
                            Spacer(minLength: 0)
                        }
                        .foregroundStyle(Palette.accent.color)
                        .padding(.horizontal, Space.m)
                        .frame(minHeight: RowHeight.single)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }
        }
    }

    private var appearanceGroup: some View {
        VStack(alignment: .leading, spacing: 0) {
            SectionHeader("Appearance")
            SegmentedControl(Appearance.allCases.map { Segment($0.rawValue, title: $0.label) }, selected: appearance.rawValue) {
                appearance = Appearance(rawValue: $0) ?? .system
            }
        }
    }

    private var about: some View {
        VStack(alignment: .leading, spacing: 0) {
            SectionHeader("About")
            GroupCard([("Version", Self.version), ("Protocol", "3"), ("Setting up Tailscale", "")], id: \.0, separatorInset: Space.m) { title, value in
                if value.isEmpty {
                    Link(destination: URL(string: "https://tailscale.com/kb/1017/install")!) {
                        GroupRow(title, leading: { EmptyView() }, trailing: { RowChevron() })
                    }
                } else {
                    GroupRow(title, leading: { EmptyView() }, trailing: {
                        Text(value).font(Typography.body).foregroundStyle(Palette.text2.color)
                    })
                }
            }
        }
    }

    private func reconnect(_ host: HostModel) {
        if host.reachability(at: .now).isFinal { app.restart(host.id) } else { host.scene(active: true) }
    }

    static var version: String {
        Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "Development"
    }
}

/// A Mac in the list: its name and how its link reads, redrawn at the 4 s and 30 s marks of a drop.
@MainActor
struct MacRow: View {
    let host: HostModel
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        TimelineView(.explicit(host.reachabilityMarks)) { _ in
            GroupRow(host.name, leading: { MacTile() }, meta: {
                Text(MacFacts.status(host.reachability(at: .now), version: host.hello?.version))
                    .font(Typography.meta).foregroundStyle(Palette.text2.color).lineLimit(typeSize.isAccessibilitySize ? 3 : 1)
            }, trailing: { RowChevron() })
            .accessibilityElement(children: .combine)
        }
    }
}

private struct CollapsedTitle: ViewModifier {
    @Binding var collapsed: Bool
    let title: String

    func body(content: Content) -> some View {
        content
            .collapsesTitle($collapsed, past: 56)
            .overlay(alignment: .top) {
                if collapsed {
                    Text(title).font(TextStyle.rowTitle.weight(.semibold).font).foregroundStyle(Palette.text.color)
                        .frame(maxWidth: .infinity).frame(minHeight: 52)
                        .background(Palette.bg.color)
                        .accessibilityHidden(true)
                }
            }
    }
}
