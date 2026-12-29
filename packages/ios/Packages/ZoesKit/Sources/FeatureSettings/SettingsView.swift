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
    private let isColumn: Bool

    /// `pair` shows the pairing flow; the shell owns it because features don't import each other.
    public init(app: AppModel, pair: (@MainActor () -> Void)? = nil, isColumn: Bool = false) {
        self.app = app
        self.pair = pair
        self.isColumn = isColumn
    }

    init(app: AppModel, center: PushCenter, alerts: [NotificationsSection.Row], scrolled: Bool = false) {
        self.init(app: app, pair: {})
        self.center = center
        self.alerts = alerts
        self.scrolled = scrolled
    }

    public var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: Space.xl) {
                    if let cloud = app.cloud { CloudSection(app: app, account: cloud) }
                    macs
                    ForEach(app.hosts) { MachinesSection(app: app, host: $0).id(ObjectIdentifier($0)) }
                    if let alerts { NotificationsSection(center: center, rows: alerts) } else { NotificationsSection(hosts: app.hosts) }
                    appearanceGroup
                    #if os(iOS)
                        AppIconPicker()
                    #endif
                    about
                }
                .padding(.horizontal, Space.l)
                .padding(.bottom, Space.xl)
                .frame(maxWidth: 720)
                .frame(maxWidth: .infinity)
            }
            .onAppear { if scrolled { proxy.scrollTo(NotificationsSection.alertsId, anchor: .top) } }
        }
        .navigationTitle("Settings")
        #if os(iOS)
            .navigationBarTitleDisplayMode(isColumn ? .automatic : .large)
        #endif
        .task(id: app.hosts.filter { $0.link == .online }.map(\.id)) {
            await withTaskGroup { group in
                for host in app.hosts { group.addTask { await host.loadMachines() } }
            }
        }
        .screenBackground()
        .tint(Palette.text.color)
        .confirmationDialog(
            "Forget \(forgetting?.name ?? "")?", isPresented: Binding(get: { forgetting != nil }, set: { if !$0 { forgetting = nil } }),
            titleVisibility: .visible, presenting: forgetting
        ) { host in
            Button("Forget", role: .destructive) { app.forget(host.id) }
        } message: { _ in
            Text("This device stops connecting to it. Pair again to bring it back.")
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
            Picker("Appearance", selection: $appearance) {
                ForEach(Appearance.allCases) { Text($0.label).tag($0) }
            }
            .pickerStyle(.segmented)
            .labelsHidden()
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
