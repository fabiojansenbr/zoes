import Client
import DesignSystem
import Stores
import SwiftUI

/// One machine on the account: how it's doing.
@MainActor
struct CloudMachineView: View {
    let app: AppModel
    let account: CloudAccount
    let hostId: String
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
    }

    private func content(_ machine: CloudMachine) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: Space.xl) {
                MachineNameRow(name: app.name(of: machine), own: machine.name) { app.rename(machine, to: $0) }
                card(machine)
                signOut
            }
            .padding(.horizontal, Space.l)
            .padding(.bottom, Space.xl)
        }
        .inlineTitle(app.name(of: machine))
    }

    private func card(_ machine: CloudMachine) -> some View {
        let detail = app.detail(of: machine)
        return GroupRow("Connection", leading: { MacTile() }, meta: { StatusLine(status: detail) }, trailing: { EmptyView() })
            .cardBackground()
            .accessibilityElement(children: .combine)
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
        .cloudSignOut($signingOut, account: account)
    }
}
