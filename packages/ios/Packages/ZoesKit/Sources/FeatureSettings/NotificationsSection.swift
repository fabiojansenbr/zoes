import DesignSystem
import Stores
import SwiftUI
import Wire

@MainActor
public struct NotificationsSection: View {
    /// One Mac's row: its name, where its registration stands, and its test alert.
    struct Row: Identifiable {
        let id: String
        let name: String
        let state: PushStore.State
        let test: @MainActor () async throws -> Void
    }

    private struct Switch: Identifiable {
        let id: String
        let isOn: Binding<Bool>
        var enabled = true
    }

    @Bindable var center: PushCenter
    let rows: [Row]
    @State private var testing: Set<String> = []
    @State private var tested: [String: String] = [:]
    @Environment(\.openURL) private var openURL

    public init(center: PushCenter = .shared, hosts: [HostModel]) {
        self.init(center: center, rows: hosts.map { host in
            Row(id: host.id, name: host.name, state: host.push.state, test: { try await host.push.sendTest() })
        })
    }

    init(center: PushCenter, rows: [Row]) {
        self.center = center
        self.rows = rows
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: Space.xl) {
            VStack(alignment: .leading, spacing: 0) {
                SectionHeader("Notifications")
                if center.permission == .denied { denied.padding(.bottom, Space.s) }
                switches([
                    Switch(id: "Needs you", isOn: pref(\.needsYou)), Switch(id: "Failed", isOn: pref(\.failed)),
                    Switch(id: "Finished", isOn: pref(\.done)), Switch(id: "Automations", isOn: pref(\.automations)),
                ])
            }
            switches([
                Switch(id: "Live Activities", isOn: Binding(get: { center.liveActivities }, set: { center.set(liveActivities: $0) })),
                Switch(id: "Show Commands", isOn: pref(\.details), enabled: center.liveActivities),
            ])
            if !rows.isEmpty {
                VStack(alignment: .leading, spacing: 0) {
                    SectionHeader("Alerts from Each Machine").id(Self.alertsId)
                    GroupCard(rows) { row in macRow(row) }
                }
            }
        }
    }

    static let alertsId = "alerts"

    private func switches(_ items: [Switch]) -> some View {
        GroupCard(items, separatorInset: Space.m) { item in
            GroupRow(item.id, leading: { EmptyView() }, trailing: {
                Toggle(item.id, isOn: item.isOn).labelsHidden().toggleStyle(.switch).tint(Palette.greenBar.color).disabled(!item.enabled)
            })
        }
    }

    private var denied: some View {
        Banner(
            "Notifications are off for Zoes", leading: .icon(.bell), actionTitle: "Turn On",
            action: {
                #if os(iOS)
                    if let url = URL(string: UIApplication.openNotificationSettingsURLString) { openURL(url) }
                #endif
            })
    }

    private func macRow(_ row: Row) -> some View {
        GroupRow(row.name, leading: { MacTile() }, meta: {
            HStack(spacing: 5) {
                Dot(Self.dot(row.state), size: 6)
                Text(tested[row.id] ?? Self.status(row.state, permission: center.permission)).lineLimit(1)
            }
            .font(Typography.meta)
            .foregroundStyle(Palette.text2.color)
        }, trailing: {
            if testing.contains(row.id) {
                ProgressView().controlSize(.small)
            } else {
                Button("Send Test") { test(row) }
                    .buttonStyle(.action(.secondary, size: .small))
                    .disabled(row.state != .registered)
            }
        })
    }

    private func test(_ row: Row) {
        testing.insert(row.id)
        Task {
            do {
                try await row.test()
                tested[row.id] = "Test notification sent"
            } catch {
                tested[row.id] = PushStore.describe(error, mac: row.name)
            }
            testing.remove(row.id)
        }
    }

    private func pref(_ key: WritableKeyPath<PushPrefs, Bool>) -> Binding<Bool> {
        Binding(get: { center.prefs[keyPath: key] }, set: {
            var prefs = center.prefs
            prefs[keyPath: key] = $0
            center.set(prefs)
        })
    }

    nonisolated static func status(_ state: PushStore.State, permission: PushCenter.Permission) -> String {
        switch state {
        case .unsupported: "Update Zoes on this machine to get notifications"
        case .cloud: "No push over Zoes Cloud yet"
        case .waiting: permission == .denied ? "Notifications are off" : "Not registered yet"
        case .registering: "Registering…"
        case .registered: "Delivering"
        case .failed(let why): why
        }
    }

    nonisolated static func failed(_ state: PushStore.State) -> Bool {
        if case .failed = state { true } else { false }
    }

    nonisolated static func dot(_ state: PushStore.State) -> Token {
        switch state {
        case .registered: Palette.greenBar
        case .waiting, .registering: Palette.amberDot
        case .failed: Palette.redBar
        case .unsupported, .cloud: Palette.text3
        }
    }
}
