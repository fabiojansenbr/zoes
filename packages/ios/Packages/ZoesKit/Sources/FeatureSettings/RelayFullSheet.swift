import Client
import DesignSystem
import Stores
import SwiftUI

/// Both relay slots are held: pick the machine that gives its slot up, or reach this one on the network.
@MainActor
struct RelayFullSheet: View {
    @Binding var prompt: RelayFullPrompt
    let status: (CloudMachine) -> CloudMachineStatus
    let useNetwork: () -> Void
    let move: (CloudMachine) -> Void
    let cancel: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(prompt.title).textStyle(.title).foregroundStyle(Palette.text.color).padding(.top, Space.xl)
            Text(prompt.message).font(Typography.body).foregroundStyle(Palette.text2.color).padding(.top, Space.xs)
            GroupCard(prompt.holders, separatorInset: 52) { holder in
                Button { prompt.pick(holder.hostId) } label: {
                    GroupRow(holder.name, leading: { MacTile() }, meta: { StatusLine(status: status(holder)) }, trailing: {
                        if prompt.picked == holder.hostId { Image(systemName: "checkmark").font(.system(size: 13, weight: .semibold)).foregroundStyle(Palette.accent.color) }
                    })
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(prompt.picked == holder.hostId ? .isSelected : [])
            }
            .padding(.top, Space.l)
            VStack(alignment: .leading, spacing: Space.s) {
                Text(prompt.movedNote)
                Text(RelayFullPrompt.encryption)
            }
            .font(Typography.meta).foregroundStyle(Palette.text2.color).padding(.top, Space.s).padding(.horizontal, Space.xs)
            Button("Use your network", action: useNetwork).buttonStyle(.action(.secondary, fullWidth: true)).padding(.top, Space.l)
            Spacer(minLength: Space.l)
            Button("Move relay here") { prompt.from.map(move) }
                .buttonStyle(.action(.primary, fullWidth: true))
                .disabled(!prompt.canMove)
            Button("Cancel", action: cancel).buttonStyle(.plain).font(Typography.rowTitle).foregroundStyle(Palette.accent.color)
                .frame(maxWidth: .infinity, minHeight: HitTarget.minimum)
        }
        .padding(.horizontal, Space.l)
        .padding(.bottom, Space.s)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        .background(Palette.sheet.color)
        .presentationDetents([.large])
        .presentationDragIndicator(.visible)
    }
}
