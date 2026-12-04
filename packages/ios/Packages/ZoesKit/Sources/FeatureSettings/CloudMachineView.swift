import Client
import DesignSystem
import Stores
import SwiftUI

/// One machine on the account: how it's doing, and how the account reaches it.
@MainActor
struct CloudMachineView: View {
    let app: AppModel
    let account: CloudAccount
    let hostId: String
    @State private var prompt: RelayFullPrompt?
    @State private var signingOut = false
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        Group {
            if let machine = account.machines.first(where: { $0.hostId == hostId }) {
                content(machine)
            } else {
                Color.clear.onAppear { dismiss() }
            }
        }
        .screenBackground()
        .hidesNavigationBar()
        .cloudSignOut($signingOut, account: account)
    }

    private func content(_ machine: CloudMachine) -> some View {
        VStack(spacing: 0) {
            TopBar()
            ScrollView {
                VStack(alignment: .leading, spacing: Space.xl) {
                    LargeTitle(machine.name).lineLimit(2)
                    card(machine)
                    reachedBy(machine)
                    signOut
                }
                .padding(.horizontal, Space.l)
                .padding(.bottom, Space.xl)
            }
        }
        .sheet(item: $prompt) { _ in
            if let prompt = Binding($prompt) {
                RelayFullSheet(
                    prompt: prompt, status: { app.status(of: $0) }, useNetwork: { choose(.network, machine) }, move: { move(machine, from: $0) },
                    cancel: { self.prompt = nil })
            }
        }
    }

    private func card(_ machine: CloudMachine) -> some View {
        let detail = app.detail(of: machine)
        return GroupRow(machine.name, leading: { MacTile() }, meta: { StatusLine(status: detail) }, trailing: { EmptyView() })
            .cardBackground()
            .accessibilityElement(children: .combine)
    }

    private func reachedBy(_ machine: CloudMachine) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            SectionHeader("Reached by")
            GroupCard([CloudRoute.network, .relay], id: \.self, separatorInset: Space.m) { route in
                Button { choose(route, machine) } label: { RouteRow(route: route, selected: machine.route == route, relay: account.relay) }
                    .buttonStyle(.plain)
            }
            .opacity(account.choosing == nil ? 1 : 0.6)
            .disabled(account.choosing != nil)
            Text("Your choice syncs to every device on your account.")
                .font(Typography.meta).foregroundStyle(Palette.text2.color).padding(.top, Space.s).padding(.horizontal, Space.xs)
            if let failure = account.failure {
                Text(failure).font(Typography.meta).foregroundStyle(Palette.red.color).padding(.top, Space.xs).padding(.horizontal, Space.xs)
            }
        }
    }

    private var signOut: some View {
        Button { signingOut = true } label: {
            Text("Sign out of Zoes Cloud").font(Typography.rowTitle).foregroundStyle(Palette.red.color)
                .padding(.horizontal, Space.m).frame(maxWidth: .infinity, minHeight: RowHeight.single, alignment: .leading)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(account.signingOut)
        .cardBackground()
    }

    private func choose(_ route: CloudRoute, _ machine: CloudMachine) {
        prompt = nil
        guard machine.route != route else { return }
        Haptics.tap()
        Task { if case .full(let asked) = await account.choose(route, for: machine) { prompt = asked } }
    }

    private func move(_ machine: CloudMachine, from: CloudMachine) {
        Task {
            switch await account.choose(.relay, for: machine, from: from.hostId) {
            case .full(let asked): prompt = asked
            case .done, .failed: prompt = nil
            }
        }
    }
}

private struct RouteRow: View {
    let route: CloudRoute
    let selected: Bool
    let relay: RelayUsage

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: Space.s) {
                Text(CloudMachineStatus.label(route)).font(Typography.rowTitle).foregroundStyle(Palette.text.color)
                Spacer(minLength: 0)
                if route == .relay { Text("\(relay.used) of \(relay.limit) slots used").font(Typography.meta).foregroundStyle(Palette.text3.color) }
                if selected { Image(systemName: "checkmark").font(.system(size: 13, weight: .semibold)).foregroundStyle(Palette.accent.color) }
            }
            Text(route == .network
                ? "Tailscale, VPN or the same Wi-Fi. No relay slot."
                : "Works from anywhere, no setup. Uses 1 of \(relay.limit) slots. End-to-end encrypted.")
                .font(Typography.meta).foregroundStyle(Palette.text2.color).fixedSize(horizontal: false, vertical: true)
        }
        .padding(.horizontal, Space.m).padding(.vertical, Space.m)
        .frame(maxWidth: .infinity, alignment: .leading)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}
