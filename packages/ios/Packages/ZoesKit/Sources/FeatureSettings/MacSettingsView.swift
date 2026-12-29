import DesignSystem
import Stores
import SwiftUI
import Wire

/// One Mac: its link, Tailscale and keep-awake, what this phone may do on it, and forgetting it.
@MainActor
struct MacSettingsView: View {
    private struct Fact: Identifiable {
        let id: String
        let value: String
        var mono = false
        var failed = false
    }

    let app: AppModel
    let host: HostModel
    @Environment(\.dynamicTypeSize) private var typeSize
    @State private var forgetting = false
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: Space.xl) {
                header
                MachineNameRow(name: host.name, own: host.ownName) { app.rename(host, to: $0) }
                connection
                grants
                if !app.isCloud(host.id) { forget }
            }
            .padding(.horizontal, Space.l)
            .padding(.bottom, Space.xl)
            .frame(maxWidth: 720)
            .frame(maxWidth: .infinity)
        }
        .screenBackground()
        .inlineTitle(host.name)
        .confirmationDialog("Forget \(host.name)?", isPresented: $forgetting, titleVisibility: .visible) {
            Button("Forget", role: .destructive) {
                dismiss()
                app.forget(host.id)
            }
        } message: {
            Text("This device stops connecting to \(host.name). To remove it on the machine too, revoke it in Zoes → Settings → Phone.")
        }
    }

    private var header: some View {
        LaptopOutline(size: 34).foregroundStyle(Palette.text.color)
            .frame(width: 72, height: 72)
            .cardBackground(radius: 20)
            .frame(maxWidth: .infinity)
    }

    private var connection: some View {
        VStack(alignment: .leading, spacing: 0) {
            SectionHeader("Connection")
            GroupCard(facts, separatorInset: Space.m) { fact in
                let value = Text(fact.value)
                    .font(fact.mono ? .subheadline.monospaced() : Typography.body)
                    .foregroundStyle((fact.failed ? Palette.red : Palette.text2).color)
                    .textSelection(.enabled)
                if typeSize.isAccessibilitySize {
                    GroupRow(fact.id, leading: { EmptyView() }, meta: { value }, trailing: { EmptyView() })
                } else {
                    GroupRow(fact.id, leading: { EmptyView() }, trailing: { value })
                }
            }
            if host.reachability(at: .now) != .online {
                Button {
                    Haptics.tap()
                    if host.reachability(at: .now).isFinal { app.restart(host.id) } else { host.scene(active: true) }
                } label: {
                    Label("Reconnect", systemImage: "arrow.clockwise").frame(maxWidth: .infinity)
                }
                .buttonStyle(.action(.secondary))
                .padding(.top, Space.m)
            }
        }
    }

    private var facts: [Fact] {
        var facts = [
            Fact(id: "Status", value: host.reachability(at: .now).label),
            Fact(id: "Address", value: host.credentials.host, mono: true),
        ]
        if let version = host.hello?.version { facts.append(Fact(id: "Zoes", value: version, mono: true)) }
        if let state = host.hostState {
            facts.append(Fact(id: "Tailscale", value: state.tailnet ? "Connected" : "Off"))
            facts.append(Fact(id: "Keeping awake", value: state.keepingAwake ? "On" : "Off"))
            if let failed = state.upgradeFailed { facts.append(Fact(id: "Last update", value: "\(failed) failed", failed: true)) }
        }
        return facts
    }

    private var grants: some View {
        VStack(alignment: .leading, spacing: 0) {
            SectionHeader("This device can")
            GroupCard(MacFacts.grants(host.hello?.scopes), separatorInset: Space.m) { grant in
                GroupRow(grant.title, leading: { EmptyView() }, trailing: {
                    if grant.allowed {
                        Seal(size: 15)
                    } else {
                        Image(systemName: "xmark").font(.system(size: 12, weight: .semibold)).foregroundStyle(Palette.text3.color)
                    }
                })
                .accessibilityElement(children: .combine)
                .accessibilityValue(grant.allowed ? "Allowed" : "Not allowed")
            }
            Text("The machine decides these in Zoes → Settings → Phone.")
                .font(Typography.meta).foregroundStyle(Palette.text2.color).padding(.horizontal, Space.xs).padding(.top, Space.s)
        }
    }

    private var forget: some View {
        Button { forgetting = true } label: {
            Text("Forget this machine").font(Typography.rowTitle).foregroundStyle(Palette.red.color)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, Space.m)
                .frame(minHeight: RowHeight.single)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .cardBackground()
    }
}
